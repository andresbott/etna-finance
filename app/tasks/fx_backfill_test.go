package tasks

import (
	"context"
	"errors"
	"log/slog"
	"testing"
	"time"
)

func TestFXBackfillTask(t *testing.T) {
	const (
		start       = "INFO starting currency exchange backfill (1 year)"
		backfill    = "INFO fx backfill: range 1999-01-02 to 2000-01-02, 2 pairs, batches of 365 days"
		fetchEUR    = "fetch CHF/EUR 1999-01-02 to 2000-01-02 after "
		fetchUSD    = "fetch CHF/USD 1999-01-02 to 2000-01-02 after "
		maintenance = "INFO running market data maintenance"
		completed   = "INFO task completed"
		emptyUSD    = "INFO fx backfill: skip CHF/USD batch — no new points (fetched 0)"
	)
	rateLimit := errors.New("HTTP 429, retry after 3600")

	testImport(t, []importCase{
		{
			name:    "stores the new days",
			stored:  lastWeek[1:2],
			answers: map[string][]answer{"EUR": {{days: append([]string{"1999-01-04"}, lastWeek[:3]...)}}, "USD": {{days: lastWeek[3:4]}}},
			want: []string{
				start, backfill,
				fetchEUR + "0s", "INFO fx backfill: CHF/EUR — 3 points (1999-01-04 to 1999-12-29)",
				fetchUSD + "0s", "INFO fx backfill: CHF/USD — 1 points (1999-12-30 to 1999-12-30)",
				maintenance, completed,
			},
			wantStored: map[string][]string{"EUR": {"1999-01-04 10", "1999-12-27 10", "1999-12-28 1", "1999-12-29 10"}, "USD": {"1999-12-30 10"}},
		},
		{
			name:    "a second run stores nothing",
			runs:    2,
			answers: map[string][]answer{"EUR": {{days: lastWeek[:3]}}},
			want: []string{
				start, backfill, fetchEUR + "0s", "INFO fx backfill: CHF/EUR — 3 points (1999-12-27 to 1999-12-29)", fetchUSD + "0s", emptyUSD, maintenance, completed,
				start, backfill, fetchEUR + "0s", "INFO fx backfill: skip CHF/EUR batch — no new points (fetched 3)", fetchUSD + "0s", emptyUSD, maintenance, completed,
			},
			wantStored: map[string][]string{"EUR": withValue("10", lastWeek[:3]), "USD": nil},
		},
		{
			name:    "a wrong API key stops the task",
			answers: map[string][]answer{"EUR": {{err: errors.New("HTTP 401")}}},
			want:    []string{start, backfill, fetchEUR + "0s"},
			wantErr: "invalid API key or login for CHF/EUR: HTTP 401",
		},
		{
			name:    "another error skips the pair",
			answers: map[string][]answer{"EUR": {{err: errors.New("HTTP 500")}}, "USD": {{days: lastWeek[:1]}}},
			want: []string{
				start, backfill, fetchEUR + "0s", "INFO fx backfill: skip CHF/EUR batch — fetch failed: HTTP 500",
				fetchUSD + "0s", "INFO fx backfill: CHF/USD — 1 points (1999-12-27 to 1999-12-27)", maintenance, completed,
			},
			wantStored: map[string][]string{"EUR": nil, "USD": {"1999-12-27 10"}},
		},
		{
			name:    "all pairs share two hours for the rate limit",
			answers: map[string][]answer{"EUR": {{err: rateLimit}, {days: lastWeek[:1]}}, "USD": {{err: rateLimit}}},
			want: []string{
				start, backfill,
				fetchEUR + "0s", "INFO fx backfill: CHF/EUR: 429 — waiting 1h0m0s before retry",
				fetchEUR + "1h0m0s", "INFO fx backfill: CHF/EUR — 1 points (1999-12-27 to 1999-12-27)",
				fetchUSD + "1h0m0s", "INFO fx backfill: CHF/USD: 429 — waiting 1h0m0s before retry",
				fetchUSD + "2h0m0s",
			},
			wantErr:    "429 rate limit for CHF/USD: 429 retry would exceed deadline (1h0m0s): HTTP 429, retry after 3600",
			wantStored: map[string][]string{"EUR": {"1999-12-27 10"}},
		},
		{
			name:    "at the deadline it stores the last answer and runs the maintenance",
			answers: map[string][]answer{"EUR": {{takes: 2*time.Hour + time.Second, days: lastWeek}}},
			want: []string{
				start, backfill, fetchEUR + "0s", "INFO fx backfill: CHF/EUR — 5 points (1999-12-27 to 1999-12-31)",
				"INFO fx backfill: deadline reached, running maintenance", maintenance, completed,
			},
			wantStored: map[string][]string{"EUR": withValue("10", lastWeek), "USD": nil},
		},
		{
			name:    "the context ends during the wait",
			timeout: 20 * time.Minute,
			answers: map[string][]answer{"EUR": {{err: rateLimit}}},
			want: []string{
				start, backfill,
				fetchEUR + "0s", "INFO fx backfill: CHF/EUR: 429 — waiting 1h0m0s before retry",
				"INFO fx backfill: skip CHF/EUR batch — fetch failed: context deadline exceeded",
				"INFO fx backfill: skip CHF/USD batch — failed to list rates for CHF/USD: context deadline exceeded",
				maintenance, "ERROR maintenance failed: context deadline exceeded",
			},
			wantErr: "market data maintenance: context deadline exceeded",
		},
		{
			name:    "a failed write stops the task",
			stored:  lastWeek[:1],
			damage:  failWrites,
			answers: map[string][]answer{"EUR": {{days: lastWeek}}},
			want: []string{
				start, "INFO fx backfill: register CHF/USD: failed to define series for CHF/USD: write failed", backfill,
				fetchEUR + "0s", "ERROR fx backfill: ingest CHF/EUR: write failed",
			},
			wantErr: "ingest CHF/EUR: write failed",
		},
	}, func(e *importEnv) func(context.Context) error {
		return NewFXBackfillTaskFn(e.store, nil, "CHF", []string{"CHF", "EUR", "USD"}, e) // the main currency is no pair
	}, storedRates)

	noPairs := []importCase{{name: "no pairs", want: []string{start}, wantErr: "no currency pairs configured — set mainCurrency and currencies in config"}}
	testImport(t, noPairs, func(e *importEnv) func(context.Context) error {
		return NewFXBackfillTaskFn(e.store, nil, "CHF", nil, e)
	}, storedRates)
	testImport(t, noPairs, func(e *importEnv) func(context.Context) error {
		return NewFXBackfillTaskFn(e.store, nil, "", []string{"EUR"}, e)
	}, storedRates)
}

func TestFXBackfillTask_logger(t *testing.T) {
	const (
		start    = `level=INFO msg="starting currency exchange backfill (1 year)" TASK`
		backfill = `level=INFO msg="fx backfill: range 1999-01-02 to 2000-01-02, 2 pairs, batches of 365 days" TASK ` +
			`start=1999-01-02 end=2000-01-02 pairs=2 batchSizeDays=365`
		emptyUSD    = `level=INFO msg="fx backfill: skip CHF/USD batch — no new points (fetched 0)" TASK pair=CHF/USD`
		maintenance = `level=INFO msg="running market data maintenance" TASK`
		completed   = `level=INFO msg="task completed" TASK`
	)
	newTask := func(currencies ...string) func(e *importEnv, l *slog.Logger) func(context.Context) error {
		return func(e *importEnv, l *slog.Logger) func(context.Context) error {
			return NewFXBackfillTaskFn(e.store, l, "CHF", currencies, e)
		}
	}
	testLogger(t, importCase{
		name:    "a stored and a skipped pair",
		answers: map[string][]answer{"EUR": {{days: lastWeek[:2]}}, "USD": {{err: errors.New("broken")}}},
		want: []string{
			start, backfill,
			`level=INFO msg="fx backfill: CHF/EUR — 2 points (1999-12-27 to 1999-12-28)" TASK pair=CHF/EUR points=2 dateRange="1999-12-27 to 1999-12-28"`,
			`level=WARN msg="fx backfill: skip CHF/USD batch — fetch failed: broken" TASK pair=CHF/USD error=broken`,
			maintenance, completed,
		},
	}, FXBackfillTaskName, newTask("EUR", "USD"))
	testLogger(t, importCase{
		name: "a pair without a name",
		want: []string{
			start, `level=WARN msg="fx backfill: register CHF/: main and secondary currency cannot be empty" TASK pair=CHF/ error="main and secondary currency cannot be empty"`,
			backfill, `level=WARN msg="fx backfill: skip CHF/ batch — main and secondary currency cannot be empty" TASK pair=CHF/ error="main and secondary currency cannot be empty"`,
			emptyUSD, maintenance, completed,
		},
	}, FXBackfillTaskName, newTask("", "USD"))
	testLogger(t, importCase{
		name:    "a failed write",
		stored:  lastWeek[:1],
		damage:  failWrites,
		answers: map[string][]answer{"EUR": {{days: lastWeek}}},
		want: []string{
			start, `level=WARN msg="fx backfill: register CHF/USD: failed to define series for CHF/USD: write failed" TASK ` +
				`pair=CHF/USD error="failed to define series for CHF/USD: write failed"`,
			backfill, `level=ERROR msg="fx backfill: ingest CHF/EUR: write failed" TASK pair=CHF/EUR error="write failed"`,
		},
	}, FXBackfillTaskName, newTask("EUR", "USD"))
	testLogger(t, importCase{
		name:    "the deadline",
		answers: map[string][]answer{"EUR": {{takes: 3 * time.Hour}}},
		want: []string{
			start, backfill, `level=INFO msg="fx backfill: skip CHF/EUR batch — no new points (fetched 0)" TASK pair=CHF/EUR`,
			`level=INFO msg="fx backfill: deadline reached, running maintenance" TASK`, maintenance, completed,
		},
	}, FXBackfillTaskName, newTask("EUR", "USD"))
}

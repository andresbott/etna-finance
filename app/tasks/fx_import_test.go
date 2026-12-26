package tasks

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestFXImportTask(t *testing.T) {
	const (
		start       = "INFO starting currency exchange import"
		registered  = "INFO fx import: registered 2 pair(s) for CHF"
		backfill    = "INFO fx import: backfill range 1999-12-26 to 2000-01-02, 2 pairs"
		fetchEUR    = "fetch CHF/EUR 1999-12-26 to 2000-01-02 after "
		fetchUSD    = "fetch CHF/USD 1999-12-26 to 2000-01-02 after "
		maintenance = "INFO running market data maintenance"
		completed   = "INFO task completed"
		emptyUSD    = "INFO fx import: skip CHF/USD — no new points (fetched 0)"
	)
	rateLimit := errors.New("HTTP 429, retry after 1800")

	testImport(t, []importCase{
		{
			name:    "stores the new days",
			stored:  lastWeek[1:2],
			answers: map[string][]answer{"EUR": {{days: lastWeek[:3]}}, "USD": {{days: lastWeek[3:4]}}},
			want: []string{
				start, registered, backfill,
				fetchEUR + "0s", "INFO fx import: imported CHF/EUR — 2 points (1999-12-27 to 1999-12-29)",
				fetchUSD + "0s", "INFO fx import: imported CHF/USD — 1 points (1999-12-30 to 1999-12-30)",
				maintenance, completed,
			},
			wantStored: map[string][]string{"EUR": {"1999-12-27 10", "1999-12-28 1", "1999-12-29 10"}, "USD": {"1999-12-30 10"}},
		},
		{
			name:    "a second run stores nothing",
			runs:    2,
			answers: map[string][]answer{"EUR": {{days: lastWeek[:3]}}},
			want: []string{
				start, registered, backfill, fetchEUR + "0s", "INFO fx import: imported CHF/EUR — 3 points (1999-12-27 to 1999-12-29)", fetchUSD + "0s", emptyUSD, maintenance, completed,
				start, registered, backfill, fetchEUR + "0s", "INFO fx import: skip CHF/EUR — no new points (fetched 3)", fetchUSD + "0s", emptyUSD, maintenance, completed,
			},
			wantStored: map[string][]string{"EUR": withValue("10", lastWeek[:3]), "USD": nil},
		},
		{
			name:    "a full range still needs a request", // unlike the import of prices
			stored:  lastWeek,
			answers: map[string][]answer{"EUR": {{days: lastWeek}}},
			want: []string{
				start, registered, backfill, fetchEUR + "0s", "INFO fx import: skip CHF/EUR — no new points (fetched 5)", fetchUSD + "0s", emptyUSD, maintenance, completed,
			},
			wantStored: map[string][]string{"EUR": withValue("1", lastWeek)},
		},
		{
			name:    "a wrong API key stops the task",
			answers: map[string][]answer{"EUR": {{err: errors.New("HTTP 401")}}},
			want:    []string{start, registered, backfill, fetchEUR + "0s"},
			wantErr: "invalid API key or login for CHF/EUR: HTTP 401",
		},
		{
			name:    "another error skips the pair",
			answers: map[string][]answer{"EUR": {{err: errors.New("HTTP 500")}}, "USD": {{days: lastWeek[:1]}}},
			want: []string{
				start, registered, backfill, fetchEUR + "0s", "INFO fx import: skip CHF/EUR — fetch failed: HTTP 500",
				fetchUSD + "0s", "INFO fx import: imported CHF/USD — 1 points (1999-12-27 to 1999-12-27)", maintenance, completed,
			},
			wantStored: map[string][]string{"EUR": nil, "USD": {"1999-12-27 10"}},
		},
		{
			name:    "all pairs share one hour for the rate limit",
			answers: map[string][]answer{"EUR": {{err: rateLimit}, {days: lastWeek[:1]}}, "USD": {{err: rateLimit}}},
			want: []string{
				start, registered, backfill,
				fetchEUR + "0s", "INFO fx import: CHF/EUR: 429 — waiting 30m0s before retry",
				fetchEUR + "30m0s", "INFO fx import: imported CHF/EUR — 1 points (1999-12-27 to 1999-12-27)",
				fetchUSD + "30m0s", "INFO fx import: CHF/USD: 429 — waiting 30m0s before retry",
				fetchUSD + "1h0m0s",
			},
			wantErr:    "429 rate limit for CHF/USD: 429 retry would exceed deadline (30m0s): HTTP 429, retry after 1800",
			wantStored: map[string][]string{"EUR": {"1999-12-27 10"}},
		},
		{
			name:    "at the deadline it drops the last answer and runs the maintenance",
			answers: map[string][]answer{"EUR": {{takes: time.Hour + time.Second, days: lastWeek}}},
			want: []string{
				start, registered, backfill, fetchEUR + "0s", "INFO fx import: stopping before full run (deadline)", maintenance, completed,
			},
			wantStored: map[string][]string{"EUR": nil},
		},
		{
			name:    "the context ends during the wait",
			timeout: 20 * time.Minute,
			answers: map[string][]answer{"EUR": {{err: rateLimit}}},
			want: []string{
				start, registered, backfill,
				fetchEUR + "0s", "INFO fx import: CHF/EUR: 429 — waiting 30m0s before retry",
				"INFO fx import: skip CHF/EUR — fetch failed: context deadline exceeded",
				`INFO fx import: skip CHF/USD — rate history failed: failed to list rates for CHF/USD: context deadline exceeded`,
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
				start, "INFO fx import: register CHF/USD: failed to define series for CHF/USD: write failed", "INFO fx import: registered 1 pair(s) for CHF", backfill,
				fetchEUR + "0s", "ERROR fx import: ingest CHF/EUR: write failed",
			},
			wantErr: "ingest CHF/EUR: write failed",
		},
	}, func(e *importEnv) func(context.Context) error {
		return NewFXImportTaskFn(e.store, "CHF", []string{"CHF", "EUR", "USD"}, e) // the main currency is no pair
	}, storedRates)

	testImport(t, []importCase{{
		name: "a pair without a name is skipped",
		want: []string{
			start, "INFO fx import: register CHF/: main and secondary currency cannot be empty", "INFO fx import: registered 1 pair(s) for CHF", backfill,
			"INFO fx import: skip CHF/ — rate history failed: main and secondary currency cannot be empty",
			fetchUSD + "0s", emptyUSD, maintenance, completed,
		},
	}}, func(e *importEnv) func(context.Context) error {
		return NewFXImportTaskFn(e.store, "CHF", []string{"", "USD"}, e)
	}, storedRates)

	onlyMaintenance := []string{start, maintenance, completed}
	testImport(t, []importCase{{name: "no currencies", want: onlyMaintenance}},
		func(e *importEnv) func(context.Context) error { return NewFXImportTaskFn(e.store, "CHF", nil, e) }, storedRates)
	testImport(t, []importCase{{name: "no main currency", want: onlyMaintenance}},
		func(e *importEnv) func(context.Context) error {
			return NewFXImportTaskFn(e.store, "", []string{"EUR"}, e)
		}, storedRates)
}

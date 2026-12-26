package tasks

import (
	"context"
	"errors"
	"log/slog"
	"testing"
	"time"
)

func TestFinancialBackfillTask(t *testing.T) {
	const (
		start       = "INFO starting financial backfill (1 year)"
		backfill    = "INFO financial backfill: range 1999-01-02 to 2000-01-02, 2 instruments, batches of 10000 days"
		fetchA      = "fetch AAA 1999-01-02 to 2000-01-02 after "
		fetchB      = "fetch BBB 1999-01-02 to 2000-01-02 after "
		maintenance = "INFO running market data maintenance"
		completed   = "INFO task completed"
		emptyB      = "INFO financial backfill: skip BBB batch — no new points (fetched 0)"
	)
	rateLimit := errors.New("HTTP 429, retry after 3600")
	year := weekdays("1999-01-02", "2000-01-01")

	testImport(t, []importCase{
		{
			name:    "stores the new days",
			stored:  lastWeek[4:], // unlike the import, the last trading day alone does not skip the request
			answers: map[string][]answer{"AAA": {{days: []string{"1999-01-04", "1999-06-01", "1999-12-31"}}}, "BBB": {{days: lastWeek[:1]}}},
			want: []string{
				start, backfill,
				fetchA + "0s", "INFO financial backfill: AAA — 2 points (1999-01-04 to 1999-06-01)",
				fetchB + "0s", "INFO financial backfill: BBB — 1 points (1999-12-27 to 1999-12-27)",
				maintenance, completed,
			},
			wantStored: map[string][]string{"AAA": {"1999-01-04 10", "1999-06-01 10", "1999-12-31 1"}, "BBB": {"1999-12-27 10"}},
		},
		{
			name:    "a second run stores nothing",
			runs:    2,
			answers: map[string][]answer{"AAA": {{days: lastWeek[:3]}}},
			want: []string{
				start, backfill, fetchA + "0s", "INFO financial backfill: AAA — 3 points (1999-12-27 to 1999-12-29)", fetchB + "0s", emptyB, maintenance, completed,
				start, backfill, fetchA + "0s", "INFO financial backfill: skip AAA batch — no new points (fetched 3)", fetchB + "0s", emptyB, maintenance, completed,
			},
			wantStored: map[string][]string{"AAA": withValue("10", lastWeek[:3]), "BBB": nil},
		},
		{
			name:   "a full range needs no request",
			stored: year,
			want: []string{
				start, backfill, "INFO financial backfill: skip AAA batch — already full (260 trading days)", fetchB + "0s", emptyB, maintenance, completed,
			},
		},
		{
			name:    "a wrong API key stops the task",
			answers: map[string][]answer{"AAA": {{err: errors.New("HTTP 401")}}},
			want:    []string{start, backfill, fetchA + "0s"},
			wantErr: "invalid API key or login for AAA: HTTP 401",
		},
		{
			name:    "another error skips the instrument",
			answers: map[string][]answer{"AAA": {{err: errors.New("HTTP 500")}}, "BBB": {{days: lastWeek[:1]}}},
			want: []string{
				start, backfill, fetchA + "0s", "INFO financial backfill: skip AAA batch — fetch failed: HTTP 500",
				fetchB + "0s", "INFO financial backfill: BBB — 1 points (1999-12-27 to 1999-12-27)", maintenance, completed,
			},
			wantStored: map[string][]string{"AAA": nil, "BBB": {"1999-12-27 10"}},
		},
		{
			name:    "all instruments share two hours for the rate limit",
			answers: map[string][]answer{"AAA": {{err: rateLimit}, {days: lastWeek[:1]}}, "BBB": {{err: rateLimit}}},
			want: []string{
				start, backfill,
				fetchA + "0s", "INFO financial backfill: AAA: 429 — waiting 1h0m0s before retry",
				fetchA + "1h0m0s", "INFO financial backfill: AAA — 1 points (1999-12-27 to 1999-12-27)",
				fetchB + "1h0m0s", "INFO financial backfill: BBB: 429 — waiting 1h0m0s before retry",
				fetchB + "2h0m0s",
			},
			wantErr:    "429 rate limit for BBB: 429 retry would exceed deadline (1h0m0s): HTTP 429, retry after 3600",
			wantStored: map[string][]string{"AAA": {"1999-12-27 10"}},
		},
		{
			name:    "the context ends during the wait",
			timeout: 20 * time.Minute,
			answers: map[string][]answer{"AAA": {{err: rateLimit}}},
			want: []string{
				start, backfill,
				fetchA + "0s", "INFO financial backfill: AAA: 429 — waiting 1h0m0s before retry",
				"INFO financial backfill: skip AAA batch — fetch failed: context deadline exceeded",
				`INFO financial backfill: skip BBB batch 1999-01-02—2000-01-02: failed to list prices for "BBB": context deadline exceeded`,
				maintenance, "ERROR maintenance failed: context deadline exceeded",
			},
			wantErr: "market data maintenance: context deadline exceeded",
		},
		{
			name:    "a failed read skips the instrument",
			damage:  failRead(2), // the first query lists the instruments
			answers: map[string][]answer{"BBB": {{days: lastWeek[:1]}}},
			want: []string{
				start, backfill, `INFO financial backfill: skip AAA batch 1999-01-02—2000-01-02: failed to list prices for "AAA": read failed`,
				fetchB + "0s", "INFO financial backfill: BBB — 1 points (1999-12-27 to 1999-12-27)", maintenance, completed,
			},
		},
		{
			name:    "a failed write stops the task",
			damage:  failWrites,
			answers: map[string][]answer{"AAA": {{days: lastWeek}}},
			want:    []string{start, backfill, fetchA + "0s", `ERROR financial backfill: ingest AAA: failed to bulk write prices for "AAA": write failed`},
			wantErr: `ingest AAA: failed to bulk write prices for "AAA": write failed`,
		},
		{
			name:    "an unreadable list of instruments stops the task",
			damage:  failRead(1),
			want:    []string{start, "ERROR financial backfill: list instruments failed: read failed"},
			wantErr: "list instruments: read failed",
		},
	}, func(e *importEnv) func(context.Context) error {
		return NewFinancialBackfillTaskFn(e.store, nil, e, nil, nil)
	}, storedPrices)
}

func TestFinancialBackfillTask_logger(t *testing.T) {
	const (
		start    = `level=INFO msg="starting financial backfill (1 year)" TASK`
		backfill = `level=INFO msg="financial backfill: range 1999-01-02 to 2000-01-02, 2 instruments, batches of 10000 days" TASK ` +
			`start=1999-01-02 end=2000-01-02 instruments=2 batchSizeDays=10000`
		emptyB      = `level=INFO msg="financial backfill: skip BBB batch — no new points (fetched 0)" TASK symbol=BBB fetched=0`
		maintenance = `level=INFO msg="running market data maintenance" TASK`
		completed   = `level=INFO msg="task completed" TASK`
	)
	for _, tc := range []importCase{
		{
			name:    "a stored and a skipped instrument",
			answers: map[string][]answer{"AAA": {{days: lastWeek[:2]}}, "BBB": {{err: errors.New("broken")}}},
			want: []string{
				start, backfill,
				`level=INFO msg="financial backfill: AAA — 2 points (1999-12-27 to 1999-12-28)" TASK symbol=AAA points=2 dateRange="1999-12-27 to 1999-12-28"`,
				`level=WARN msg="financial backfill: skip BBB batch — fetch failed: broken" TASK symbol=BBB error=broken`,
				maintenance, completed,
			},
		},
		{
			name:   "a full and an empty instrument",
			stored: weekdays("1999-01-02", "2000-01-01"),
			want: []string{
				start, backfill,
				`level=INFO msg="financial backfill: skip AAA batch — already full (260 trading days)" TASK symbol=AAA existingDays=260 tradingDaysInRange=260`,
				emptyB, maintenance, completed,
			},
		},
		{
			name:   "a failed read",
			damage: failRead(2),
			want: []string{
				start, backfill,
				`level=WARN msg="financial backfill: skip AAA batch 1999-01-02—2000-01-02: failed to list prices for \"AAA\": read failed" TASK ` +
					`symbol=AAA batch="1999-01-02 to 2000-01-02" error="failed to list prices for \"AAA\": read failed"`,
				emptyB, maintenance, completed,
			},
		},
		{
			name:    "a failed write",
			damage:  failWrites,
			answers: map[string][]answer{"AAA": {{days: lastWeek}}},
			want: []string{
				start, backfill,
				`level=ERROR msg="financial backfill: ingest AAA: failed to bulk write prices for \"AAA\": write failed" TASK ` +
					`symbol=AAA error="failed to bulk write prices for \"AAA\": write failed"`,
			},
		},
	} {
		testLogger(t, tc, FinancialBackfillTaskName, func(e *importEnv, l *slog.Logger) func(context.Context) error {
			return NewFinancialBackfillTaskFn(e.store, l, e, nil, nil)
		})
	}
}

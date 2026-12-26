package tasks

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestFinancialImportTask(t *testing.T) {
	const (
		start       = "INFO starting financial import"
		backfill    = "INFO financial import: backfill range 1999-12-26 to 2000-01-02, 2 instruments"
		fetchA      = "fetch AAA 1999-12-26 to 2000-01-02 after "
		fetchB      = "fetch BBB 1999-12-26 to 2000-01-02 after "
		maintenance = "INFO running market data maintenance"
		completed   = "INFO task completed"
		emptyB      = "INFO financial import: skip BBB — no new points (fetched 0, all already stored)"
	)
	rateLimit := errors.New("HTTP 429, retry after 1800")

	testImport(t, []importCase{
		{
			name:    "stores the new days",
			answers: map[string][]answer{"AAA": {{days: lastWeek[:3]}}, "BBB": {{days: lastWeek[3:4]}}},
			want: []string{
				start, backfill,
				fetchA + "0s", "INFO financial import: imported AAA — 3 points (1999-12-27 to 1999-12-29)",
				fetchB + "0s", "INFO financial import: imported BBB — 1 points (1999-12-30 to 1999-12-30)",
				maintenance, completed,
			},
			wantStored: map[string][]string{"AAA": withValue("10", lastWeek[:3]), "BBB": {"1999-12-30 10"}},
		},
		{
			name:    "a second run stores nothing",
			runs:    2,
			answers: map[string][]answer{"AAA": {{days: lastWeek[:3]}}},
			want: []string{
				start, backfill, fetchA + "0s", "INFO financial import: imported AAA — 3 points (1999-12-27 to 1999-12-29)", fetchB + "0s", emptyB, maintenance, completed,
				start, backfill, fetchA + "0s", "INFO financial import: skip AAA — no new points (fetched 3, all already stored)", fetchB + "0s", emptyB, maintenance, completed,
			},
			wantStored: map[string][]string{"AAA": withValue("10", lastWeek[:3]), "BBB": nil},
		},
		{
			name:    "keeps the stored days",
			stored:  lastWeek[1:4],
			answers: map[string][]answer{"AAA": {{days: lastWeek}}},
			want: []string{
				start, backfill, fetchA + "0s", "INFO financial import: imported AAA — 2 points (1999-12-27 to 1999-12-31)", fetchB + "0s", emptyB, maintenance, completed,
			},
			wantStored: map[string][]string{"AAA": {"1999-12-27 10", "1999-12-28 1", "1999-12-29 1", "1999-12-30 1", "1999-12-31 10"}},
		},
		{
			name:   "a full range needs no request",
			stored: lastWeek,
			want: []string{
				start, backfill, "INFO financial import: skip AAA — already have full range (5 trading days)", fetchB + "0s", emptyB, maintenance, completed,
			},
		},
		{
			name:   "the last trading day needs no request",
			stored: lastWeek[4:],
			want: []string{
				start, backfill, "INFO financial import: skip AAA — already have data through 1999-12-31 (last trading day)", fetchB + "0s", emptyB, maintenance, completed,
			},
		},
		{
			name:   "a day after the last trading day needs no request",
			stored: []string{"1999-12-27", "2000-01-01"},
			want: []string{
				start, backfill, "INFO financial import: skip AAA — already have data through 1999-12-31 (last trading day)", fetchB + "0s", emptyB, maintenance, completed,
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
				start, backfill, fetchA + "0s", "INFO financial import: skip AAA — fetch failed: HTTP 500",
				fetchB + "0s", "INFO financial import: imported BBB — 1 points (1999-12-27 to 1999-12-27)", maintenance, completed,
			},
			wantStored: map[string][]string{"AAA": nil, "BBB": {"1999-12-27 10"}},
		},
		{
			name:    "waits at the rate limit and tries again",
			answers: map[string][]answer{"AAA": {{err: errors.New("HTTP 429, retry after 45")}, {err: errors.New("HTTP 429")}, {days: lastWeek[:1]}}},
			want: []string{
				start, backfill,
				fetchA + "0s", "INFO financial import: AAA: 429 — waiting 45s before retry",
				fetchA + "45s", "INFO financial import: AAA: 429 — waiting 1m0s before retry",
				fetchA + "1m45s", "INFO financial import: imported AAA — 1 points (1999-12-27 to 1999-12-27)",
				fetchB + "1m45s", emptyB, maintenance, completed,
			},
			wantStored: map[string][]string{"AAA": {"1999-12-27 10"}},
		},
		{
			name:    "all instruments share one hour for the rate limit",
			answers: map[string][]answer{"AAA": {{err: rateLimit}, {days: lastWeek[:1]}}, "BBB": {{err: rateLimit}}},
			want: []string{
				start, backfill,
				fetchA + "0s", "INFO financial import: AAA: 429 — waiting 30m0s before retry",
				fetchA + "30m0s", "INFO financial import: imported AAA — 1 points (1999-12-27 to 1999-12-27)",
				fetchB + "30m0s", "INFO financial import: BBB: 429 — waiting 30m0s before retry",
				fetchB + "1h0m0s",
			},
			wantErr:    "429 rate limit for BBB: 429 retry would exceed deadline (30m0s): HTTP 429, retry after 1800",
			wantStored: map[string][]string{"AAA": {"1999-12-27 10"}},
		},
		{
			name:    "the context ends during the wait",
			timeout: 20 * time.Minute,
			answers: map[string][]answer{"AAA": {{err: rateLimit}}},
			want: []string{
				start, backfill,
				fetchA + "0s", "INFO financial import: AAA: 429 — waiting 30m0s before retry",
				"INFO financial import: skip AAA — fetch failed: context deadline exceeded",
				`INFO financial import: skip BBB — price history failed: failed to list prices for "BBB": context deadline exceeded`,
				maintenance, "ERROR maintenance failed: context deadline exceeded",
			},
			wantErr: "market data maintenance: context deadline exceeded",
		},
		{
			name:    "a failed read skips the instrument",
			damage:  failRead(2), // the first query lists the instruments
			answers: map[string][]answer{"BBB": {{days: lastWeek[:1]}}},
			want: []string{
				start, backfill, `INFO financial import: skip AAA — price history failed: failed to list prices for "AAA": read failed`,
				fetchB + "0s", "INFO financial import: imported BBB — 1 points (1999-12-27 to 1999-12-27)", maintenance, completed,
			},
		},
		{
			name:    "a failed write stops the task",
			damage:  failWrites,
			answers: map[string][]answer{"AAA": {{days: lastWeek}}},
			want:    []string{start, backfill, fetchA + "0s", `ERROR financial import: ingest AAA: failed to bulk write prices for "AAA": write failed`},
			wantErr: `ingest AAA: failed to bulk write prices for "AAA": write failed`,
		},
		{
			name:    "an unreadable list of instruments stops the task",
			damage:  failRead(1),
			want:    []string{start, "ERROR financial import: list instruments failed: read failed"},
			wantErr: "list instruments: read failed",
		},
	}, func(e *importEnv) func(context.Context) error { return NewFinancialImportTaskFn(e.store, e, nil, nil) }, storedPrices)
}

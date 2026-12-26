package tasks

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/go-bumbu/tempo"

	"github.com/andresbott/etna/internal/marketdata"
	"github.com/andresbott/etna/internal/marketdata/importer"
)

const FinancialImportTaskName = "financial-import"

// BackfillDays is the number of calendar days of history to backfill per instrument when an importer client is configured.
const BackfillDays = 7

// MaxTaskDuration is the maximum duration for the financial import task (backfill + maintenance).
// On 429 rate limit, the task waits and retries only if the retry time is before this deadline; otherwise it fails fast.
const MaxTaskDuration = 1 * time.Hour

// tradingDaysInRange returns the number of weekdays (Mon–Fri) in [start, end).
// Used to decide if we already have enough data to skip the API (markets are closed on weekends).
func tradingDaysInRange(start, end time.Time) int {
	n := 0
	for d := start; d.Before(end); d = d.Add(24 * time.Hour) {
		w := d.Weekday()
		if w != time.Sunday && w != time.Saturday {
			n++
		}
	}
	return n
}

// lastTradingDayInRange returns the last weekday in [start, end), or zero time if none.
// Used to skip the API when we already have data through that day.
func lastTradingDayInRange(start, end time.Time) time.Time {
	var last time.Time
	for d := start; d.Before(end); d = d.Add(24 * time.Hour) {
		w := d.Weekday()
		if w != time.Sunday && w != time.Saturday {
			last = d
		}
	}
	return last
}

// FinancialImportTaskDef is the task definition for the financial import task, used in the API task list.
var FinancialImportTaskDef = TaskDef{
	ID:          FinancialImportTaskName,
	Name:        "Financial import",
	Description: "Run market data maintenance (retention and aggregation).",
}

// NewFinancialImportTaskFn returns a task function that backfills BackfillDays of data for every
// configured instrument using the importer pool, then runs market data maintenance
// (retention cleanup and bucket aggregation).
// When client is nil, the task returns an error and runs no maintenance.
// It does not log to the default slog logger; use tempo (e.g. task logs) for observability. Exception: debugger/backfill jobs may pass a logger.
// Before the prices, it imports the splits through splits (a nil splits skips that) and calls onChange for each
// instrument whose splits changed.
func NewFinancialImportTaskFn(store *marketdata.Store, client importer.Client, splits importer.SplitsClient, onChange SplitsChangedFunc) func(ctx context.Context) error {
	return func(ctx context.Context) error {
		if store == nil {
			return errors.New("market data store is required")
		}
		tempo.Info(ctx, "starting financial import")

		if client == nil {
			return errors.New("no market data importer configured — set API key via ETNA_MARKETDATAIMPORTERS_MASSIVE_APIKEYS_0 or config file")
		}
		if err := syncSplits(ctx, store, splits, onChange); err != nil {
			return err
		}
		if err := backfillInstrumentPrices(ctx, store, client); err != nil {
			return err
		}
		return runMaintenance(ctx, store, nil, FinancialImportTaskName)
	}
}

// backfillInstrumentPrices fetches and stores recent price history for all instruments in the store.
// It skips instruments that already have a full trading-day range or data through the last trading day.
func backfillInstrumentPrices(ctx context.Context, store *marketdata.Store, client importer.Client) error {
	instruments, err := store.ListInstruments(ctx)
	if err != nil {
		tempo.Error(ctx, fmt.Sprintf("financial import: list instruments failed: %v", err))
		return fmt.Errorf("list instruments: %w", err)
	}
	now := time.Now().UTC()
	end := dateRangeEnd(now)
	start := dateRangeStart(end, BackfillDays)
	tempo.Info(ctx, fmt.Sprintf("financial import: backfill range %s to %s, %d instruments", start.Format(dateFmt), end.Format(dateFmt), len(instruments)))
	deadline := time.Now().Add(MaxTaskDuration)
	for _, inst := range instruments {
		if err := importPrices(ctx, store, client, inst.Symbol, start, end, deadline); err != nil {
			return err
		}
	}
	return nil
}

// importPrices fetches and stores the missing days of one instrument. It returns an error only to stop the task.
func importPrices(ctx context.Context, store *marketdata.Store, client importer.Client, symbol string, start, end, deadline time.Time) error {
	existing, err := store.PriceHistory(ctx, symbol, start, end)
	if err != nil {
		tempo.Info(ctx, fmt.Sprintf("financial import: skip %s — price history failed: %v", symbol, err))
		return nil
	}
	existingTimes := daySetFromRecords(existing, func(r marketdata.PriceRecord) time.Time { return r.Time })
	tradingDays := tradingDaysInRange(start, end)
	if tradingDays == 0 {
		tempo.Info(ctx, fmt.Sprintf("financial import: skip %s — no trading days in range", symbol))
		return nil
	}
	if len(existingTimes) >= tradingDays {
		tempo.Info(ctx, fmt.Sprintf("financial import: skip %s — already have full range (%d trading days)", symbol, tradingDays))
		return nil
	}
	// Skip if we already have data through the last trading day (e.g. ran on weekend; have Fri data).
	lastTrading := lastTradingDayInRange(start, end)
	maxExisting := latestDay(existingTimes)
	if !lastTrading.IsZero() && !maxExisting.IsZero() && (maxExisting.Equal(lastTrading) || maxExisting.After(lastTrading)) {
		tempo.Info(ctx, fmt.Sprintf("financial import: skip %s — already have data through %s (last trading day)", symbol, lastTrading.Format(dateFmt)))
		return nil
	}
	points, fetchErr := FetchWith429Retry(ctx, deadline, "financial import: "+symbol, func() ([]importer.PricePoint, error) {
		return client.FetchDailyPrices(ctx, symbol, start, end)
	})
	if fetchErr != nil {
		if err := fatalFetchError(symbol, fetchErr); err != nil {
			return err
		}
		tempo.Info(ctx, fmt.Sprintf("financial import: skip %s — fetch failed: %v", symbol, fetchErr))
		return nil
	}
	// Not a plain write: a Stooq import can have stored some of the days during the fetch.
	written, err := store.IngestMissingPrices(ctx, symbol, pricePointsNewDays(points, existingTimes))
	if err != nil {
		tempo.Error(ctx, fmt.Sprintf("financial import: ingest %s: %v", symbol, err))
		return fmt.Errorf("ingest %s: %w", symbol, err)
	}
	if len(written) == 0 {
		tempo.Info(ctx, fmt.Sprintf("financial import: skip %s — no new points (fetched %d, all already stored)", symbol, len(points)))
		return nil
	}
	first, last := written[0].Time.Format(dateFmt), written[len(written)-1].Time.Format(dateFmt)
	tempo.Info(ctx, fmt.Sprintf("financial import: imported %s — %d points (%s to %s)", symbol, len(written), first, last))
	return nil
}

// latestDay returns the latest day of a set, or the zero time for an empty one.
func latestDay(days map[time.Time]struct{}) time.Time {
	var latest time.Time
	for day := range days {
		if day.After(latest) {
			latest = day
		}
	}
	return latest
}

// runMaintenance runs store.Maintenance and logs; used by financial import and financial backfill tasks.
func runMaintenance(ctx context.Context, store *marketdata.Store, l *slog.Logger, taskName string) error {
	if l != nil {
		l.Info("running market data maintenance",
			slog.String("component", "tasks"),
			slog.String("task", taskName),
		)
	}
	tempo.Info(ctx, "running market data maintenance")
	if err := store.Maintenance(ctx); err != nil {
		if l != nil {
			l.Error("maintenance failed",
				slog.String("component", "tasks"),
				slog.String("task", taskName),
				slog.String("error", err.Error()),
			)
		}
		tempo.Error(ctx, fmt.Sprintf("maintenance failed: %v", err))
		return fmt.Errorf("market data maintenance: %w", err)
	}
	if l != nil {
		l.Info("task completed",
			slog.String("component", "tasks"),
			slog.String("task", taskName),
		)
	}
	tempo.Info(ctx, "task completed")
	return nil
}

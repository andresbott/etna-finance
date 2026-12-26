package tasks

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/andresbott/etna/internal/marketdata"
	"github.com/andresbott/etna/internal/marketdata/importer"
)

const FinancialBackfillTaskName = "financial-backfill"

// BackfillYearDays is the number of calendar days of history to backfill (1 year).
const BackfillYearDays = 365

// BackfillBatchSize is the max number of results per API request; the 1-year range is split into chunks of this many days.
const BackfillBatchSize = 10000

// MaxBackfillTaskDuration is the maximum duration for the financial backfill task (2 hours).
const MaxBackfillTaskDuration = 2 * time.Hour

// FinancialBackfillTaskDef is the task definition for the 1-year backfill task.
var FinancialBackfillTaskDef = TaskDef{
	ID:          FinancialBackfillTaskName,
	Name:        "Financial backfill (1 year)",
	Description: "Backfill up to 1 year of market data per instrument in batches of 10K results. Timeout 2h.",
}

// NewFinancialBackfillTaskFn returns a task function that backfills up to 1 year of data per instrument
// in batches of BackfillBatchSize, then runs market data maintenance. Uses a 2h deadline.
// Before the prices, it imports the splits through splits (a nil splits skips that).
func NewFinancialBackfillTaskFn(store *marketdata.Store, l *slog.Logger, client importer.Client, splits importer.SplitsClient, onChange SplitsChangedFunc) func(ctx context.Context) error {
	return func(ctx context.Context) error {
		if store == nil {
			return errors.New("market data store is required")
		}
		taskLogInfo(ctx, l, FinancialBackfillTaskName, "starting financial backfill (1 year)")

		if client == nil {
			return errors.New("no market data importer configured — set API key via ETNA_MARKETDATAIMPORTERS_MASSIVE_APIKEYS_0 or config file")
		}

		if err := syncSplits(ctx, store, splits, onChange); err != nil {
			return err
		}

		instruments, err := store.ListInstruments(ctx)
		if err != nil {
			taskLogError(ctx, l, FinancialBackfillTaskName, fmt.Sprintf("financial backfill: list instruments failed: %v", err), slog.String("error", err.Error()))
			return fmt.Errorf("list instruments: %w", err)
		}

		now := time.Now().UTC()
		end := dateRangeEnd(now)
		start := dateRangeStart(end, BackfillYearDays)
		deadline := time.Now().Add(MaxBackfillTaskDuration)

		taskLogInfo(ctx, l, FinancialBackfillTaskName, fmt.Sprintf("financial backfill: range %s to %s, %d instruments, batches of %d days", start.Format(dateFmt), end.Format(dateFmt), len(instruments), BackfillBatchSize),
			slog.String("start", start.Format(dateFmt)), slog.String("end", end.Format(dateFmt)), slog.Int("instruments", len(instruments)), slog.Int("batchSizeDays", BackfillBatchSize))

		for _, inst := range instruments {
			if err := backfillInstrument(ctx, store, l, client, inst.Symbol, start, end, deadline); err != nil {
				return err
			}
		}

		return runMaintenance(ctx, store, l, FinancialBackfillTaskName)
	}
}

// backfillInstrument backfills the range of one instrument in batches. It returns an error only to stop the task.
func backfillInstrument(ctx context.Context, store *marketdata.Store, l *slog.Logger, client importer.Client, symbol string, start, end, deadline time.Time) error {
	for batchStart := start; batchStart.Before(end); batchStart = batchStart.Add(BackfillBatchSize * 24 * time.Hour) {
		batchEnd := batchStart.Add(BackfillBatchSize * 24 * time.Hour)
		if batchEnd.After(end) {
			batchEnd = end
		}
		if err := backfillPriceBatch(ctx, store, l, client, symbol, batchStart, batchEnd, deadline); err != nil {
			return err
		}
	}
	return nil
}

// backfillPriceBatch fetches and stores the missing days of one instrument. It returns an error only to stop the task.
func backfillPriceBatch(ctx context.Context, store *marketdata.Store, l *slog.Logger, client importer.Client, symbol string, batchStart, batchEnd, deadline time.Time) error {
	existing, err := store.PriceHistory(ctx, symbol, batchStart, batchEnd)
	if err != nil {
		taskLogWarn(ctx, l, FinancialBackfillTaskName, fmt.Sprintf("financial backfill: skip %s batch %s—%s: %v", symbol, batchStart.Format(dateFmt), batchEnd.Format(dateFmt), err),
			slog.String("symbol", symbol), slog.String("batch", batchStart.Format(dateFmt)+" to "+batchEnd.Format(dateFmt)), slog.String("error", err.Error()))
		return nil
	}

	existingTimes := daySetFromRecords(existing, func(r marketdata.PriceRecord) time.Time { return r.Time })
	tradingDays := tradingDaysInRange(batchStart, batchEnd)
	if tradingDays == 0 {
		taskLogInfo(ctx, l, FinancialBackfillTaskName, fmt.Sprintf("financial backfill: skip %s batch — no trading days", symbol),
			slog.String("symbol", symbol))
		return nil
	}
	if len(existingTimes) >= tradingDays {
		taskLogInfo(ctx, l, FinancialBackfillTaskName, fmt.Sprintf("financial backfill: skip %s batch — already full (%d trading days)", symbol, tradingDays),
			slog.String("symbol", symbol), slog.Int("existingDays", len(existingTimes)), slog.Int("tradingDaysInRange", tradingDays))
		return nil
	}

	label := "financial backfill: " + symbol
	points, fetchErr := FetchWith429Retry(ctx, deadline, label, func() ([]importer.PricePoint, error) {
		return client.FetchDailyPrices(ctx, symbol, batchStart, batchEnd)
	})
	if fetchErr != nil {
		if err := fatalFetchError(symbol, fetchErr); err != nil {
			return err
		}
		taskLogWarn(ctx, l, FinancialBackfillTaskName, fmt.Sprintf("financial backfill: skip %s batch — fetch failed: %v", symbol, fetchErr),
			slog.String("symbol", symbol), slog.String("error", fetchErr.Error()))
		return nil
	}

	// Not a plain write: a Stooq import can have stored some of the days during the fetch.
	written, err := store.IngestMissingPrices(ctx, symbol, pricePointsNewDays(points, existingTimes))
	if err != nil {
		taskLogError(ctx, l, FinancialBackfillTaskName, fmt.Sprintf("financial backfill: ingest %s: %v", symbol, err), slog.String("symbol", symbol), slog.String("error", err.Error()))
		return fmt.Errorf("ingest %s: %w", symbol, err)
	}
	if len(written) == 0 {
		taskLogInfo(ctx, l, FinancialBackfillTaskName, fmt.Sprintf("financial backfill: skip %s batch — no new points (fetched %d)", symbol, len(points)),
			slog.String("symbol", symbol), slog.Int("fetched", len(points)))
		return nil
	}

	first, last := written[0].Time.Format(dateFmt), written[len(written)-1].Time.Format(dateFmt)
	taskLogInfo(ctx, l, FinancialBackfillTaskName, fmt.Sprintf("financial backfill: %s — %d points (%s to %s)", symbol, len(written), first, last),
		slog.String("symbol", symbol), slog.Int("points", len(written)), slog.String("dateRange", first+" to "+last))
	return nil
}

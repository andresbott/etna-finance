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

const FXBackfillTaskName = "fx-backfill"

// FXBackfillYearDays is the number of calendar days of history to backfill (1 year).
const FXBackfillYearDays = 365

// FXBackfillBatchSize is the max number of days per batch for the 1-year range.
// Polygon aggregates support large ranges; using the full year per batch minimizes API calls.
const FXBackfillBatchSize = 365

// MaxFXBackfillTaskDuration is the maximum duration for the FX backfill task (2 hours).
const MaxFXBackfillTaskDuration = 2 * time.Hour

// FXBackfillTaskDef is the task definition for the FX 1-year backfill task.
var FXBackfillTaskDef = TaskDef{
	ID:          FXBackfillTaskName,
	Name:        "Currency exchange backfill (1 year)",
	Description: "Backfill up to 1 year of FX rates per configured pair in batches. Timeout 2h.",
}

// NewFXBackfillTaskFn returns a task function that backfills up to 1 year of FX data per configured pair
// in batches, then runs market data maintenance.
// When client is nil, the task returns an error and runs no maintenance.
func NewFXBackfillTaskFn(store *marketdata.Store, l *slog.Logger, mainCurrency string, currencies []string, client importer.FXClient) func(ctx context.Context) error {
	return func(ctx context.Context) error {
		if store == nil {
			return errors.New("market data store is required")
		}
		taskLogInfo(ctx, l, FXBackfillTaskName, "starting currency exchange backfill (1 year)")

		if client == nil {
			return errors.New("no FX importer configured — set API key via ETNA_MARKETDATAIMPORTERS_MASSIVE_APIKEYS_0 or config file")
		}
		if mainCurrency == "" || len(currencies) == 0 {
			return errors.New("no currency pairs configured — set mainCurrency and currencies in config")
		}

		now := time.Now().UTC()
		end := dateRangeEnd(now)
		start := dateRangeStart(end, FXBackfillYearDays)
		deadline := time.Now().Add(MaxFXBackfillTaskDuration)
		pairs := fxPairs(mainCurrency, currencies)
		// Ensure all configured pairs are registered before ingesting (ingest no longer
		// auto-registers); a newly configured currency may not have a series yet.
		registerFXPairs(ctx, store, mainCurrency, currencies, func(secondary string, err error) {
			taskLogWarn(ctx, l, FXBackfillTaskName, fmt.Sprintf("fx backfill: register %s/%s: %v", mainCurrency, secondary, err),
				slog.String("pair", mainCurrency+"/"+secondary), slog.String("error", err.Error()))
		})
		taskLogInfo(ctx, l, FXBackfillTaskName, fmt.Sprintf("fx backfill: range %s to %s, %d pairs, batches of %d days", start.Format(dateFmt), end.Format(dateFmt), len(pairs), FXBackfillBatchSize),
			slog.String("start", start.Format(dateFmt)), slog.String("end", end.Format(dateFmt)), slog.Int("pairs", len(pairs)), slog.Int("batchSizeDays", FXBackfillBatchSize))

		if err := backfillRates(ctx, store, l, client, mainCurrency, pairs, start, end, deadline); err != nil {
			return err
		}
		return runMaintenance(ctx, store, l, FXBackfillTaskName)
	}
}

// backfillRates backfills every pair in batches, until the deadline.
func backfillRates(ctx context.Context, store *marketdata.Store, l *slog.Logger, client importer.FXClient, mainCurrency string, currencies []string, start, end, deadline time.Time) error {
	for _, secondary := range currencies {
		for batchStart := start; batchStart.Before(end); batchStart = batchStart.Add(FXBackfillBatchSize * 24 * time.Hour) {
			batchEnd := batchStart.Add(FXBackfillBatchSize * 24 * time.Hour)
			if batchEnd.After(end) {
				batchEnd = end
			}

			if time.Now().After(deadline) {
				taskLogInfo(ctx, l, FXBackfillTaskName, "fx backfill: deadline reached, running maintenance")
				return nil
			}

			if err := backfillRateBatch(ctx, store, l, client, mainCurrency, secondary, batchStart, batchEnd, deadline); err != nil {
				return err
			}
		}
	}
	return nil
}

// backfillRateBatch fetches and stores the missing days of one pair. It returns an error only to stop the task.
func backfillRateBatch(ctx context.Context, store *marketdata.Store, l *slog.Logger, client importer.FXClient, mainCurrency, secondary string, batchStart, batchEnd, deadline time.Time) error {
	pairLabel := mainCurrency + "/" + secondary
	existing, err := store.RateHistory(ctx, mainCurrency, secondary, batchStart, batchEnd)
	if err != nil {
		taskLogWarn(ctx, l, FXBackfillTaskName, fmt.Sprintf("fx backfill: skip %s/%s batch — %v", mainCurrency, secondary, err),
			slog.String("pair", pairLabel), slog.String("error", err.Error()))
		return nil
	}
	existingTimes := daySetFromRecords(existing, func(r marketdata.RateRecord) time.Time { return r.Time })

	points, fetchErr := FetchWith429Retry(ctx, deadline, "fx backfill: "+pairLabel, func() ([]importer.RatePoint, error) {
		return client.FetchDailyRates(ctx, mainCurrency, secondary, batchStart, batchEnd)
	})
	if fetchErr != nil {
		if err := fatalFetchError(pairLabel, fetchErr); err != nil {
			return err
		}
		taskLogWarn(ctx, l, FXBackfillTaskName, fmt.Sprintf("fx backfill: skip %s/%s batch — fetch failed: %v", mainCurrency, secondary, fetchErr),
			slog.String("pair", pairLabel), slog.String("error", fetchErr.Error()))
		return nil
	}

	newPoints := ratePointsNewDays(points, existingTimes)
	if len(newPoints) == 0 {
		taskLogInfo(ctx, l, FXBackfillTaskName, fmt.Sprintf("fx backfill: skip %s/%s batch — no new points (fetched %d)", mainCurrency, secondary, len(points)),
			slog.String("pair", pairLabel))
		return nil
	}

	if err := store.IngestRatesBulk(ctx, mainCurrency, secondary, newPoints); err != nil {
		taskLogError(ctx, l, FXBackfillTaskName, fmt.Sprintf("fx backfill: ingest %s/%s: %v", mainCurrency, secondary, err), slog.String("pair", pairLabel), slog.String("error", err.Error()))
		return fmt.Errorf("ingest %s/%s: %w", mainCurrency, secondary, err)
	}
	first, last := newPoints[0].Time.Format(dateFmt), newPoints[len(newPoints)-1].Time.Format(dateFmt)
	taskLogInfo(ctx, l, FXBackfillTaskName, fmt.Sprintf("fx backfill: %s/%s — %d points (%s to %s)", mainCurrency, secondary, len(newPoints), first, last),
		slog.String("pair", pairLabel), slog.Int("points", len(newPoints)), slog.String("dateRange", first+" to "+last))
	return nil
}

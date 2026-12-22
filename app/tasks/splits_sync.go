package tasks

import (
	"context"
	"fmt"
	"time"

	"github.com/go-bumbu/tempo"

	"github.com/andresbott/etna/internal/marketdata"
	"github.com/andresbott/etna/internal/marketdata/importer"
)

// SplitsChangedFunc recomputes the share counts that depend on the splits of an instrument. It must be idempotent: the
// split sync calls it on every run for each instrument with splits.
type SplitsChangedFunc func(ctx context.Context, instrumentID uint) error

// splitsFetchBudget is the time that the split sync may wait for the rate limit of one instrument.
const splitsFetchBudget = 5 * time.Minute

// syncSplits imports the splits of every instrument with a symbol. Then it calls onChange for each instrument whose
// splits changed or that has splits, also when nothing changed: a recompute that failed, or that a crash cut short, is
// done again on the next run. A failure of one instrument (also a 403 of a plan without the endpoint) is logged in the
// task log and does not stop the others. A nil client skips the sync. It returns an error when the instruments or the
// splits cannot be listed, and stops with the error of ctx when ctx ends.
func syncSplits(ctx context.Context, store *marketdata.Store, client importer.SplitsClient, onChange SplitsChangedFunc) error {
	if client == nil {
		return nil
	}
	instruments, err := store.ListInstruments(ctx)
	if err != nil {
		tempo.Error(ctx, fmt.Sprintf("splits sync: list instruments failed: %v", err))
		return fmt.Errorf("list instruments: %w", err)
	}
	withSplits, err := instrumentsWithSplits(ctx, store)
	if err != nil {
		tempo.Error(ctx, fmt.Sprintf("splits sync: list splits failed: %v", err))
		return fmt.Errorf("list splits: %w", err)
	}
	for _, inst := range instruments {
		if err := ctx.Err(); err != nil {
			return err
		}
		changed := false
		if inst.Symbol != "" {
			changed = syncInstrumentSplits(ctx, store, client, inst)
		}
		if changed || withSplits[inst.ID] {
			recomputeInstrument(ctx, onChange, inst)
		}
	}
	return nil
}

// instrumentsWithSplits returns the IDs of the instruments with a stored split, a deleted one included: its deletion
// changed the share counts too.
func instrumentsWithSplits(ctx context.Context, store *marketdata.Store) (map[uint]bool, error) {
	all, err := store.ListAllSplits(ctx)
	if err != nil {
		return nil, err
	}
	ids := make(map[uint]bool, len(all))
	for _, s := range all {
		ids[s.InstrumentID] = true
	}
	return ids, nil
}

// syncInstrumentSplits imports the splits of one instrument and reports whether they changed. It logs a failure.
func syncInstrumentSplits(ctx context.Context, store *marketdata.Store, client importer.SplitsClient, inst marketdata.Instrument) bool {
	deadline := time.Now().Add(splitsFetchBudget)
	points, err := FetchWith429Retry(ctx, deadline, "splits sync: "+inst.Symbol, func() ([]importer.SplitPoint, error) {
		return client.FetchSplits(ctx, inst.Symbol)
	})
	if err != nil {
		tempo.Error(ctx, fmt.Sprintf("splits sync: skip %s — fetch failed: %v", inst.Symbol, err))
		return false
	}
	changed, err := store.UpsertImportedSplits(ctx, inst.ID, marketdata.SplitsFromImporter(inst.ID, points))
	if err != nil {
		tempo.Error(ctx, fmt.Sprintf("splits sync: skip %s — store failed: %v", inst.Symbol, err))
		return false
	}
	if changed {
		tempo.Info(ctx, fmt.Sprintf("splits sync: %s — splits changed", inst.Symbol))
	}
	return changed
}

// recomputeInstrument calls onChange for an instrument and logs a failure.
func recomputeInstrument(ctx context.Context, onChange SplitsChangedFunc, inst marketdata.Instrument) {
	if onChange == nil {
		return
	}
	if err := onChange(ctx, inst.ID); err != nil {
		tempo.Error(ctx, fmt.Sprintf("splits sync: %s — recompute failed: %v", inst.Symbol, err))
	}
}

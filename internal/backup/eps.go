package backup

import (
	"context"
	"fmt"
	"time"

	"github.com/andresbott/etna/internal/marketdata"
)

// epsHistoryFile holds the earnings per share of all symbols. A backup of an older etna lacks it.
const epsHistoryFile = "eps_history.json"

// epsRecordV1 holds the values as entered, before any adjustment for splits. The export always writes both values, so a
// missing one is damage, while 0 is a valid value.
type epsRecordV1 struct {
	Symbol  string    `json:"symbol"`
	Time    time.Time `json:"time"`
	Basic   *float64  `json:"basic"`
	Diluted *float64  `json:"diluted"`
}

// writeEPSHistory writes the values of every symbol that has some, also of a deleted instrument.
func writeEPSHistory(ctx context.Context, zw *zipWriter, mdStore *marketdata.Store) error {
	symbols, err := mdStore.ListEPSSymbols(ctx)
	if err != nil {
		return err
	}
	jsonData := []epsRecordV1{}
	for _, symbol := range symbols {
		records, err := mdStore.EPSHistory(ctx, symbol, time.Time{}, time.Time{})
		if err != nil {
			return fmt.Errorf("failed to get EPS history for %s: %w", symbol, err)
		}
		for _, rec := range records {
			jsonData = append(jsonData, epsRecordV1{Symbol: rec.Symbol, Time: rec.Time, Basic: &rec.Basic, Diluted: &rec.Diluted})
		}
	}
	return zw.writeJSONFile(epsHistoryFile, jsonData)
}

// checkEPSHistory refuses values that the store cannot have.
func checkEPSHistory(records []epsRecordV1) error {
	type key struct {
		symbol string
		ms     int64 // the store keeps times in milliseconds
	}
	seen := map[key]bool{}
	for i, rec := range records {
		if rec.Symbol == "" {
			return fmt.Errorf("EPS value %d has no symbol", i+1)
		}
		if rec.Time.IsZero() {
			return fmt.Errorf("EPS value %d of %s has no time", i+1, rec.Symbol)
		}
		if rec.Basic == nil || rec.Diluted == nil {
			return fmt.Errorf("EPS value %d of %s lacks the basic or the diluted value", i+1, rec.Symbol)
		}
		k := key{rec.Symbol, rec.Time.UnixMilli()}
		if seen[k] {
			return fmt.Errorf("%s has two EPS values at %s", rec.Symbol, rec.Time.UTC().Format(time.RFC3339))
		}
		seen[k] = true
	}
	return nil
}

// importEPSHistory creates the values. checkEPSHistory has refused a record without a value.
func importEPSHistory(ctx context.Context, mdStore *marketdata.Store, records []epsRecordV1) error {
	bySymbol := map[string][]marketdata.EPSPoint{}
	for _, rec := range records {
		bySymbol[rec.Symbol] = append(bySymbol[rec.Symbol], marketdata.EPSPoint{Time: rec.Time, Basic: *rec.Basic, Diluted: *rec.Diluted})
	}
	for symbol, points := range bySymbol {
		// The instrument can be deleted or no stock, so the series does not always exist
		if err := mdStore.RegisterEPSSeries(ctx, symbol); err != nil {
			return fmt.Errorf("failed to register the EPS values of %s: %w", symbol, err)
		}
		if err := mdStore.IngestEPSBulk(ctx, symbol, points); err != nil {
			return fmt.Errorf("failed to ingest EPS values for %s: %w", symbol, err)
		}
	}
	return nil
}

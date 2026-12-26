package marketdata

import (
	"context"
	"fmt"
	"io"
	"slices"
	"time"

	"github.com/andresbott/etna/internal/marketdata/importer"
)

// StooqDay is a day of a Stooq file.
type StooqDay struct {
	Point  PricePoint // converted to the price of that day
	Exists bool       // the day already has a price, so an import skips it
}

// StooqPreview tells what an import of a Stooq file would do.
type StooqPreview struct {
	Ticker          string
	First, Last     time.Time // of the file
	RetentionStart  time.Time // the first day that can be imported
	Splits          []Split   // dated up to Last
	SkippedSplits   []Split   // dated after Last, not undone
	Days            []StooqDay
	ExistingOutside []time.Time // sorted unique UTC days that have a price and are not in the file
	Errors          []importer.StooqRowError
}

// stooqData is a parsed Stooq file with its prices converted.
type stooqData struct {
	file            importer.StooqFile
	points          []PricePoint // sorted, never empty
	splits, skipped []Split
}

func (d stooqData) first() time.Time { return d.points[0].Time }
func (d stooqData) last() time.Time  { return d.points[len(d.points)-1].Time }

// PreviewStooq reads a Stooq file for an instrument without storing anything. It reports found=false when no
// instrument has the symbol.
func (s *Store) PreviewStooq(ctx context.Context, symbol string, r io.Reader) (StooqPreview, bool, error) {
	data, found, err := s.loadStooq(ctx, symbol, r)
	if err != nil || !found {
		return StooqPreview{}, false, err
	}
	existing, err := s.pricedDays(ctx, symbol, time.Time{}, time.Time{})
	if err != nil {
		return StooqPreview{}, false, err
	}

	preview := StooqPreview{
		Ticker:         data.file.Ticker,
		First:          data.first(),
		Last:           data.last(),
		RetentionStart: s.PriceRetentionStart(time.Now()),
		Splits:         data.splits,
		SkippedSplits:  data.skipped,
		Days:           make([]StooqDay, 0, len(data.points)),
		Errors:         data.file.Errors,
	}
	for _, p := range data.points {
		day := utcDay(p.Time)
		preview.Days = append(preview.Days, StooqDay{Point: p, Exists: existing[day]})
		delete(existing, day) // what remains is outside the file
	}
	for day := range existing {
		preview.ExistingOutside = append(preview.ExistingOutside, day)
	}
	slices.SortFunc(preview.ExistingOutside, time.Time.Compare)
	return preview, true, nil
}

// ImportStooq stores the days of a Stooq file from start to end, both included, that have no price yet, and returns
// their count. It never changes an existing price. It reports found=false when no instrument has the symbol.
func (s *Store) ImportStooq(
	ctx context.Context, symbol string, r io.Reader, start, end time.Time,
) (added int, found bool, err error) {
	start, end = utcDay(start), utcDay(end)
	if end.Before(start) {
		return 0, false, ValidationError("end date cannot be before the start date")
	}
	if limit := s.PriceRetentionStart(time.Now()); start.Before(limit) {
		return 0, false, ValidationError("start date cannot be before " + limit.Format(time.DateOnly) + ", the limit of the price retention")
	}
	data, found, err := s.loadStooq(ctx, symbol, r)
	if err != nil || !found {
		return 0, false, err
	}
	// Up to the end of the last day: an existing candle can sit at 05:00 UTC.
	existing, err := s.pricedDays(ctx, symbol, data.first(), endOfDay(data.last()))
	if err != nil {
		return 0, false, err
	}

	var missing []PricePoint
	for _, p := range data.points {
		day := utcDay(p.Time)
		if day.Before(start) || day.After(end) || existing[day] {
			continue
		}
		missing = append(missing, p)
	}
	if err := s.IngestPricesBulk(ctx, symbol, missing); err != nil {
		return 0, false, err
	}
	return len(missing), true, nil
}

// loadStooq parses a Stooq file and converts its prices with the splits of the instrument. It reports found=false when
// no instrument has the symbol.
func (s *Store) loadStooq(ctx context.Context, symbol string, r io.Reader) (stooqData, bool, error) {
	id, found, err := s.InstrumentIDBySymbol(ctx, symbol)
	if err != nil {
		return stooqData{}, false, fmt.Errorf("failed to find instrument %q: %w", symbol, err)
	}
	if !found {
		return stooqData{}, false, nil
	}
	file, err := importer.ParseStooq(r)
	if err != nil {
		return stooqData{}, false, fmt.Errorf("failed to read the Stooq file for %q: %w", symbol, err)
	}
	splits, err := s.ListSplits(ctx, id)
	if err != nil {
		return stooqData{}, false, fmt.Errorf("failed to list the splits of %q: %w", symbol, err)
	}

	data := stooqData{file: file, points: PricePointsFromImporter(file.Points)}
	last := data.last()
	for _, sp := range splits {
		if utcDay(sp.Date).After(last) {
			data.skipped = append(data.skipped, sp)
		} else {
			data.splits = append(data.splits, sp)
		}
	}
	for i, p := range data.points {
		data.points[i] = unadjustPrice(data.splits, p, last)
	}
	return data, true, nil
}

// unadjustPrice is the inverse of adjustPrice: it converts a candle in the shares of lastFileDay into the shares of its
// own day. A Stooq file knows only the splits up to its last day, so a later split must not count.
func unadjustPrice(splits []Split, p PricePoint, lastFileDay time.Time) PricePoint {
	f := factorFromSplits(splits, p.Time, lastFileDay)
	p.Open *= f
	p.High *= f
	p.Low *= f
	p.Close *= f
	p.Volume /= f
	return p
}

// pricedDays returns the UTC days that have a price in [start, end]. Zero times mean unbounded.
func (s *Store) pricedDays(ctx context.Context, symbol string, start, end time.Time) (map[time.Time]bool, error) {
	recs, err := s.PriceHistory(ctx, symbol, start, end)
	if err != nil {
		return nil, err
	}
	days := make(map[time.Time]bool, len(recs))
	for _, r := range recs {
		days[utcDay(r.Time)] = true
	}
	return days, nil
}

package marketdata

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/go-bumbu/timeseries"

	"github.com/andresbott/etna/internal/marketdata/importer"
)

// PricePoint is a single OHLCV candle at a point in time.
type PricePoint struct {
	Time   time.Time
	Open   float64
	High   float64
	Low    float64
	Close  float64
	Volume float64
}

// PriceRecord is a stored OHLCV candle for a symbol.
type PriceRecord struct {
	Symbol string
	Time   time.Time
	Open   float64
	High   float64
	Low    float64
	Close  float64
	Volume float64
}

func (p PricePoint) values() map[string]float64 {
	return map[string]float64{
		"open": p.Open, "high": p.High, "low": p.Low, "close": p.Close, "volume": p.Volume,
	}
}

func pointToPriceRecord(symbol string, p timeseries.Point) PriceRecord {
	return PriceRecord{
		Symbol: symbol,
		Time:   p.Time,
		Open:   p.Values["open"],
		High:   p.Values["high"],
		Low:    p.Values["low"],
		Close:  p.Values["close"],
		Volume: p.Values["volume"],
	}
}

// IngestPrice records a single OHLCV candle. The instrument's series must already exist
// (defined by CreateInstrument); this does not auto-register it.
func (s *Store) IngestPrice(ctx context.Context, symbol string, p PricePoint) error {
	if symbol == "" {
		return errors.New("instrument symbol cannot be empty")
	}
	if err := s.store.Write(ctx, seriesName(symbol), timeseries.Point{Time: p.Time.UTC(), Values: p.values()}); err != nil {
		return fmt.Errorf("failed to write price for %q: %w", symbol, err)
	}
	return nil
}

// IngestPricesBulk records many OHLCV candles in one transaction. The instrument's series must
// already exist (defined by CreateInstrument); this does not auto-register it.
func (s *Store) IngestPricesBulk(ctx context.Context, symbol string, points []PricePoint) error {
	if symbol == "" {
		return errors.New("instrument symbol cannot be empty")
	}
	if len(points) == 0 {
		return nil
	}
	pts := make([]timeseries.Point, len(points))
	for i, p := range points {
		pts[i] = timeseries.Point{Time: p.Time.UTC(), Values: p.values()}
	}
	if err := s.store.WriteMany(ctx, seriesName(symbol), pts); err != nil {
		return fmt.Errorf("failed to bulk write prices for %q: %w", symbol, err)
	}
	return nil
}

// IngestMissingPrices stores the points on UTC days that have no price yet, and returns them. It reads the days again
// right before the write, so it keeps a day that another import has stored since the caller looked. The first point of
// a repeated day wins.
func (s *Store) IngestMissingPrices(ctx context.Context, symbol string, points []PricePoint) (written []PricePoint, err error) {
	if symbol == "" {
		return nil, errors.New("instrument symbol cannot be empty")
	}
	if len(points) == 0 {
		return nil, nil
	}
	first, last := points[0].Time, points[0].Time
	for _, p := range points {
		if p.Time.Before(first) {
			first = p.Time
		}
		if p.Time.After(last) {
			last = p.Time
		}
	}

	s.missingPrices.Lock()
	defer s.missingPrices.Unlock()

	// Whole days: the stored candle of a day can have another hour than the point.
	priced, err := s.pricedDays(ctx, symbol, utcDay(first), endOfDay(last))
	if err != nil {
		return nil, err
	}
	for _, p := range points {
		day := utcDay(p.Time)
		if priced[day] {
			continue
		}
		priced[day] = true
		written = append(written, p)
	}
	if err := s.IngestPricesBulk(ctx, symbol, written); err != nil {
		return nil, err
	}
	return written, nil
}

// PriceHistory returns OHLCV candles in [start, end]. Zero times mean unbounded.
// Returns nil when the series does not exist.
func (s *Store) PriceHistory(ctx context.Context, symbol string, start, end time.Time) ([]PriceRecord, error) {
	if symbol == "" {
		return nil, errors.New("instrument symbol cannot be empty")
	}
	points, err := s.store.Range(ctx, seriesName(symbol), start, end)
	if err != nil {
		if errors.Is(err, timeseries.ErrSeriesNotFound) {
			return nil, nil
		}
		return nil, fmt.Errorf("failed to list prices for %q: %w", symbol, err)
	}
	out := make([]PriceRecord, len(points))
	for i, p := range points {
		out[i] = pointToPriceRecord(symbol, p)
	}
	return out, nil
}

// LatestPrice returns the most recent candle. The bool is false, without an error, when there
// is none: the record is then a zero price, so check it before using the record. As with PriceAt,
// a partial candle (the newest timestamp missing an OHLCV leg) is rejected with an error
// rather than zero-filled, so it can never silently feed a corrupt price.
func (s *Store) LatestPrice(ctx context.Context, symbol string) (PriceRecord, bool, error) {
	if symbol == "" {
		return PriceRecord{}, false, errors.New("instrument symbol cannot be empty")
	}
	p, cov, err := s.store.Latest(ctx, seriesName(symbol))
	if err != nil {
		if errors.Is(err, timeseries.ErrSeriesNotFound) {
			return PriceRecord{}, false, nil
		}
		return PriceRecord{}, false, fmt.Errorf("failed to get latest price for %q: %w", symbol, err)
	}
	switch cov {
	case timeseries.CoverageNone:
		return PriceRecord{}, false, nil
	case timeseries.CoveragePartial:
		return PriceRecord{}, false, fmt.Errorf("partial price candle for %q at latest timestamp", symbol)
	case timeseries.CoverageFull:
		// every field is there
	}
	return pointToPriceRecord(symbol, p), true, nil
}

// PriceAt returns the as-of candle (each field's latest value ≤ t). Record.Time is t.
// The bool is false, without an error, when there is no data at or before t: the record is then
// a zero price, so check it before using the record. Used for portfolio valuation (Close).
//
// The store's At is best-effort per field, so it can return a partial snapshot
// (some OHLCV legs missing) when a field has a gap in its history. Since candles
// are always written whole, a partial snapshot is an anomaly: rather than
// silently zero-filling the missing legs into a real-looking candle (which would
// corrupt valuation), PriceAt rejects anything short of full coverage.
func (s *Store) PriceAt(ctx context.Context, symbol string, t time.Time) (PriceRecord, bool, error) {
	if symbol == "" {
		return PriceRecord{}, false, errors.New("instrument symbol cannot be empty")
	}
	p, cov, err := s.store.At(ctx, seriesName(symbol), t)
	if err != nil {
		if errors.Is(err, timeseries.ErrSeriesNotFound) {
			return PriceRecord{}, false, nil
		}
		return PriceRecord{}, false, fmt.Errorf("failed to get price for %q at %v: %w", symbol, t, err)
	}
	switch cov {
	case timeseries.CoverageNone:
		return PriceRecord{}, false, nil
	case timeseries.CoveragePartial:
		return PriceRecord{}, false, fmt.Errorf("partial price candle for %q at %v", symbol, t)
	case timeseries.CoverageFull:
		// every field is there
	}
	return pointToPriceRecord(symbol, p), true, nil
}

// adjustPrice converts a candle into today's shares: prices are divided by the split factor, the volume multiplied.
func adjustPrice(splits []Split, rec PriceRecord, now time.Time) PriceRecord {
	f := factorFromSplits(splits, rec.Time, now)
	rec.Open /= f
	rec.High /= f
	rec.Low /= f
	rec.Close /= f
	rec.Volume *= f
	return rec
}

// AdjustedPriceHistory is PriceHistory with the candles converted into today's shares.
func (s *Store) AdjustedPriceHistory(ctx context.Context, symbol string, start, end time.Time) ([]PriceRecord, error) {
	recs, err := s.PriceHistory(ctx, symbol, start, end)
	if err != nil || len(recs) == 0 {
		return recs, err
	}
	splits, err := s.splitsBySymbol(ctx, symbol)
	if err != nil {
		return nil, err
	}
	now := time.Now()
	for i := range recs {
		recs[i] = adjustPrice(splits, recs[i], now)
	}
	return recs, nil
}

// candleLookback is the first, short window that AdjustedPriceAt searches for the candle of an as-of price.
const candleLookback = 14 * 24 * time.Hour

// AdjustedPriceAt is PriceAt with the candle converted into today's shares. PriceAt returns the query time as
// Record.Time, so the conversion starts from the time of the newest candle at or before t instead.
func (s *Store) AdjustedPriceAt(ctx context.Context, symbol string, t time.Time) (PriceRecord, bool, error) {
	rec, found, err := s.PriceAt(ctx, symbol, t)
	if err != nil || !found {
		return rec, found, err
	}
	splits, err := s.splitsBySymbol(ctx, symbol)
	if err != nil {
		return PriceRecord{}, false, err
	}
	candle := rec
	if len(splits) > 0 {
		candle.Time, err = s.candleTime(ctx, symbol, t, splits)
		if err != nil {
			return PriceRecord{}, false, err
		}
	}
	adjusted := adjustPrice(splits, candle, time.Now())
	adjusted.Time = rec.Time
	return adjusted, true, nil
}

// candleTime returns the time to convert the as-of candle of t from. Splits after t apply to every candle, so only the
// newest split on or before t matters: a candle on or after it has the factor of t itself, and t is returned without
// reading the exact time. Only a candle before that split needs its exact time, as an older split may apply to it too.
func (s *Store) candleTime(ctx context.Context, symbol string, t time.Time, splits []Split) (time.Time, error) {
	day := utcDay(t)
	var last time.Time
	for _, sp := range splits {
		if !sp.Date.After(day) {
			last = sp.Date
		}
	}
	if last.IsZero() {
		return t, nil
	}
	name := seriesName(symbol)
	start := t.Add(-candleLookback)
	if start.Before(last) {
		start = last
	}
	for _, window := range [][2]time.Time{{start, t}, {last, start.Add(-time.Millisecond)}} {
		if window[1].Before(window[0]) {
			continue
		}
		_, ok, err := s.lastCloseTime(ctx, name, window[0], window[1])
		if err != nil {
			return time.Time{}, err
		}
		if ok {
			return t, nil
		}
	}
	// no candle since the split: the candle is older, so read it exactly
	ts, ok, err := s.lastCloseTime(ctx, name, time.Time{}, last.Add(-time.Millisecond))
	if err != nil {
		return time.Time{}, err
	}
	if !ok {
		return t, nil
	}
	return ts, nil
}

// lastCloseTime returns the time of the newest close sample in [start, end].
func (s *Store) lastCloseTime(ctx context.Context, name string, start, end time.Time) (time.Time, bool, error) {
	samples, err := s.store.FieldRange(ctx, name, "close", start, end)
	if err != nil {
		return time.Time{}, false, fmt.Errorf("failed to get candle time of %q: %w", name, err)
	}
	if len(samples) == 0 {
		return time.Time{}, false, nil
	}
	return samples[len(samples)-1].Time, true, nil
}

// AdjustedLatestPrice is LatestPrice with the candle converted into today's shares.
func (s *Store) AdjustedLatestPrice(ctx context.Context, symbol string) (PriceRecord, bool, error) {
	rec, found, err := s.LatestPrice(ctx, symbol)
	if err != nil || !found {
		return rec, found, err
	}
	splits, err := s.splitsBySymbol(ctx, symbol)
	if err != nil {
		return PriceRecord{}, false, err
	}
	return adjustPrice(splits, rec, time.Now()), true, nil
}

// EditPrice overwrites the candle at its timestamp. The date is the record's identity and cannot
// be changed: if a non-zero oldTime differs from p.Time, EditPrice returns ErrDateImmutable and
// changes nothing. A zero oldTime, or oldTime equal to p.Time, is a plain upsert at p.Time.
func (s *Store) EditPrice(ctx context.Context, symbol string, oldTime time.Time, p PricePoint) error {
	if symbol == "" {
		return errors.New("instrument symbol cannot be empty")
	}
	if !oldTime.IsZero() && !oldTime.Equal(p.Time) {
		return fmt.Errorf("cannot edit price for %q: %w", symbol, ErrDateImmutable)
	}
	return s.IngestPrice(ctx, symbol, p)
}

// DeletePriceAt removes the candle at exactly t.
func (s *Store) DeletePriceAt(ctx context.Context, symbol string, t time.Time) error {
	if symbol == "" {
		return errors.New("instrument symbol cannot be empty")
	}
	deleted, err := s.store.Delete(ctx, seriesName(symbol), t)
	if err != nil {
		return fmt.Errorf("failed to delete price for %q: %w", symbol, err)
	}
	if !deleted {
		return fmt.Errorf("no price for %q at %s: %w", symbol, t.Format(time.DateOnly), ErrRecordNotFound)
	}
	return nil
}

// DeletePricesInRange removes the candles of the UTC days from start to end, both included. A symbol without a price
// series has nothing to delete, which is no error.
func (s *Store) DeletePricesInRange(ctx context.Context, symbol string, start, end time.Time) error {
	if symbol == "" {
		return errors.New("instrument symbol cannot be empty")
	}
	first, last := utcDay(start), utcDay(end)
	if last.Before(first) {
		return ValidationError("end date cannot be before the start date")
	}
	err := s.store.DeleteRange(ctx, seriesName(symbol), first, endOfDay(last))
	if err != nil && !errors.Is(err, timeseries.ErrSeriesNotFound) {
		return fmt.Errorf("failed to delete prices for %q: %w", symbol, err)
	}
	return nil
}

// endOfDay returns the last millisecond of the UTC day of t. The series store times in milliseconds.
func endOfDay(t time.Time) time.Time {
	return utcDay(t).Add(24*time.Hour - time.Millisecond)
}

// PricePointsFromImporter converts points yielded by marketdata/importer into the form
// expected by IngestMissingPrices and IngestPricesBulk. Use this when writing importer results to the store.
func PricePointsFromImporter(pts []importer.PricePoint) []PricePoint {
	if len(pts) == 0 {
		return nil
	}
	out := make([]PricePoint, len(pts))
	for i, p := range pts {
		out[i] = PricePoint{Time: p.Time, Open: p.Open, High: p.High, Low: p.Low, Close: p.Close, Volume: p.Volume}
	}
	return out
}

// Maintenance runs retention cleanup and per-field bucket aggregation.
func (s *Store) Maintenance(ctx context.Context) error {
	return s.store.Maintain(ctx)
}

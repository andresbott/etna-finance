package accounting

import (
	"context"
	"errors"
	"fmt"
	"time"

	"golang.org/x/text/currency"
)

// ErrInstrumentNotFound means that the instrument does not exist, or is deleted.
var ErrInstrumentNotFound = errors.New("instrument not found")

// Instrument holds what the accounting store needs to know of a tradeable instrument.
type Instrument struct {
	Symbol   string
	Currency currency.Unit
}

// MarketData is what the accounting store needs from market data. app/ passes the implementation in, see
// app/adapter. Pass a literal nil to run without market data, never a nil pointer in this interface.
type MarketData interface {
	// GetInstrument returns ErrInstrumentNotFound for a missing or deleted instrument.
	GetInstrument(ctx context.Context, id uint) (Instrument, error)
	// PriceAt returns the latest closing price at or before t, which must be in UTC, in today's shares: the stored
	// price is converted with the splits after its candle. The bool is false, without an error, when there is none.
	PriceAt(ctx context.Context, symbol string, t time.Time) (float64, bool, error)
	// RateAt returns the latest rate at or before t, which must be in UTC: how much of secondary one unit of main
	// buys. The bool is false, without an error, when there is none.
	RateAt(ctx context.Context, main, secondary string, t time.Time) (float64, bool, error)
	// Splits returns the active splits of an instrument, in any order. It returns none for an unknown instrument.
	Splits(ctx context.Context, instrumentID uint) ([]Split, error)
}

// Split is a split of the shares of an instrument: on Date, From old shares become To new ones.
type Split struct {
	Date     time.Time
	From, To float64
}

// instrumentSplits holds the active splits of the instruments of a write, by instrument ID. A write loads them before
// it opens its transaction, so that it reads no market data inside it.
type instrumentSplits map[uint][]Split

// loadSplits returns the active splits of the instruments. Without market data, there are none.
func (store *Store) loadSplits(ctx context.Context, instrumentIDs ...uint) (instrumentSplits, error) {
	splits := instrumentSplits{}
	if store.marketData == nil {
		return splits, nil
	}
	for _, id := range instrumentIDs {
		if _, ok := splits[id]; ok {
			continue
		}
		list, err := store.marketData.Splits(ctx, id)
		if err != nil {
			return nil, fmt.Errorf("failed to load the splits of instrument %d: %w", id, err)
		}
		splits[id] = list
	}
	return splits, nil
}

// SplitFactorBetween is the split factor rule of the store, for the splits of one instrument: see splitFactorBetween.
// A backup needs it to follow the shares of its transactions like the store does.
func SplitFactorBetween(splits []Split, from, to time.Time) float64 {
	return splitFactorBetween(splits, from, to)
}

// splitFactorBetween returns the factor that converts a share count of the day from into one of the day to: the product
// of To / From of the splits with day(from) < split date <= day(to), as UTC calendar days, and the inverse when from is
// after to. It is 1 without splits.
func splitFactorBetween(splits []Split, from, to time.Time) float64 {
	a, b := utcDay(from), utcDay(to)
	reverse := a.After(b)
	if reverse {
		a, b = b, a
	}
	factor := 1.0
	for _, sp := range splits {
		if d := utcDay(sp.Date); d.After(a) && !d.After(b) {
			factor *= sp.To / sp.From
		}
	}
	if reverse {
		return 1 / factor
	}
	return factor
}

// utcDay returns the UTC calendar day of t.
func utcDay(t time.Time) time.Time {
	y, m, d := t.UTC().Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

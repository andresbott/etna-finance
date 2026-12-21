package accounting

import (
	"context"
	"errors"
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
	// PriceAt returns the latest closing price at or before t, which must be in UTC. The bool is false, without an
	// error, when there is none.
	PriceAt(ctx context.Context, symbol string, t time.Time) (float64, bool, error)
	// RateAt returns the latest rate at or before t, which must be in UTC: how much of secondary one unit of main
	// buys. The bool is false, without an error, when there is none.
	RateAt(ctx context.Context, main, secondary string, t time.Time) (float64, bool, error)
}

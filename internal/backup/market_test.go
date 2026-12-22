package backup

import (
	"context"
	"errors"
	"time"

	"github.com/andresbott/etna/internal/accounting"
	"github.com/andresbott/etna/internal/marketdata"
)

// testMarketData adapts the market data store for the accounting store, as app/adapter does. This package cannot
// import app/, not even in a test.
func testMarketData(store *marketdata.Store) accounting.MarketData {
	return marketAdapter{store}
}

type marketAdapter struct{ store *marketdata.Store }

func (m marketAdapter) GetInstrument(ctx context.Context, id uint) (accounting.Instrument, error) {
	inst, err := m.store.GetInstrument(ctx, id)
	if errors.Is(err, marketdata.ErrInstrumentNotFound) {
		return accounting.Instrument{}, accounting.ErrInstrumentNotFound
	}
	return accounting.Instrument{Symbol: inst.Symbol, Currency: inst.Currency}, err
}

func (m marketAdapter) PriceAt(ctx context.Context, symbol string, t time.Time) (float64, bool, error) {
	price, found, err := m.store.AdjustedPriceAt(ctx, symbol, t)
	return price.Close, found, err
}

func (m marketAdapter) Splits(ctx context.Context, instrumentID uint) ([]accounting.Split, error) {
	splits, err := m.store.ListSplits(ctx, instrumentID)
	if err != nil {
		return nil, err
	}
	out := make([]accounting.Split, len(splits))
	for i, sp := range splits {
		out[i] = accounting.Split{Date: sp.Date, From: sp.From, To: sp.To}
	}
	return out, nil
}

func (m marketAdapter) RateAt(ctx context.Context, main, secondary string, t time.Time) (float64, bool, error) {
	rate, found, err := m.store.RateAt(ctx, main, secondary, t)
	return rate.Rate, found, err
}

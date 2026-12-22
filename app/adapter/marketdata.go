// Package adapter connects the modules of internal/: it implements the interfaces that a module declares with the
// stores of another one.
package adapter

import (
	"context"
	"errors"
	"time"

	"github.com/andresbott/etna/internal/accounting"
	"github.com/andresbott/etna/internal/marketdata"
)

// MarketData makes the market data store usable by the accounting store. A nil store gives a nil interface, which the
// accounting store reads as "no market data".
func MarketData(store *marketdata.Store) accounting.MarketData {
	if store == nil {
		return nil
	}
	return marketData{store: store}
}

type marketData struct {
	store *marketdata.Store
}

func (m marketData) GetInstrument(ctx context.Context, id uint) (accounting.Instrument, error) {
	inst, err := m.store.GetInstrument(ctx, id)
	if errors.Is(err, marketdata.ErrInstrumentNotFound) {
		return accounting.Instrument{}, accounting.ErrInstrumentNotFound
	}
	if err != nil {
		return accounting.Instrument{}, err
	}
	return accounting.Instrument{Symbol: inst.Symbol, Currency: inst.Currency}, nil
}

func (m marketData) PriceAt(ctx context.Context, symbol string, t time.Time) (float64, bool, error) {
	price, found, err := m.store.AdjustedPriceAt(ctx, symbol, t)
	return price.Close, found, err
}

func (m marketData) Splits(ctx context.Context, instrumentID uint) ([]accounting.Split, error) {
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

func (m marketData) RateAt(ctx context.Context, main, secondary string, t time.Time) (float64, bool, error) {
	rate, found, err := m.store.RateAt(ctx, main, secondary, t)
	return rate.Rate, found, err
}

package adapter

import (
	"context"
	"errors"
	"time"

	"github.com/andresbott/etna/internal/accounting"
	"github.com/andresbott/etna/internal/marketdata"
	"github.com/andresbott/etna/internal/papertrading"
)

// PaperTradingMarketData makes the market data store usable by the paper trading store.
func PaperTradingMarketData(store *marketdata.Store) papertrading.MarketData {
	return paperMarketData{store: store}
}

type paperMarketData struct {
	store *marketdata.Store
}

func (m paperMarketData) Instrument(ctx context.Context, id uint) (papertrading.Instrument, bool, error) {
	inst, err := m.store.GetInstrument(ctx, id)
	if errors.Is(err, marketdata.ErrInstrumentNotFound) {
		return papertrading.Instrument{}, false, nil
	}
	if err != nil {
		return papertrading.Instrument{}, false, err
	}
	return papertrading.Instrument{ID: inst.ID, Symbol: inst.Symbol, Name: inst.Name, Currency: inst.Currency.String()}, true, nil
}

func (m paperMarketData) Closes(ctx context.Context, symbol string) ([]papertrading.Quote, error) {
	candles, err := m.store.PriceHistory(ctx, symbol, time.Time{}, time.Time{})
	if err != nil {
		return nil, err
	}
	out := make([]papertrading.Quote, 0, len(candles))
	for _, c := range candles {
		out = appendQuote(out, c.Time, c.Close)
	}
	return out, nil
}

func (m paperMarketData) Rates(ctx context.Context, main, secondary string) ([]papertrading.Quote, error) {
	rates, err := m.store.RateHistory(ctx, main, secondary, time.Time{}, time.Time{})
	if err != nil {
		return nil, err
	}
	out := make([]papertrading.Quote, 0, len(rates))
	for _, r := range rates {
		out = appendQuote(out, r.Time, r.Rate)
	}
	return out, nil
}

// appendQuote adds a quote for the UTC day of t. A value of 0 comes from a candle that lacks it, and counts as none.
func appendQuote(quotes []papertrading.Quote, t time.Time, value float64) []papertrading.Quote {
	if value <= 0 {
		return quotes
	}
	y, m, d := t.UTC().Date()
	return append(quotes, papertrading.Quote{Date: time.Date(y, m, d, 0, 0, 0, 0, time.UTC), Value: value})
}

func (m paperMarketData) SplitFactor(ctx context.Context, instrumentID uint) (papertrading.SplitFactor, error) {
	splits, err := marketData(m).Splits(ctx, instrumentID)
	if err != nil {
		return nil, err
	}
	return func(from, to time.Time) float64 { return accounting.SplitFactorBetween(splits, from, to) }, nil
}

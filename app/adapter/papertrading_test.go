package adapter

import (
	"slices"
	"testing"
	"time"

	"github.com/glebarez/sqlite"
	"golang.org/x/text/currency"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"github.com/andresbott/etna/internal/marketdata"
	"github.com/andresbott/etna/internal/papertrading"
)

func june(day, hour int) time.Time { return time.Date(2024, 6, day, hour, 0, 0, 0, time.UTC) }

// newPaperMarket has the instrument VOO with closes on June 3 and 6, a candle without a close on June 5, a split 1 to 4
// on June 6, and an exchange rate of June 4.
func newPaperMarket(t *testing.T) (*marketdata.Store, uint) {
	t.Helper()
	ctx := t.Context()
	db, err := gorm.Open(sqlite.Open("file:"+t.Name()+"?mode=memory&cache=shared"), &gorm.Config{Logger: logger.Discard})
	if err != nil {
		t.Fatal(err)
	}
	store, err := marketdata.NewStore(db)
	if err != nil {
		t.Fatal(err)
	}
	id, err := store.CreateInstrument(ctx, marketdata.Instrument{Symbol: "VOO", Name: "S&P 500", Currency: currency.USD})
	if err != nil {
		t.Fatal(err)
	}
	candle := func(when time.Time, closing float64) marketdata.PricePoint {
		return marketdata.PricePoint{Time: when, Open: 90, High: 110, Low: 20, Close: closing, Volume: 1}
	}
	points := []marketdata.PricePoint{candle(june(6, 4), 25), candle(june(5, 4), 0), candle(june(3, 4), 100)}
	if err := store.IngestPricesBulk(ctx, "VOO", points); err != nil {
		t.Fatal(err)
	}
	split := marketdata.Split{InstrumentID: id, Date: june(6, 0), From: 1, To: 4, Source: marketdata.SplitManual}
	if _, err := store.CreateSplit(ctx, split); err != nil {
		t.Fatal(err)
	}
	if err := store.RegisterPair(ctx, "CHF", "USD"); err != nil {
		t.Fatal(err)
	}
	if err := store.IngestRate(ctx, "CHF", "USD", june(4, 4), 1.1); err != nil {
		t.Fatal(err)
	}
	return store, id
}

func assertQuotes(t *testing.T, what string, got []papertrading.Quote, err error, want ...papertrading.Quote) {
	t.Helper()
	if err != nil {
		t.Errorf("%s: %v", what, err)
	}
	same := func(a, b papertrading.Quote) bool { return a.Date.Equal(b.Date) && a.Value == b.Value }
	if !slices.EqualFunc(got, want, same) {
		t.Errorf("%s: got %+v, want %+v", what, got, want)
	}
}

func TestPaperTradingQuotes(t *testing.T) {
	store, _ := newPaperMarket(t)
	market := PaperTradingMarketData(store)
	closes, err := market.Closes(t.Context(), "VOO")
	assertQuotes(t, "closes as traded, without the missing one", closes, err,
		papertrading.Quote{Date: june(3, 0), Value: 100}, papertrading.Quote{Date: june(6, 0), Value: 25})
	closes, err = market.Closes(t.Context(), "UNKNOWN")
	assertQuotes(t, "closes of an unknown symbol", closes, err)
	rates, err := market.Rates(t.Context(), "CHF", "USD")
	assertQuotes(t, "rates", rates, err, papertrading.Quote{Date: june(4, 0), Value: 1.1})
	rates, err = market.Rates(t.Context(), "CHF", "EUR")
	assertQuotes(t, "rates of an unknown pair", rates, err)
}

func TestPaperTradingInstrument(t *testing.T) {
	store, id := newPaperMarket(t)
	market := PaperTradingMarketData(store)
	inst, found, err := market.Instrument(t.Context(), id)
	if err != nil || !found || inst != (papertrading.Instrument{ID: id, Symbol: "VOO", Name: "S&P 500", Currency: "USD"}) {
		t.Errorf("got %+v, %v, %v", inst, found, err)
	}
	if err := store.DeleteInstrument(t.Context(), id); err != nil {
		t.Fatal(err)
	}
	if _, found, err := market.Instrument(t.Context(), id); err != nil || found {
		t.Errorf("deleted instrument: got found %v, error %v", found, err)
	}
	factor, err := market.SplitFactor(t.Context(), id)
	if err != nil {
		t.Fatal(err)
	}
	if got := factor(june(5, 0), june(7, 0)); got != 4 {
		t.Errorf("factor across the split: got %v, want 4", got)
	}
	if got := factor(june(6, 0), june(7, 0)); got != 1 {
		t.Errorf("factor from the split date: got %v, want 1", got)
	}
}

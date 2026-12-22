package adapter

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/glebarez/sqlite"
	"golang.org/x/text/currency"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"github.com/andresbott/etna/internal/accounting"
	"github.com/andresbott/etna/internal/marketdata"
)

// The accounting store compares with nil to see that there is no market data. A nil pointer in the interface would pass
// that check, and the first read would panic.
func TestMarketDataNilStore(t *testing.T) {
	var missing *marketdata.Store
	market := MarketData(missing)
	if market != nil {
		t.Fatalf("got %#v, want a nil interface", market)
	}
	db, err := gorm.Open(sqlite.Open("file:adapterNilStore?mode=memory&cache=shared"), &gorm.Config{Logger: logger.Discard})
	if err != nil {
		t.Fatal(err)
	}
	store, err := accounting.NewStore(db, market)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.GetInstrument(t.Context(), 1); !errors.Is(err, accounting.ErrInstrumentNotFound) {
		t.Errorf("got error %v, want accounting.ErrInstrumentNotFound", err)
	}
}

// A read that fails is not an instrument, price or rate that does not exist.
func TestMarketDataReadError(t *testing.T) {
	db, err := gorm.Open(sqlite.Open("file:adapterReadError?mode=memory&cache=shared"), &gorm.Config{Logger: logger.Discard})
	if err != nil {
		t.Fatal(err)
	}
	store, err := marketdata.NewStore(db)
	if err != nil {
		t.Fatal(err)
	}
	id, err := store.CreateInstrument(t.Context(), marketdata.Instrument{Symbol: "AAA", Name: "Company", Currency: currency.USD})
	if err != nil {
		t.Fatal(err)
	}
	if err := store.RegisterPair(t.Context(), "CHF", "USD"); err != nil {
		t.Fatal(err)
	}
	market := MarketData(store)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	now := time.Now().UTC()

	for name, read := range map[string]func() (bool, error){
		"instrument": func() (bool, error) { _, err := market.GetInstrument(ctx, id); return false, err },
		"price":      func() (bool, error) { _, found, err := market.PriceAt(ctx, "AAA", now); return found, err },
		"rate":       func() (bool, error) { _, found, err := market.RateAt(ctx, "CHF", "USD", now); return found, err },
	} {
		t.Run(name, func(t *testing.T) {
			found, err := read()
			if found || !errors.Is(err, context.Canceled) || errors.Is(err, accounting.ErrInstrumentNotFound) {
				t.Errorf("got found %v and error %v, want only %v", found, err, context.Canceled)
			}
		})
	}
}

func newSplitMarket(t *testing.T, name string) (accounting.MarketData, uint) {
	t.Helper()
	ctx := t.Context()
	db, err := gorm.Open(sqlite.Open("file:"+name+"?mode=memory&cache=shared"), &gorm.Config{Logger: logger.Discard})
	if err != nil {
		t.Fatal(err)
	}
	store, err := marketdata.NewStore(db)
	if err != nil {
		t.Fatal(err)
	}
	id, err := store.CreateInstrument(ctx, marketdata.Instrument{Symbol: "AAA", Name: "Company", Currency: currency.USD})
	if err != nil {
		t.Fatal(err)
	}
	day := time.Date(2025, 3, 1, 0, 0, 0, 0, time.UTC)
	if _, err := store.CreateSplit(ctx, marketdata.Split{InstrumentID: id, Date: day.AddDate(0, 0, 10), From: 1, To: 10}); err != nil {
		t.Fatal(err)
	}
	if err := store.IngestPrice(ctx, "AAA", marketdata.PricePoint{Time: day, Open: 100, High: 100, Low: 100, Close: 100}); err != nil {
		t.Fatal(err)
	}
	return MarketData(store), id
}

// Splits returns the active splits of an instrument as accounting splits, and none for an unknown instrument.
func TestAdapterSplits(t *testing.T) {
	ctx := t.Context()
	market, id := newSplitMarket(t, "adapterSplits")
	day := time.Date(2025, 3, 1, 0, 0, 0, 0, time.UTC)

	got, err := market.Splits(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	want := []accounting.Split{{Date: day.AddDate(0, 0, 10), From: 1, To: 10}}
	if len(got) != 1 || !got[0].Date.Equal(want[0].Date) || got[0].From != 1 || got[0].To != 10 {
		t.Errorf("got %+v, want %+v", got, want)
	}
	if got, err := market.Splits(ctx, 999); err != nil || len(got) != 0 {
		t.Errorf("unknown instrument: got %+v and error %v, want none", got, err)
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := market.Splits(cancelled, id); !errors.Is(err, context.Canceled) {
		t.Errorf("got error %v, want %v", err, context.Canceled)
	}
}

// PriceAt returns the price in today's shares.
func TestAdapterPriceAt_Adjusted(t *testing.T) {
	ctx := t.Context()
	market, _ := newSplitMarket(t, "adapterPriceAdjusted")
	day := time.Date(2025, 3, 1, 0, 0, 0, 0, time.UTC)

	got, found, err := market.PriceAt(ctx, "AAA", day.AddDate(0, 0, 3))
	if err != nil || !found || got != 10 {
		t.Errorf("got %v, %v, %v; want 10, true, nil", got, found, err)
	}
}

// The fakes of the module tests follow the same contract.
func TestMarketData(t *testing.T) {
	ctx := t.Context()
	db, err := gorm.Open(sqlite.Open("file:adapterMarketData?mode=memory&cache=shared"), &gorm.Config{Logger: logger.Discard})
	if err != nil {
		t.Fatal(err)
	}
	store, err := marketdata.NewStore(db)
	if err != nil {
		t.Fatal(err)
	}
	id, err := store.CreateInstrument(ctx, marketdata.Instrument{Symbol: "AAA", Name: "Company", Currency: currency.USD})
	if err != nil {
		t.Fatal(err)
	}
	deleted, err := store.CreateDeletedInstrument(ctx)
	if err != nil {
		t.Fatal(err)
	}
	day := time.Date(2025, 3, 1, 0, 0, 0, 0, time.UTC)
	candle := marketdata.PricePoint{Time: day, Open: 1, High: 4, Low: 0.5, Close: 2, Volume: 7}
	if err := errors.Join(
		store.IngestPrice(ctx, "AAA", candle),
		store.RegisterPair(ctx, "CHF", "USD"),
		store.IngestRate(ctx, "CHF", "USD", day, 1.25),
	); err != nil {
		t.Fatal(err)
	}
	market := MarketData(store)

	got, err := market.GetInstrument(ctx, id)
	if want := (accounting.Instrument{Symbol: "AAA", Currency: currency.USD}); err != nil || got != want {
		t.Errorf("got %v and error %v, want %v", got, err, want)
	}
	for name, id := range map[string]uint{"missing": 999, "deleted": deleted} {
		if _, err := market.GetInstrument(ctx, id); !errors.Is(err, accounting.ErrInstrumentNotFound) {
			t.Errorf("%s instrument: got error %v, want accounting.ErrInstrumentNotFound", name, err)
		}
	}

	later := day.AddDate(0, 0, 3)
	local := later.In(time.FixedZone("UTC+2", 2*60*60))
	for _, tc := range []struct {
		name      string
		read      func(time.Time) (float64, bool, error)
		at        time.Time
		want      float64
		wantFound bool
		wantErr   bool
	}{
		{"price", func(at time.Time) (float64, bool, error) { return market.PriceAt(ctx, "AAA", at) }, later, 2, true, false},
		{"price before the first", func(at time.Time) (float64, bool, error) { return market.PriceAt(ctx, "AAA", at) }, day.AddDate(0, 0, -1), 0, false, false},
		{"price of an unknown symbol", func(at time.Time) (float64, bool, error) { return market.PriceAt(ctx, "ZZZ", at) }, later, 0, false, false},
		{"price in local time", func(at time.Time) (float64, bool, error) { return market.PriceAt(ctx, "AAA", at) }, local, 0, false, true},
		{"rate", func(at time.Time) (float64, bool, error) { return market.RateAt(ctx, "CHF", "USD", at) }, later, 1.25, true, false},
		{"rate before the first", func(at time.Time) (float64, bool, error) { return market.RateAt(ctx, "CHF", "USD", at) }, day.AddDate(0, 0, -1), 0, false, false},
		{"rate of an unknown pair", func(at time.Time) (float64, bool, error) { return market.RateAt(ctx, "CHF", "EUR", at) }, later, 0, false, false},
		{"rate in local time", func(at time.Time) (float64, bool, error) { return market.RateAt(ctx, "CHF", "USD", at) }, local, 0, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, found, err := tc.read(tc.at)
			if got != tc.want || found != tc.wantFound || (err != nil) != tc.wantErr {
				t.Errorf("got %v, %v, %v; want %v, %v, error %v", got, found, err, tc.want, tc.wantFound, tc.wantErr)
			}
		})
	}
}

package papertrading

import (
	"context"
	"maps"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// fakeMarket is market data in memory. An instrument that is not in instruments is deleted.
type fakeMarket struct {
	instruments map[uint]Instrument
	closes      map[string][]Quote
	rates       map[string][]Quote // by secondary currency
	splits      map[uint]SplitFactor
}

func (m *fakeMarket) Instrument(_ context.Context, id uint) (Instrument, bool, error) {
	inst, ok := m.instruments[id]
	return inst, ok, nil
}

func (m *fakeMarket) Closes(_ context.Context, symbol string) ([]Quote, error) {
	return m.closes[symbol], nil
}

func (m *fakeMarket) Rates(_ context.Context, _, secondary string) ([]Quote, error) {
	return m.rates[secondary], nil
}

func (m *fakeMarket) SplitFactor(_ context.Context, id uint) (SplitFactor, error) {
	if f, ok := m.splits[id]; ok {
		return f, nil
	}
	return noSplit, nil
}

// quotes returns the values by date, in ascending order.
func quotes(byDate map[string]float64) []Quote {
	out := make([]Quote, 0, len(byDate))
	for _, date := range slices.Sorted(maps.Keys(byDate)) {
		out = append(out, Quote{Date: day(date), Value: byDate[date]})
	}
	return out
}

// newMarket has the instruments 1 (VWRL, CHF), 2 (VOO, USD) and 3 (SPICHA, CHF), without prices.
func newMarket() *fakeMarket {
	return &fakeMarket{
		instruments: map[uint]Instrument{
			1: {ID: 1, Symbol: "VWRL", Name: "World", Currency: "CHF"},
			2: {ID: 2, Symbol: "VOO", Name: "S&P 500", Currency: "USD"},
			3: {ID: 3, Symbol: "SPICHA", Name: "Swiss", Currency: "CHF"},
		},
		closes: map[string][]Quote{},
		rates:  map[string][]Quote{},
		splits: map[uint]SplitFactor{},
	}
}

func newTestStore(t *testing.T, market MarketData, today string) *Store {
	t.Helper()
	return newTestStoreAt(t, market, day(today).Add(12*time.Hour))
}

func newTestStoreAt(t *testing.T, market MarketData, now time.Time) *Store {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "test.db")), &gorm.Config{Logger: logger.Discard})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if sqlDB, err := db.DB(); err == nil {
			_ = sqlDB.Close()
		}
	})
	store, err := NewStore(db, market, "CHF", WithClock(func() time.Time { return now }))
	if err != nil {
		t.Fatal(err)
	}
	return store
}

func newScenario(t *testing.T, s *Store, name string, trades ...Trade) uint {
	t.Helper()
	sc, err := s.CreateScenario(t.Context(), name, "")
	if err != nil {
		t.Fatal(err)
	}
	for _, tr := range trades {
		if _, err := s.CreateTrade(t.Context(), sc.ID, tr); err != nil {
			t.Fatalf("create trade %+v: %v", tr, err)
		}
	}
	return sc.ID
}

func listTrades(t *testing.T, s *Store, scenarioID uint) []Trade {
	t.Helper()
	trades, err := s.ListTrades(t.Context(), scenarioID)
	if err != nil {
		t.Fatal(err)
	}
	sortTrades(trades)
	return trades
}

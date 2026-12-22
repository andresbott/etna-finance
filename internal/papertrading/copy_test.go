package papertrading

import (
	"errors"
	"testing"
)

func copyMarket() *fakeMarket {
	market := newMarket()
	market.closes["SPICHA"] = quotes(map[string]float64{"2024-01-10": 50, "2024-02-12": 60})
	return market
}

func mustCopy(t *testing.T, s *Store, id uint, req CopyRequest) []Trade {
	t.Helper()
	sc, err := s.CopyScenario(t.Context(), id, req)
	if err != nil {
		t.Fatal(err)
	}
	return listTrades(t, s, sc.ID)
}

func assertTrade(t *testing.T, got Trade, typ TradeType, instrumentID uint, date string, quantity, price float64) {
	t.Helper()
	if got.Type != typ || got.InstrumentID != instrumentID || !got.Date.Equal(day(date)) || !near(got.Quantity, quantity) || got.Price != price {
		t.Errorf("got %+v, want %s of %v@%v on %s", got, typ, quantity, price, date)
	}
}

func assertNoCopy(t *testing.T, s *Store) {
	t.Helper()
	scenarios, err := s.listScenarios(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if len(scenarios) != 1 {
		t.Errorf("got scenarios %+v, want only the source", scenarios)
	}
}

func TestCopy_Plain(t *testing.T) {
	s := newTestStore(t, newMarket(), "2024-07-01")
	id := newScenario(t, s, "a", buy(0, "2024-01-10", 10, 100), sell(0, "2024-02-10", 5, 120))
	sc, err := s.CopyScenario(t.Context(), id, CopyRequest{Name: "b", Description: "text"})
	if err != nil {
		t.Fatal(err)
	}
	if sc.Name != "b" || sc.Description != "text" {
		t.Errorf("got %+v", sc)
	}
	copied := listTrades(t, s, sc.ID)
	if len(copied) != 2 {
		t.Fatalf("got %+v, want 2 trades", copied)
	}
	assertTrade(t, copied[0], Buy, 1, "2024-01-10", 10, 100)
	assertTrade(t, copied[1], Sell, 1, "2024-02-10", 5, 120)

	if err := s.DeleteScenario(t.Context(), sc.ID); err != nil {
		t.Fatal(err)
	}
	if got := listTrades(t, s, id); len(got) != 2 {
		t.Errorf("the source changed: got %+v", got)
	}
}

func TestCopy_Replace(t *testing.T) {
	market := copyMarket()
	s := newTestStore(t, market, "2024-07-01")
	kept := usd(buy(0, "2024-01-10", 1, 400))
	id := newScenario(t, s, "a", buy(0, "2024-01-10", 10, 100), sell(0, "2024-02-12", 5, 120), kept)
	got := mustCopy(t, s, id, CopyRequest{Name: "b", Replace: map[uint]uint{1: 3}})
	if len(got) != 3 {
		t.Fatalf("got %+v, want 3 trades", got)
	}
	bySymbol := tradesOf(got, 3)
	assertTrade(t, bySymbol[0], Buy, 3, "2024-01-10", 20, 50)
	assertTrade(t, bySymbol[1], Sell, 3, "2024-02-12", 10, 60)
	assertTrade(t, tradesOf(got, 2)[0], Buy, 2, "2024-01-10", 1, 400)
}

func TestCopy_ReplaceMovesDate(t *testing.T) {
	s := newTestStore(t, copyMarket(), "2024-07-01")
	id := newScenario(t, s, "a", buy(0, "2024-01-10", 10, 100), sell(0, "2024-02-09", 10, 120)) // Friday
	got := mustCopy(t, s, id, CopyRequest{Name: "b", Replace: map[uint]uint{1: 3}})
	assertTrade(t, got[1], Sell, 3, "2024-02-12", 20, 60)
}

func TestCopy_ReplaceWithSplits(t *testing.T) {
	market := copyMarket()
	market.closes["SPICHA"] = quotes(map[string]float64{"2024-01-10": 50, "2024-02-12": 15})
	market.splits[1] = splitOn("2024-02-01", 2)
	market.splits[3] = splitOn("2024-02-01", 4)
	s := newTestStore(t, market, "2024-07-01")
	id := newScenario(t, s, "a", buy(0, "2024-01-10", 10, 100), sell(0, "2024-02-12", 10, 60)) // half of 20
	got := mustCopy(t, s, id, CopyRequest{Name: "b", Replace: map[uint]uint{1: 3}})
	assertTrade(t, got[0], Buy, 3, "2024-01-10", 20, 50)
	assertTrade(t, got[1], Sell, 3, "2024-02-12", 40, 15) // half of 80
}

func TestCopy_Currency(t *testing.T) {
	market := newMarket()
	market.closes["VOO"] = quotes(map[string]float64{"2024-01-10": 125, "2024-01-02": 125})
	market.rates["USD"] = quotes(map[string]float64{"2024-01-09": 1.25})
	s := newTestStore(t, market, "2024-07-01")
	id := newScenario(t, s, "a", buy(0, "2024-01-10", 10, 100))
	got := mustCopy(t, s, id, CopyRequest{Name: "b", Replace: map[uint]uint{1: 2}})
	assertTrade(t, got[0], Buy, 2, "2024-01-10", 10, 125)

	early := newScenario(t, s, "early", buy(0, "2024-01-02", 10, 100))
	_, err := s.CopyScenario(t.Context(), early, CopyRequest{Name: "c", Replace: map[uint]uint{1: 2}})
	var missing *MissingRateError
	if !errors.As(err, &missing) || missing.Error() != "no exchange rate for USD on or before 2024-01-02" {
		t.Errorf("got error %v, want a MissingRateError for USD", err)
	}
}

func TestCopy_MissingPrice(t *testing.T) {
	market := copyMarket()
	s := newTestStore(t, market, "2024-07-01")
	id := newScenario(t, s, "a", buy(0, "2024-01-10", 10, 100), buy(0, "2024-07-01", 10, 100))
	_, err := s.CopyScenario(t.Context(), id, CopyRequest{Name: "b", Replace: map[uint]uint{1: 3}})
	var missing *MissingPriceError
	if !errors.As(err, &missing) || missing.Symbol != "SPICHA" || !missing.Date.Equal(day("2024-07-01")) {
		t.Errorf("got error %v, want a MissingPriceError for the buy of today", err)
	}
	assertNoCopy(t, s)
}

func TestCopy_Validation(t *testing.T) {
	market := copyMarket()
	s := newTestStore(t, market, "2024-07-01")
	id := newScenario(t, s, "a", buy(0, "2024-01-10", 10, 100), usd(buy(0, "2024-01-10", 10, 100)))
	for name, req := range map[string]CopyRequest{
		"target in the scenario":     {Name: "b", Replace: map[uint]uint{1: 2}},
		"same target twice":          {Name: "b", Replace: map[uint]uint{1: 3, 2: 3}},
		"unknown target":             {Name: "b", Replace: map[uint]uint{1: 99}},
		"source not in the scenario": {Name: "b", Replace: map[uint]uint{3: 1}},
		"duplicate name":             {Name: "a"},
	} {
		_, err := s.CopyScenario(t.Context(), id, req)
		assertValidation(t, name, err)
	}
	assertNoCopy(t, s)
	if _, err := s.CopyScenario(t.Context(), 99, CopyRequest{Name: "b"}); !errors.Is(err, ErrScenarioNotFound) {
		t.Errorf("unknown scenario: got error %v", err)
	}
}

func TestCopy_Oversold(t *testing.T) {
	market := copyMarket()
	s := newTestStore(t, market, "2024-07-01")
	id := newScenario(t, s, "a", buy(0, "2024-01-10", 10, 100), sell(0, "2024-02-12", 10, 120))
	market.splits[1] = splitOn("2024-02-01", 0.1)
	_, err := s.CopyScenario(t.Context(), id, CopyRequest{Name: "b", Replace: map[uint]uint{1: 3}})
	var oversold *OversoldError
	if !errors.As(err, &oversold) || oversold.Symbol != "VWRL" {
		t.Errorf("got error %v, want an OversoldError of VWRL", err)
	}
	assertNoCopy(t, s)
}

func TestCopy_ReplaceDeletedInstrument(t *testing.T) {
	market := copyMarket()
	s := newTestStore(t, market, "2024-07-01")
	id := newScenario(t, s, "a", buy(0, "2024-01-10", 10, 100))
	delete(market.instruments, 1)
	_, err := s.CopyScenario(t.Context(), id, CopyRequest{Name: "b", Replace: map[uint]uint{1: 3}})
	assertValidation(t, "the currency of a deleted instrument is unknown", err)
}

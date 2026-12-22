package papertrading

import (
	"errors"
	"math"
	"testing"
	"time"
)

func TestCreateTrade_Validation(t *testing.T) {
	s := newTestStore(t, newMarket(), "2024-07-01")
	id := newScenario(t, s, "a")
	good := buy(0, "2024-01-10", 1, 100)
	for name, change := range map[string]func(*Trade){
		"quantity 0":         func(tr *Trade) { tr.Quantity = 0 },
		"quantity negative":  func(tr *Trade) { tr.Quantity = -1 },
		"quantity NaN":       func(tr *Trade) { tr.Quantity = math.NaN() },
		"quantity too large": func(tr *Trade) { tr.Quantity = 1e13 },
		"price 0":            func(tr *Trade) { tr.Price = 0 },
		"price too large":    func(tr *Trade) { tr.Price = 1e13 },
		"unknown type":       func(tr *Trade) { tr.Type = "gift" },
		"future date":        func(tr *Trade) { tr.Date = day("2024-07-03") },
		"date too old":       func(tr *Trade) { tr.Date = day("1899-12-31") },
		"no date":            func(tr *Trade) { tr.Date = time.Time{} },
		"unknown instrument": func(tr *Trade) { tr.InstrumentID = 99 },
	} {
		tr := good
		change(&tr)
		_, err := s.CreateTrade(t.Context(), id, tr)
		assertValidation(t, name, err)
	}
	if got := listTrades(t, s, id); len(got) != 0 {
		t.Errorf("got trades %+v, want none", got)
	}
}

func TestCreateTrade_LocalToday(t *testing.T) {
	zone := time.FixedZone("CEST", 2*60*60)
	s := newTestStoreAt(t, newMarket(), time.Date(2024, 7, 2, 0, 30, 0, 0, zone)) // still July 1 in UTC
	id := newScenario(t, s, "a")
	if _, err := s.CreateTrade(t.Context(), id, buy(0, "2024-07-02", 1, 100)); err != nil {
		t.Errorf("trade of the local today: %v", err)
	}
	_, err := s.CreateTrade(t.Context(), id, buy(0, "2024-07-03", 1, 100))
	assertValidation(t, "tomorrow", err)
}

// The server can run in UTC while the user is some hours ahead: the today of the user is then tomorrow for the server.
func TestTradeOfTheUsersToday_ServerInUTC(t *testing.T) {
	market := newMarket()
	market.closes["VWRL"] = quotes(map[string]float64{"2024-01-10": 100, "2024-07-01": 110})
	s := newTestStoreAt(t, market, time.Date(2024, 7, 1, 22, 30, 0, 0, time.UTC))
	id := newScenario(t, s, "a", buy(0, "2024-01-10", 10, 100))
	if _, err := s.CreateTrade(t.Context(), id, buy(0, "2024-07-02", 10, 110)); err != nil {
		t.Fatalf("trade of the user's today: %v", err)
	}
	_, err := s.CreateTrade(t.Context(), id, sell(0, "2024-07-02", 21, 110))
	assertOversold(t, err)
	_, err = s.CreateTrade(t.Context(), id, buy(0, "2024-07-03", 1, 100))
	assertValidation(t, "a day later", err)

	r, err := s.Report(t.Context(), id)
	if err != nil {
		t.Fatal(err)
	}
	if got := r.Instruments[0]; got.Invested != 2100 || got.Value != 2200 || r.Totals == nil || r.Totals.Invested != 2100 || r.Totals.Return != 100 {
		t.Errorf("got the instrument %+v and the totals %+v, want both trades in both", got, r.Totals)
	}
	lines, err := s.Chart(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if last := lines[0].Points[len(lines[0].Points)-1]; !last.Date.Equal(day("2024-07-02")) {
		t.Errorf("the chart ends on %v, want the day of the last trade", last.Date)
	}
}

func assertOversold(t *testing.T, err error) {
	t.Helper()
	var oversold *OversoldError
	if !errors.As(err, &oversold) {
		t.Errorf("got error %v, want an OversoldError", err)
	}
}

func TestCreateTrade_KeepsValues(t *testing.T) {
	s := newTestStore(t, newMarket(), "2024-07-01") // no stored price at all
	id := newScenario(t, s, "a", buy(0, "2024-01-10", 1.23456789, 108.2))
	got := listTrades(t, s, id)
	if len(got) != 1 || got[0].Quantity != 1.23456789 || got[0].Price != 108.2 || !got[0].Date.Equal(day("2024-01-10")) ||
		got[0].Type != Buy || got[0].InstrumentID != 1 || got[0].ScenarioID != id {
		t.Errorf("got %+v", got)
	}
}

func TestTradeChangesKeepSellsCovered(t *testing.T) {
	ctx := t.Context()
	s := newTestStore(t, newMarket(), "2024-07-01")
	id := newScenario(t, s, "a", buy(0, "2024-01-10", 10, 100), sell(0, "2024-02-10", 10, 120))
	before := listTrades(t, s, id)
	buyID := before[0].ID
	nine, late, other := 9.0, day("2024-03-01"), uint(3)

	_, errQuantity := s.UpdateTrade(ctx, id, buyID, TradeUpdate{Quantity: &nine})
	_, errDate := s.UpdateTrade(ctx, id, buyID, TradeUpdate{Date: &late})
	_, errInstrument := s.UpdateTrade(ctx, id, buyID, TradeUpdate{InstrumentID: &other})
	_, errSell := s.CreateTrade(ctx, id, sell(0, "2024-03-01", 1, 100))
	for what, err := range map[string]error{
		"delete the buy": s.DeleteTrade(ctx, id, buyID), "lower the quantity": errQuantity, "move after the sell": errDate,
		"move to another instrument": errInstrument, "sell more": errSell,
	} {
		var oversold *OversoldError
		if !errors.As(err, &oversold) {
			t.Errorf("%s: got error %v, want an OversoldError", what, err)
			continue
		}
		if oversold.Symbol != "VWRL" {
			t.Errorf("%s: got symbol %q", what, oversold.Symbol)
		}
	}
	after := listTrades(t, s, id)
	if len(after) != 2 || after[0] != before[0] || after[1] != before[1] {
		t.Errorf("the trades changed: got %+v, want %+v", after, before)
	}
}

func TestUpdateTrade_ChangesOnlySentFields(t *testing.T) {
	s := newTestStore(t, newMarket(), "2024-07-01")
	id := newScenario(t, s, "a", buy(0, "2024-01-10", 10, 100))
	want := listTrades(t, s, id)[0]
	want.Price = 90
	got, err := s.UpdateTrade(t.Context(), id, want.ID, TradeUpdate{Price: &want.Price})
	if err != nil {
		t.Fatal(err)
	}
	if got != want || listTrades(t, s, id)[0] != want {
		t.Errorf("got %+v, want %+v", got, want)
	}
	zero := 0.0
	_, err = s.UpdateTrade(t.Context(), id, want.ID, TradeUpdate{Quantity: &zero})
	assertValidation(t, "quantity 0", err)
}

func TestRepairOversoldScenario(t *testing.T) {
	ctx := t.Context()
	market := newMarket()
	s := newTestStore(t, market, "2024-07-01")
	id := newScenario(t, s, "a", buy(0, "2024-01-10", 10, 100), sell(0, "2024-02-10", 10, 120))
	market.splits[1] = splitOn("2024-02-01", 0.1) // the buy is now one share
	sellID := listTrades(t, s, id)[1].ID

	five := 5.0
	if _, err := s.UpdateTrade(ctx, id, sellID, TradeUpdate{Quantity: &five}); err != nil {
		t.Errorf("a step of the repair: %v", err)
	}
	if err := s.DeleteTrade(ctx, id, sellID); err != nil {
		t.Errorf("delete the sell: %v", err)
	}
}

func TestTradesOfDeletedInstrument(t *testing.T) {
	ctx := t.Context()
	market := newMarket()
	s := newTestStore(t, market, "2024-07-01")
	id := newScenario(t, s, "a", buy(0, "2024-01-10", 10, 100))
	delete(market.instruments, 1)
	tradeID := listTrades(t, s, id)[0].ID
	price := 5.0
	_, err := s.UpdateTrade(ctx, id, tradeID, TradeUpdate{Price: &price})
	assertValidation(t, "update", err)
	if err := s.DeleteTrade(ctx, id, tradeID); err != nil {
		t.Errorf("delete: %v", err)
	}
}

func TestTradeOfOtherScenario(t *testing.T) {
	s := newTestStore(t, newMarket(), "2024-07-01")
	a := newScenario(t, s, "a", buy(0, "2024-01-10", 10, 100))
	b := newScenario(t, s, "b")
	tradeID := listTrades(t, s, a)[0].ID
	price := 5.0
	if _, err := s.UpdateTrade(t.Context(), b, tradeID, TradeUpdate{Price: &price}); !errors.Is(err, ErrTradeNotFound) {
		t.Errorf("update: got error %v", err)
	}
	if err := s.DeleteTrade(t.Context(), b, tradeID); !errors.Is(err, ErrTradeNotFound) {
		t.Errorf("delete: got error %v", err)
	}
}

func TestSuggestPrice(t *testing.T) {
	market := newMarket()
	market.closes["VWRL"] = quotes(map[string]float64{"2024-06-05": 400, "2024-06-28": 100})
	market.splits[1] = splitOn("2024-06-06", 4)
	s := newTestStore(t, market, "2024-07-01")

	for _, tc := range []struct {
		date, wantDate string
		want           float64
	}{
		{"2024-06-30", "2024-06-28", 100},
		{"2024-06-07", "2024-06-05", 100}, // in the shares after the split
		{"2024-06-05", "2024-06-05", 400},
		{"2024-06-12", "2024-06-05", 100}, // 7 days old
		{"2024-06-13", "", 0},             // 8 days old
		{"2024-06-01", "", 0},
	} {
		q, found, err := s.SuggestPrice(t.Context(), 1, day(tc.date))
		if err != nil {
			t.Fatal(err)
		}
		if found != (tc.wantDate != "") {
			t.Errorf("%s: got found %v", tc.date, found)
			continue
		}
		if found && (q.Value != tc.want || !q.Date.Equal(day(tc.wantDate))) {
			t.Errorf("%s: got %+v, want %v of %s", tc.date, q, tc.want, tc.wantDate)
		}
	}
	_, _, err := s.SuggestPrice(t.Context(), 99, day("2024-06-05"))
	assertValidation(t, "unknown instrument", err)
}

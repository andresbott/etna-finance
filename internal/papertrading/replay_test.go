package papertrading

import (
	"errors"
	"math"
	"testing"
	"time"
)

func day(s string) time.Time {
	d, err := time.Parse(time.DateOnly, s)
	if err != nil {
		panic(err)
	}
	return d
}

func noSplit(_, _ time.Time) float64 { return 1 }

// splitOn returns the factor of one split: ratio when from < date <= to.
func splitOn(date string, ratio float64) SplitFactor {
	d := day(date)
	return func(from, to time.Time) float64 {
		switch {
		case from.Before(d) && !to.Before(d):
			return ratio
		case to.Before(d) && !from.Before(d):
			return 1 / ratio
		default:
			return 1
		}
	}
}

func both(a, b SplitFactor) SplitFactor {
	return func(from, to time.Time) float64 { return a(from, to) * b(from, to) }
}

func buy(id uint, date string, qty, price float64) Trade {
	return Trade{ID: id, InstrumentID: 1, Type: Buy, Date: day(date), Quantity: qty, Price: price}
}

func sell(id uint, date string, qty, price float64) Trade {
	return Trade{ID: id, InstrumentID: 1, Type: Sell, Date: day(date), Quantity: qty, Price: price}
}

func near(a, b float64) bool { return math.Abs(a-b) < 1e-6 }

func assertNear(t *testing.T, what string, got, want float64) {
	t.Helper()
	if !near(got, want) {
		t.Errorf("%s: got %v, want %v", what, got, want)
	}
}

func mustReplay(t *testing.T, trades []Trade, factor SplitFactor, asOf string) holding {
	t.Helper()
	h, err := replay(trades, factor, day(asOf))
	if err != nil {
		t.Fatal(err)
	}
	return h
}

func TestReplay_OlderBuyChangesSell(t *testing.T) {
	trades := []Trade{buy(1, "2024-02-01", 10, 100), sell(2, "2024-03-01", 5, 150)}
	h := mustReplay(t, trades, noSplit, "2024-07-01")
	assertNear(t, "realized", h.Realized, 250)
	assertNear(t, "proceeds", h.Proceeds, 750)

	trades = append(trades, buy(3, "2024-01-01", 10, 80))
	h = mustReplay(t, trades, noSplit, "2024-07-01")
	assertNear(t, "realized", h.Realized, 350)
	assertNear(t, "cost", h.CostBasis, 1400)
	assertNear(t, "invested", h.Invested, 1800)
	if len(h.Lots) != 2 {
		t.Fatalf("got %d lots, want 2", len(h.Lots))
	}
	assertNear(t, "lot 0 quantity", h.Lots[0].Quantity, 5)
	assertNear(t, "lot 0 original quantity", h.Lots[0].OriginalQty, 10)
	assertNear(t, "lot 0 cost per share", h.Lots[0].CostPerShare, 80)
	assertNear(t, "lot 1 quantity", h.Lots[1].Quantity, 10)
	if !h.First.Equal(day("2024-01-01")) || !h.Last.Equal(day("2024-03-01")) {
		t.Errorf("got dates %v to %v", h.First, h.Last)
	}
}

func TestReplay_Split(t *testing.T) {
	trades := []Trade{buy(1, "2024-01-10", 10, 400), sell(2, "2024-03-01", 20, 110)}
	h := mustReplay(t, trades, splitOn("2024-02-01", 4), "2024-07-01")
	assertNear(t, "realized", h.Realized, 200)
	assertNear(t, "quantity", h.Quantity, 20)
	assertNear(t, "cost per share", h.Lots[0].CostPerShare, 100)
	assertNear(t, "original quantity", h.Lots[0].OriginalQty, 40)
	assertNear(t, "cost", h.CostBasis, 2000)
}

func TestReplay_TwoSplits(t *testing.T) {
	factor := both(splitOn("2024-02-01", 2), splitOn("2024-03-01", 3))
	h := mustReplay(t, []Trade{buy(1, "2024-01-10", 1, 600)}, factor, "2024-07-01")
	assertNear(t, "quantity", h.Quantity, 6)
	assertNear(t, "cost per share", h.Lots[0].CostPerShare, 100)
	assertNear(t, "cost", h.CostBasis, 600)
}

func TestReplay_TradeOnSplitDate(t *testing.T) {
	h := mustReplay(t, []Trade{buy(1, "2024-02-01", 4, 100)}, splitOn("2024-02-01", 4), "2024-07-01")
	assertNear(t, "quantity", h.Quantity, 4)
}

func TestReplay_SameDay(t *testing.T) {
	trades := []Trade{sell(1, "2024-02-01", 5, 100), buy(2, "2024-02-01", 5, 100)}
	h := mustReplay(t, trades, noSplit, "2024-07-01")
	if h.Quantity != 0 || len(h.Lots) != 0 {
		t.Errorf("got %v shares in %d lots, want none", h.Quantity, len(h.Lots))
	}
}

func TestReplay_Oversold(t *testing.T) {
	_, err := replay([]Trade{buy(1, "2024-02-01", 5, 100), sell(2, "2024-03-01", 6, 100)}, noSplit, day("2024-07-01"))
	var oversold *OversoldError
	if !errors.As(err, &oversold) {
		t.Fatalf("got error %v, want an OversoldError", err)
	}
	if oversold.TradeID != 2 || oversold.InstrumentID != 1 || !oversold.Date.Equal(day("2024-03-01")) {
		t.Errorf("got %+v", oversold)
	}
}

func TestReplay_FractionDust(t *testing.T) {
	trades := []Trade{
		buy(1, "2024-01-01", 0.1, 100), buy(2, "2024-01-02", 0.1, 100), buy(3, "2024-01-03", 0.1, 100),
		sell(4, "2024-02-01", 0.3, 100),
	}
	h := mustReplay(t, trades, noSplit, "2024-07-01")
	if h.Quantity != 0 || h.CostBasis != 0 || len(h.Lots) != 0 {
		t.Errorf("got %v shares, cost %v, %d lots, want none", h.Quantity, h.CostBasis, len(h.Lots))
	}
}

func TestReplay_AsOfIgnoresLaterTrades(t *testing.T) {
	trades := []Trade{buy(1, "2024-01-10", 10, 100), sell(2, "2024-03-01", 10, 120)}
	h := mustReplay(t, trades, noSplit, "2024-02-01")
	assertNear(t, "quantity", h.Quantity, 10)
	assertNear(t, "proceeds", h.Proceeds, 0)
}

func TestSellFractions(t *testing.T) {
	trades := []Trade{buy(1, "2024-01-10", 10, 100), sell(2, "2024-02-01", 5, 100), sell(3, "2024-03-01", 5, 100)}
	got, err := sellFractions(trades, noSplit)
	if err != nil {
		t.Fatal(err)
	}
	assertNear(t, "first sell", got[2], 0.5)
	assertNear(t, "second sell", got[3], 1)
}

func TestTradeAmount(t *testing.T) {
	if got := buy(1, "2024-01-10", 500/108.2, 108.2).Amount(); got != 500 {
		t.Errorf("got %v, want 500", got)
	}
}

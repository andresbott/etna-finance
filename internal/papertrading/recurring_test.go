package papertrading

import (
	"errors"
	"slices"
	"testing"
	"time"
)

func TestOccurrences(t *testing.T) {
	for _, tc := range []struct {
		start, end string
		interval   Interval
		want       []string
	}{
		{"2024-01-31", "2024-04-30", Monthly, []string{"2024-01-31", "2024-02-29", "2024-03-31", "2024-04-30"}},
		{"2024-02-29", "2026-03-01", Yearly, []string{"2024-02-29", "2025-02-28", "2026-02-28"}},
		{"2024-06-03", "2024-06-17", Weekly, []string{"2024-06-03", "2024-06-10", "2024-06-17"}},
		{"2023-11-30", "2024-06-01", Quarterly, []string{"2023-11-30", "2024-02-29", "2024-05-30"}},
		{"2024-06-03", "2024-06-03", Monthly, []string{"2024-06-03"}},
	} {
		var got []string
		for _, d := range occurrences(day(tc.start), day(tc.end), tc.interval) {
			got = append(got, d.Format(time.DateOnly))
		}
		if !slices.Equal(got, tc.want) {
			t.Errorf("%s from %s to %s: got %v, want %v", tc.interval, tc.start, tc.end, got, tc.want)
		}
	}
	if got := len(occurrences(day("1900-01-01"), day("2024-01-01"), Weekly)); got != maxRecurringBuys+1 {
		t.Errorf("got %d dates, want the limit plus one", got)
	}
}

func TestRecurring_Weekend(t *testing.T) {
	market := newMarket()
	market.closes["VWRL"] = quotes(map[string]float64{"2024-05-31": 120, "2024-06-03": 125})
	s := newTestStore(t, market, "2024-07-01")
	id := newScenario(t, s, "a")

	created, err := s.CreateRecurringBuys(t.Context(), id, RecurringBuy{
		InstrumentID: 1, Amount: 500, Start: day("2024-06-01"), End: day("2024-06-20"), Interval: Monthly,
	})
	if err != nil {
		t.Fatal(err)
	}
	got := listTrades(t, s, id)
	if len(created) != 1 || len(got) != 1 {
		t.Fatalf("got %d created and %d stored trades, want 1", len(created), len(got))
	}
	if got[0] != created[0] || !got[0].Date.Equal(day("2024-06-03")) || got[0].Quantity != 4 || got[0].Price != 125 || got[0].Type != Buy {
		t.Errorf("got %+v", got[0])
	}
}

func TestRecurring_MissingHistory(t *testing.T) {
	market := newMarket()
	market.closes["VWRL"] = quotes(map[string]float64{"2024-05-02": 100, "2024-05-15": 100, "2024-06-14": 100})
	s := newTestStore(t, market, "2024-07-01")
	id := newScenario(t, s, "a")

	_, err := s.CreateRecurringBuys(t.Context(), id, RecurringBuy{
		InstrumentID: 1, Amount: 500, Start: day("2024-01-15"), End: day("2024-06-20"), Interval: Monthly,
	})
	var missing *MissingPriceError
	if !errors.As(err, &missing) {
		t.Fatalf("got error %v, want a MissingPriceError", err)
	}
	want := "no price for VWRL on 2024-01-15 or in the 7 days after it; the first stored price is of 2024-05-02"
	if missing.Error() != want {
		t.Errorf("got %q, want %q", missing.Error(), want)
	}
	if got := listTrades(t, s, id); len(got) != 0 {
		t.Errorf("got trades %+v, want none", got)
	}
}

// Prices that stop some months ago must not look like a history that starts too late.
func TestRecurring_PricesEndTooEarly(t *testing.T) {
	market := newMarket()
	market.closes["VWRL"] = quotes(map[string]float64{"2024-01-15": 100, "2024-02-15": 100})
	s := newTestStore(t, market, "2024-07-01")
	_, err := s.CreateRecurringBuys(t.Context(), newScenario(t, s, "a"), RecurringBuy{
		InstrumentID: 1, Amount: 500, Start: day("2024-01-15"), End: day("2024-07-01"), Interval: Monthly,
	})
	want := "no price for VWRL on 2024-03-15 or in the 7 days after it; the last stored price is of 2024-02-15"
	if err == nil || err.Error() != want {
		t.Errorf("got error %v, want %q", err, want)
	}
}

func TestRecurring_LastBuyNotYet(t *testing.T) {
	market := newMarket()
	market.closes["VWRL"] = quotes(map[string]float64{"2024-05-30": 100, "2024-06-28": 100})
	s := newTestStore(t, market, "2024-06-30") // a Sunday
	id := newScenario(t, s, "a")

	buyFrom := func(start string) ([]Trade, error) {
		return s.CreateRecurringBuys(t.Context(), id, RecurringBuy{
			InstrumentID: 1, Amount: 500, Start: day(start), End: day("2024-06-30"), Interval: Monthly,
		})
	}
	created, err := buyFrom("2024-05-30")
	if err != nil {
		t.Fatal(err)
	}
	if len(created) != 1 || !created[0].Date.Equal(day("2024-05-30")) {
		t.Errorf("got %+v, want only the buy of May", created)
	}
	// with nothing left to buy, the user must hear about it
	_, err = buyFrom("2024-06-30")
	var missing *MissingPriceError
	if !errors.As(err, &missing) {
		t.Errorf("only a buy of today: got error %v, want a MissingPriceError", err)
	}
}

func TestRecurring_Validation(t *testing.T) {
	market := newMarket()
	market.closes["VWRL"] = quotes(map[string]float64{"2024-06-03": 100})
	s := newTestStore(t, market, "2024-07-01")
	id := newScenario(t, s, "a")
	good := RecurringBuy{InstrumentID: 1, Amount: 500, Start: day("2024-06-03"), End: day("2024-06-20"), Interval: Monthly}
	for name, change := range map[string]func(*RecurringBuy){
		"end before start":   func(b *RecurringBuy) { b.End = day("2024-06-02") },
		"end in the future":  func(b *RecurringBuy) { b.End = day("2024-07-03") },
		"unknown interval":   func(b *RecurringBuy) { b.Interval = "daily" },
		"amount 0":           func(b *RecurringBuy) { b.Amount = 0 },
		"too many buys":      func(b *RecurringBuy) { b.Start, b.Interval = day("1980-01-01"), Weekly },
		"unknown instrument": func(b *RecurringBuy) { b.InstrumentID = 99 },
	} {
		b := good
		change(&b)
		_, err := s.CreateRecurringBuys(t.Context(), id, b)
		assertValidation(t, name, err)
	}
	if _, err := s.CreateRecurringBuys(t.Context(), 99, good); !errors.Is(err, ErrScenarioNotFound) {
		t.Errorf("unknown scenario: got error %v", err)
	}
}

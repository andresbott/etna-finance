package papertrading

import (
	"context"
	"slices"
	"time"
)

// ChartPoint is the return so far, in percent of the money invested so far. ReturnPct is nil for a gap.
type ChartPoint struct {
	Date      time.Time
	ReturnPct *float64
}

type ChartLine struct {
	ScenarioID uint
	Name       string
	Points     []ChartPoint
}

// Chart returns one line for each scenario with trades and without problems. All lines have the same dates: each month
// end from the first trade of any of them, and today.
func (s *Store) Chart(ctx context.Context) ([]ChartLine, error) {
	l := s.newLoader()
	reports, err := s.listReports(ctx, l)
	if err != nil {
		return nil, err
	}
	var shown []Report
	var first time.Time
	today := s.today()
	for _, r := range reports {
		if r.Totals == nil || r.Totals.Invested <= 0 {
			continue
		}
		shown = append(shown, r)
		if start := r.Trades[len(r.Trades)-1].Date; first.IsZero() || start.Before(first) {
			first = start
		}
		if end := s.valueDay(r.Trades); end.After(today) {
			today = end
		}
	}
	if len(shown) == 0 {
		return nil, nil
	}
	dates := monthEnds(first, today)
	lines := make([]ChartLine, len(shown))
	for i, r := range shown {
		lines[i] = ChartLine{ScenarioID: r.Scenario.ID, Name: r.Scenario.Name}
		for _, date := range dates {
			pct, found, err := returnAt(ctx, l, r.Trades, date)
			if err != nil {
				return nil, err
			}
			point := ChartPoint{Date: date}
			if found {
				point.ReturnPct = &pct
			}
			lines[i].Points = append(lines[i].Points, point)
		}
		total := r.Totals.Return / r.Totals.Invested * 100
		lines[i].Points = append(lines[i].Points, ChartPoint{Date: today, ReturnPct: &total})
	}
	return lines, nil
}

// monthEnds returns the last day of each month from the month of first, before today.
func monthEnds(first, today time.Time) []time.Time {
	var out []time.Time
	for next := first.Month() + 1; ; next++ {
		end := time.Date(first.Year(), next, 0, 0, 0, 0, 0, time.UTC) // day 0 is the last one of the month before
		if !end.Before(today) {
			return out
		}
		out = append(out, end)
	}
}

// returnAt returns the return of the trades up to date in percent. The bool is false before the first trade, and when a
// price or a rate of the date is missing or too old.
func returnAt(ctx context.Context, l *loader, trades []Trade, date time.Time) (float64, bool, error) {
	var invested, back float64
	for _, id := range instrumentIDs(trades) {
		m, err := l.get(ctx, id)
		if err != nil {
			return 0, false, err
		}
		own := tradesUntil(tradesOf(trades, id), date)
		h, err := replay(own, m.factor, date)
		if err != nil {
			return 0, false, err
		}
		bought, sold, found := m.inMainCurrency(own)
		if !found {
			return 0, false, nil
		}
		invested += bought
		back += sold
		if len(h.Lots) == 0 {
			continue
		}
		price, rate, found := m.quotesOf(date)
		if !found {
			return 0, false, nil
		}
		back += h.Quantity * price / rate
	}
	if invested <= 0 {
		return 0, false, nil
	}
	return (back - invested) / invested * 100, true, nil
}

func tradesUntil(trades []Trade, date time.Time) []Trade {
	return slices.DeleteFunc(slices.Clone(trades), func(t Trade) bool { return t.Date.After(date) })
}

// inMainCurrency sums the buys and the sells with the rates of their dates. The bool is false when a rate is missing.
func (m *marketSeries) inMainCurrency(trades []Trade) (bought, sold float64, found bool) {
	for _, t := range trades {
		q, found := m.rate(t.Date)
		if !found {
			return 0, 0, false
		}
		if t.Type == Buy {
			bought += t.Amount() / q.Value
		} else {
			sold += t.Amount() / q.Value
		}
	}
	return bought, sold, true
}

// quotesOf returns the price, in the shares of the date, and the rate of a date. The bool is false when one is missing or
// too old.
func (m *marketSeries) quotesOf(date time.Time) (price, rate float64, found bool) {
	q, found := m.closes.within(date, maxQuoteAge)
	if !found {
		return 0, 0, false
	}
	r, found := m.rate(date)
	if !found || daysBetween(r.Date, date) > maxQuoteAge {
		return 0, 0, false
	}
	return q.Value / m.factor(q.Date, date), r.Value, true
}

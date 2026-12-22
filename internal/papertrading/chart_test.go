package papertrading

import (
	"math"
	"slices"
	"testing"
	"time"
)

func getChart(t *testing.T, s *Store) []ChartLine {
	t.Helper()
	lines, err := s.Chart(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	return lines
}

type point struct {
	date string
	want any // a float64, or nil for a gap
}

// at pairs the values with the dates.
func at(dates []string, values ...any) []point {
	out := make([]point, 0, len(dates))
	for i, value := range values {
		out = append(out, point{dates[i], value})
	}
	return out
}

func assertLine(t *testing.T, line ChartLine, want []point) {
	t.Helper()
	got := make([]point, 0, len(line.Points))
	for _, p := range line.Points {
		var value any
		if p.ReturnPct != nil {
			value = math.Round(*p.ReturnPct*1e6) / 1e6
		}
		got = append(got, point{p.Date.Format(time.DateOnly), value})
	}
	if !slices.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

var chartDates = []string{"2024-01-31", "2024-02-29", "2024-03-31", "2024-04-15"}

func chartMarket() *fakeMarket {
	market := newMarket()
	market.closes["VWRL"] = quotes(map[string]float64{
		"2024-01-31": 110, "2024-02-29": 120, "2024-03-28": 90, "2024-04-15": 105,
	})
	return market
}

func TestChart_Points(t *testing.T) {
	s := newTestStore(t, chartMarket(), "2024-04-15")
	id := newScenario(t, s, "a", buy(0, "2024-01-10", 10, 100))
	lines := getChart(t, s)
	if len(lines) != 1 || lines[0].ScenarioID != id || lines[0].Name != "a" {
		t.Fatalf("got %+v", lines)
	}
	assertLine(t, lines[0], at(chartDates, 10.0, 20.0, -10.0, 5.0))
}

func TestChart_MonthEndIsToday(t *testing.T) {
	s := newTestStore(t, chartMarket(), "2024-01-31")
	newScenario(t, s, "a", buy(0, "2024-01-10", 10, 100))
	assertLine(t, getChart(t, s)[0], at([]string{"2024-01-31"}, 10.0))
}

func TestChart_LaterScenario(t *testing.T) {
	s := newTestStore(t, chartMarket(), "2024-04-15")
	newScenario(t, s, "a", buy(0, "2024-01-10", 10, 100))
	newScenario(t, s, "b", buy(0, "2024-03-05", 10, 100))
	assertLine(t, getChart(t, s)[1], at(chartDates, nil, nil, -10.0, 5.0))
}

func TestChart_Gap(t *testing.T) {
	market := chartMarket()
	market.closes["VWRL"] = quotes(map[string]float64{"2024-01-31": 110, "2024-02-21": 120, "2024-03-24": 90, "2024-04-15": 105})
	s := newTestStore(t, market, "2024-04-15")
	newScenario(t, s, "a", buy(0, "2024-01-10", 10, 100))
	assertLine(t, getChart(t, s)[0], at(chartDates, 10.0, nil, -10.0, 5.0))
}

func TestChart_RateGap(t *testing.T) {
	market := chartMarket()
	market.closes["VOO"] = market.closes["VWRL"]
	market.rates["USD"] = quotes(map[string]float64{"2024-01-10": 1, "2024-01-31": 2, "2024-03-31": 1, "2024-04-15": 1})
	s := newTestStore(t, market, "2024-04-15")
	newScenario(t, s, "a", usd(buy(0, "2024-01-10", 10, 100)))
	assertLine(t, getChart(t, s)[0], at(chartDates, -45.0, nil, -10.0, 5.0))
}

func TestChart_Split(t *testing.T) {
	market := chartMarket()
	market.closes["VWRL"] = quotes(map[string]float64{"2024-01-31": 110, "2024-02-29": 30, "2024-03-28": 30, "2024-04-15": 30})
	market.splits[1] = splitOn("2024-02-15", 4)
	s := newTestStore(t, market, "2024-04-15")
	newScenario(t, s, "a", buy(0, "2024-01-10", 10, 100))
	assertLine(t, getChart(t, s)[0], at(chartDates, 10.0, 20.0, 20.0, 20.0))
}

func TestChart_SoldOut(t *testing.T) {
	market := chartMarket()
	market.closes["VWRL"] = quotes(map[string]float64{"2024-01-31": 110})
	s := newTestStore(t, market, "2024-04-15")
	newScenario(t, s, "a", buy(0, "2024-01-10", 10, 100), sell(0, "2024-02-10", 10, 120))
	assertLine(t, getChart(t, s)[0], at(chartDates, 10.0, 20.0, 20.0, 20.0))
}

func TestChart_TodayMatchesTotals(t *testing.T) {
	market := chartMarket()
	market.closes["VWRL"] = quotes(map[string]float64{"2024-03-01": 130}) // stale, but the totals count it
	s := newTestStore(t, market, "2024-04-15")
	id := newScenario(t, s, "a", buy(0, "2024-01-10", 10, 100))
	totals := getReport(t, s, id).Totals
	assertLine(t, getChart(t, s)[0], at(chartDates, nil, nil, nil, math.Round(totals.Return/totals.Invested*1e8)/1e6))
}

func TestChart_NoLine(t *testing.T) {
	market := chartMarket()
	s := newTestStore(t, market, "2024-04-15")
	newScenario(t, s, "empty")
	other := buy(0, "2024-01-10", 10, 100)
	other.InstrumentID = 3 // no prices
	newScenario(t, s, "broken", other)
	if lines := getChart(t, s); len(lines) != 0 {
		t.Errorf("got %+v, want no lines", lines)
	}
}

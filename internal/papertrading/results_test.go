package papertrading

import (
	"errors"
	"math"
	"testing"
)

func getReport(t *testing.T, s *Store, id uint) Report {
	t.Helper()
	r, err := s.Report(t.Context(), id)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// onlyRow returns the one instrument of a report without problems.
func onlyRow(t *testing.T, r Report) InstrumentResult {
	t.Helper()
	if len(r.Instruments) != 1 || len(r.Problems) != 0 || r.Totals == nil {
		t.Fatalf("got %+v, want one instrument with totals and no problems", r)
	}
	return r.Instruments[0]
}

func assertPct(t *testing.T, what string, got *float64, want float64) {
	t.Helper()
	if got == nil || math.Abs(*got-want) > 1e-6 {
		t.Errorf("%s: got %v, want %v", what, deref(got), want)
	}
}

func deref(v *float64) any {
	if v == nil {
		return nil
	}
	return *v
}

func assertProblem(t *testing.T, got []Problem, code ProblemCode, symbol, currency, date string) {
	t.Helper()
	if len(got) != 1 {
		t.Fatalf("got %+v, want one %s", got, code)
	}
	p := got[0]
	gotDate := ""
	if !p.Date.IsZero() {
		gotDate = p.Date.Format("2006-01-02")
	}
	if p.Code != code || p.Symbol != symbol || p.Currency != currency || gotDate != date {
		t.Errorf("got %+v, want %s of %q %q on %q", p, code, symbol, currency, date)
	}
}

// today of most tests: 730 days after 2023-01-01 and 365 days after 2024-01-01.
const reportDay = "2024-12-31"

func TestReport_OneBuy(t *testing.T) {
	market := newMarket()
	market.closes["VWRL"] = quotes(map[string]float64{"2023-01-02": 100, "2024-12-30": 121})
	s := newTestStore(t, market, reportDay)
	r := getReport(t, s, newScenario(t, s, "a", buy(0, "2023-01-01", 10, 100)))
	row := onlyRow(t, r)
	assertNear(t, "invested", row.Invested, 1000)
	assertNear(t, "value", row.Value, 1210)
	assertNear(t, "unrealized", row.Unrealized, 210)
	assertNear(t, "return", row.TotalReturn, 210)
	assertNear(t, "last price", row.LastPrice, 121)
	assertPct(t, "roi", row.ROI, 21)
	assertPct(t, "annualized", row.Annualized, 10)
	assertPct(t, "annualized main", row.AnnualizedMain, 10)
	assertPct(t, "open annualized", row.OpenAnnualized, 10)
	assertPct(t, "lot annualized", row.Lots[0].Annualized, 10)
	assertNear(t, "lot value", row.Lots[0].Value, 1210)
	assertNear(t, "lot gain", row.Lots[0].Gain, 210)
	assertNear(t, "total invested", r.Totals.Invested, 1000)
	assertNear(t, "total value", r.Totals.Value, 1210)
	assertNear(t, "total return", r.Totals.Return, 210)
	assertPct(t, "total annualized", r.Totals.Annualized, 10)
}

func TestReport_TwoBuys(t *testing.T) {
	market := newMarket()
	market.closes["VWRL"] = quotes(map[string]float64{"2024-12-31": 115.5})
	s := newTestStore(t, market, reportDay)
	row := onlyRow(t, getReport(t, s, newScenario(t, s, "a", buy(0, "2023-01-01", 10, 100), buy(0, "2024-01-01", 10, 100))))
	assertNear(t, "value", row.Value, 2310)
	assertPct(t, "annualized", row.Annualized, 10)
}

func TestReport_PartlySold(t *testing.T) {
	market := newMarket()
	market.closes["VWRL"] = quotes(map[string]float64{"2024-12-31": 121})
	s := newTestStore(t, market, reportDay)
	r := getReport(t, s, newScenario(t, s, "a", buy(0, "2023-01-01", 10, 100), sell(0, "2024-01-01", 5, 110)))
	row := onlyRow(t, r)
	assertNear(t, "realized", row.Realized, 50)
	assertNear(t, "unrealized", row.Unrealized, 105)
	assertNear(t, "return", row.TotalReturn, 155)
	assertPct(t, "annualized", row.Annualized, 10) // each half grew by 10% a year
	assertNear(t, "total return", r.Totals.Return, 155)
	assertNear(t, "total proceeds", r.Totals.Proceeds, 550)
	if len(r.Trades) != 2 || r.Trades[0].Type != Sell {
		t.Errorf("got trades %+v, want the newest first", r.Trades)
	}
}

func usd(tr Trade) Trade {
	tr.InstrumentID = 2
	return tr
}

func TestReport_Currency(t *testing.T) {
	market := newMarket()
	market.closes["VOO"] = quotes(map[string]float64{"2024-12-31": 100})
	market.rates["USD"] = quotes(map[string]float64{"2024-01-01": 1.25, "2024-12-31": 1})
	s := newTestStore(t, market, reportDay)
	r := getReport(t, s, newScenario(t, s, "a", usd(buy(0, "2024-01-01", 10, 100))))
	row := onlyRow(t, r)
	assertPct(t, "annualized", row.Annualized, 0)
	assertPct(t, "annualized main", row.AnnualizedMain, 25)
	assertNear(t, "invested", row.Invested, 1000)
	assertNear(t, "total invested", r.Totals.Invested, 800)
	assertNear(t, "total value", r.Totals.Value, 1000)
	assertPct(t, "total annualized", r.Totals.Annualized, 25)
}

func TestReport_TotalsOfTwoInstruments(t *testing.T) {
	market := newMarket()
	market.closes["VWRL"] = quotes(map[string]float64{"2024-12-31": 110})
	market.closes["VOO"] = quotes(map[string]float64{"2024-12-31": 110})
	market.rates["USD"] = quotes(map[string]float64{"2024-01-01": 2, "2024-12-31": 2})
	s := newTestStore(t, market, reportDay)
	r := getReport(t, s, newScenario(t, s, "a", buy(0, "2024-01-01", 10, 100), usd(buy(0, "2024-01-01", 10, 100))))
	if len(r.Instruments) != 2 || r.Instruments[0].Symbol != "VOO" || r.Instruments[1].Symbol != "VWRL" {
		t.Fatalf("got %+v, want VOO and VWRL", r.Instruments)
	}
	assertNear(t, "total invested", r.Totals.Invested, 1500)
	assertNear(t, "total value", r.Totals.Value, 1650)
	assertPct(t, "total annualized", r.Totals.Annualized, 10)
}

func TestReport_MissingRate(t *testing.T) {
	market := newMarket()
	market.closes["VOO"] = quotes(map[string]float64{"2024-12-31": 121})
	market.rates["USD"] = quotes(map[string]float64{"2024-01-01": 1, "2024-12-31": 1})
	s := newTestStore(t, market, reportDay)
	r := getReport(t, s, newScenario(t, s, "a", usd(buy(0, "2023-01-01", 10, 100)), usd(buy(0, "2023-06-01", 10, 100))))
	assertProblem(t, r.Problems, NoRate, "VOO", "USD", "2023-01-01")
	if r.Totals != nil {
		t.Errorf("got totals %+v, want none", r.Totals)
	}
	row := r.Instruments[0]
	if row.Problem != nil || row.Annualized == nil || row.AnnualizedMain != nil {
		t.Errorf("got %+v, want only its own numbers", row)
	}
}

func TestReport_NoPrice(t *testing.T) {
	s := newTestStore(t, newMarket(), reportDay)
	r := getReport(t, s, newScenario(t, s, "a", buy(0, "2023-01-01", 10, 100)))
	assertProblem(t, r.Problems, NoPrice, "VWRL", "CHF", "")
	if r.Totals != nil || r.Instruments[0].Problem == nil {
		t.Errorf("got %+v, want no totals and a problem on the row", r)
	}
}

func TestReport_SoldOutWithoutPrice(t *testing.T) {
	s := newTestStore(t, newMarket(), reportDay)
	r := getReport(t, s, newScenario(t, s, "a", buy(0, "2023-01-01", 10, 100), sell(0, "2024-01-01", 10, 120)))
	row := onlyRow(t, r)
	assertNear(t, "realized", row.Realized, 200)
	assertNear(t, "value", row.Value, 0)
	assertPct(t, "annualized", row.Annualized, 20)
	assertNear(t, "total return", r.Totals.Return, 200)
	if row.OpenAnnualized != nil || len(r.Warnings) != 0 {
		t.Errorf("got %+v and warnings %+v", row, r.Warnings)
	}
}

func TestReport_StalePrice(t *testing.T) {
	market := newMarket()
	s := newTestStore(t, market, reportDay)
	id := newScenario(t, s, "a", buy(0, "2023-01-01", 10, 100))
	market.closes["VWRL"] = quotes(map[string]float64{"2024-12-24": 121})
	if r := getReport(t, s, id); len(r.Warnings) != 0 {
		t.Errorf("7 days old: got %+v", r.Warnings)
	}
	market.closes["VWRL"] = quotes(map[string]float64{"2024-12-23": 121})
	r := getReport(t, s, id)
	assertProblem(t, r.Warnings, StalePrice, "VWRL", "CHF", "2024-12-23")
	onlyRow(t, r)
}

func TestReport_StaleRate(t *testing.T) {
	market := newMarket()
	market.closes["VOO"] = quotes(map[string]float64{"2024-12-31": 121})
	market.rates["USD"] = quotes(map[string]float64{"2022-12-01": 1, "2024-01-01": 1, "2024-12-31": 1})
	s := newTestStore(t, market, reportDay)
	r := getReport(t, s, newScenario(t, s, "a", usd(buy(0, "2023-01-01", 10, 100)), usd(buy(0, "2024-01-20", 10, 100))))
	assertProblem(t, r.Warnings, StaleRate, "VOO", "USD", "2022-12-01")
	onlyRow(t, r)
}

func TestReport_Oversold(t *testing.T) {
	market := newMarket()
	market.closes["VWRL"] = quotes(map[string]float64{"2024-12-31": 110})
	market.closes["SPICHA"] = quotes(map[string]float64{"2024-12-31": 110})
	s := newTestStore(t, market, reportDay)
	other := buy(0, "2024-01-01", 10, 100)
	other.InstrumentID = 3
	id := newScenario(t, s, "a", buy(0, "2024-01-01", 10, 100), sell(0, "2024-03-01", 10, 100), other)
	market.splits[1] = splitOn("2024-02-01", 0.1)
	r := getReport(t, s, id)
	assertProblem(t, r.Problems, Oversold, "VWRL", "CHF", "2024-03-01")
	if r.Totals != nil || r.Instruments[1].Problem == nil {
		t.Errorf("got %+v, want no totals and a problem for VWRL", r)
	}
	if row := r.Instruments[0]; row.Symbol != "SPICHA" || row.Problem != nil || !near(row.Value, 1100) {
		t.Errorf("got %+v, want the numbers of SPICHA", row)
	}
}

func TestReport_DeletedInstrument(t *testing.T) {
	market := newMarket()
	s := newTestStore(t, market, reportDay)
	id := newScenario(t, s, "a", buy(0, "2023-01-01", 10, 100))
	delete(market.instruments, 1)
	r := getReport(t, s, id)
	assertProblem(t, r.Problems, DeletedInstrument, "Deleted instrument", "", "")
	if r.Totals != nil || len(r.Trades) != 1 || len(r.Instruments) != 1 || r.Instruments[0].ID != 1 {
		t.Errorf("got %+v, want the trade, its row and no totals", r)
	}
}

func TestReport_ShortPeriod(t *testing.T) {
	market := newMarket()
	market.closes["VWRL"] = quotes(map[string]float64{"2024-12-31": 110})
	s := newTestStore(t, market, reportDay)
	r := getReport(t, s, newScenario(t, s, "a", buy(0, "2024-12-02", 10, 100))) // 29 days
	row := onlyRow(t, r)
	if row.Annualized != nil || row.AnnualizedMain != nil || row.OpenAnnualized != nil || row.Lots[0].Annualized != nil ||
		r.Totals.Annualized != nil {
		t.Errorf("29 days: got %+v and %+v, want no annualized values", row, r.Totals)
	}
	r = getReport(t, s, newScenario(t, s, "b", buy(0, "2024-12-01", 10, 100))) // 30 days
	if row := onlyRow(t, r); row.Annualized == nil || r.Totals.Annualized == nil {
		t.Errorf("30 days: got %+v and %+v, want annualized values", row, r.Totals)
	}
}

func TestReport_Empty(t *testing.T) {
	s := newTestStore(t, newMarket(), reportDay)
	r := getReport(t, s, newScenario(t, s, "a"))
	if r.Totals == nil || *r.Totals != (Totals{}) || len(r.Problems) != 0 || len(r.Instruments) != 0 || r.Scenario.Name != "a" {
		t.Errorf("got %+v, want totals of zero", r)
	}
	if _, err := s.Report(t.Context(), 99); !errors.Is(err, ErrScenarioNotFound) {
		t.Errorf("unknown scenario: got error %v", err)
	}
}

func TestReport_SplitAfterLastClose(t *testing.T) {
	market := newMarket()
	market.closes["VWRL"] = quotes(map[string]float64{"2024-12-29": 400})
	market.splits[1] = splitOn("2024-12-30", 4)
	s := newTestStore(t, market, reportDay)
	row := onlyRow(t, getReport(t, s, newScenario(t, s, "a", buy(0, "2024-01-01", 10, 400))))
	assertNear(t, "quantity", row.Quantity, 40)
	assertNear(t, "last price", row.LastPrice, 100)
	assertNear(t, "value", row.Value, 4000)
}

func TestListReports(t *testing.T) {
	market := newMarket()
	market.closes["VWRL"] = quotes(map[string]float64{"2024-12-31": 110})
	s := newTestStore(t, market, reportDay)
	newScenario(t, s, "b", buy(0, "2024-01-01", 10, 100))
	newScenario(t, s, "a")
	reports, err := s.ListReports(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if len(reports) != 2 || reports[0].Scenario.Name != "b" || reports[1].Scenario.Name != "a" {
		t.Fatalf("got %+v, want b and a", reports)
	}
	assertNear(t, "value of b", reports[0].Totals.Value, 1100)
}

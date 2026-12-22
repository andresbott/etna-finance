package papertrading

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/andresbott/etna/libs/irr"
)

// minAnnualizedDays is the shortest period with an annualized return. Shorter ones give extreme numbers.
const minAnnualizedDays = 30

type ProblemCode string

const (
	// These problems hide numbers.
	DeletedInstrument ProblemCode = "deleted_instrument"
	NoPrice           ProblemCode = "no_price"
	NoRate            ProblemCode = "no_rate"
	Oversold          ProblemCode = "oversold"
	// These are only warnings.
	StalePrice ProblemCode = "stale_price"
	StaleRate  ProblemCode = "stale_rate"
)

// Problem says why numbers are missing, or why they can be off. Date is zero when it has no meaning for the code.
type Problem struct {
	Code             ProblemCode
	InstrumentID     uint
	Symbol, Currency string
	Date             time.Time
}

type LotResult struct {
	Lot
	Value, Gain float64
	Annualized  *float64
}

// InstrumentResult holds the results of one instrument in its own currency, only AnnualizedMain is in the main currency.
// Percentages are nil when they have no value.
type InstrumentResult struct {
	Instrument
	Invested, Proceeds, Realized, Unrealized, TotalReturn float64
	Quantity, CostBasis, Value, LastPrice                 float64
	LastPriceDate, FirstTrade, LastTrade                  time.Time
	ROI, Annualized, AnnualizedMain, OpenAnnualized       *float64
	Lots                                                  []LotResult
	Problem                                               *Problem // when set, the numbers have no meaning
}

// Totals are the results of a scenario in the main currency.
type Totals struct {
	Invested, Proceeds, Value, Return float64
	Annualized                        *float64
}

type Report struct {
	Scenario           Scenario
	Trades             []Trade            // the newest first
	Instruments        []InstrumentResult // by symbol
	Totals             *Totals            // nil when there are problems
	Problems, Warnings []Problem
}

// marketSeries holds the market data of one instrument.
type marketSeries struct {
	Instrument
	deleted bool
	closes  series
	rates   series // nil in the main currency
	inMain  bool
	factor  SplitFactor
}

// rate returns how much of the currency of the instrument one unit of the main currency buys.
func (m *marketSeries) rate(day time.Time) (Quote, bool) {
	if m.inMain {
		return Quote{Date: day, Value: 1}, true
	}
	return m.rates.at(day)
}

// loader reads each series once for all scenarios of a request.
type loader struct {
	store       *Store
	instruments map[uint]*marketSeries
	rates       map[string]series
}

func (s *Store) newLoader() *loader {
	return &loader{store: s, instruments: map[uint]*marketSeries{}, rates: map[string]series{}}
}

func (l *loader) get(ctx context.Context, id uint) (*marketSeries, error) {
	if m, ok := l.instruments[id]; ok {
		return m, nil
	}
	market := l.store.market
	inst, found, err := market.Instrument(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("failed to get instrument %d: %w", id, err)
	}
	m := &marketSeries{Instrument: inst, deleted: !found}
	if !found {
		m.Instrument = Instrument{ID: id, Symbol: deletedSymbol}
		l.instruments[id] = m
		return m, nil
	}
	if m.closes, err = market.Closes(ctx, inst.Symbol); err != nil {
		return nil, fmt.Errorf("failed to get the prices of %s: %w", inst.Symbol, err)
	}
	if m.factor, err = market.SplitFactor(ctx, id); err != nil {
		return nil, fmt.Errorf("failed to get the splits of %s: %w", inst.Symbol, err)
	}
	m.inMain = inst.Currency == l.store.mainCurrency
	if !m.inMain {
		if m.rates, err = l.currency(ctx, inst.Currency); err != nil {
			return nil, err
		}
	}
	l.instruments[id] = m
	return m, nil
}

func (l *loader) currency(ctx context.Context, code string) (series, error) {
	if rates, ok := l.rates[code]; ok {
		return rates, nil
	}
	rates, err := l.store.market.Rates(ctx, l.store.mainCurrency, code)
	if err != nil {
		return nil, fmt.Errorf("failed to get the exchange rates of %s: %w", code, err)
	}
	l.rates[code] = rates
	return rates, nil
}

// cashFlow is money put in (negative) or taken out (positive) on a day.
type cashFlow struct {
	date   time.Time
	amount float64
}

// annualized returns the yearly return of the flows in percent, and nil for a short period or without a rate.
func annualized(flows []cashFlow, today time.Time) *float64 {
	if len(flows) == 0 {
		return nil
	}
	first := slices.MinFunc(flows, func(a, b cashFlow) int { return a.date.Compare(b.date) }).date
	if daysBetween(first, today) < minAnnualizedDays {
		return nil
	}
	in := make([]irr.Flow, len(flows))
	for i, f := range flows {
		in[i] = irr.Flow{Years: float64(daysBetween(first, f.date)) / 365, Amount: f.amount}
	}
	rate, found := irr.Rate(in)
	if !found {
		return nil
	}
	pct := rate * 100
	return &pct
}

// mainResult holds the results of one instrument in the main currency.
type mainResult struct {
	invested, proceeds, value float64
	flows                     []cashFlow
}

// evaluation is the result of one instrument with everything the scenario needs from it.
type evaluation struct {
	result            InstrumentResult
	main              mainResult
	problem, stale    *Problem
	staleRate         *Problem
	staleRateDaysLate int
}

func (m *marketSeries) problem(code ProblemCode, date time.Time) *Problem {
	return &Problem{Code: code, InstrumentID: m.ID, Symbol: m.Symbol, Currency: m.Currency, Date: date}
}

// evaluate values the trades of one instrument.
func evaluate(m *marketSeries, trades []Trade, today time.Time) evaluation {
	ev := evaluation{result: InstrumentResult{Instrument: m.Instrument}}
	fail := func(code ProblemCode, date time.Time) evaluation {
		ev.problem = m.problem(code, date)
		ev.result.Problem = ev.problem
		return ev
	}
	if m.deleted {
		return fail(DeletedInstrument, time.Time{})
	}
	h, err := replay(trades, m.factor, today)
	var oversold *OversoldError
	if errors.As(err, &oversold) {
		return fail(Oversold, oversold.Date)
	}

	r := &ev.result
	if len(h.Lots) > 0 {
		q, found := m.closes.at(today)
		if !found {
			return fail(NoPrice, time.Time{})
		}
		if daysBetween(q.Date, today) > maxQuoteAge {
			ev.stale = m.problem(StalePrice, q.Date)
		}
		r.LastPrice, r.LastPriceDate = q.Value/m.factor(q.Date, today), q.Date
	}
	r.Invested, r.Proceeds, r.Realized = h.Invested, h.Proceeds, h.Realized
	r.Quantity, r.CostBasis, r.Value = h.Quantity, h.CostBasis, h.Quantity*r.LastPrice
	r.Unrealized = r.Value - r.CostBasis
	r.TotalReturn = r.Realized + r.Unrealized
	r.FirstTrade, r.LastTrade = h.First, h.Last
	if r.Invested > 0 {
		roi := r.TotalReturn / r.Invested * 100
		r.ROI = &roi
	}
	r.Lots, r.OpenAnnualized = lotResults(h.Lots, r.LastPrice, today)

	flows := make([]cashFlow, 0, len(trades)+1)
	for _, t := range trades {
		flows = append(flows, flowOf(t))
	}
	if r.Value > 0 {
		flows = append(flows, cashFlow{today, r.Value})
	}
	r.Annualized = annualized(flows, today)
	if missing, ok := ev.convert(m, flows, today); !ok {
		ev.problem = m.problem(NoRate, missing) // the numbers in its own currency are still right
		return ev
	}
	r.AnnualizedMain = annualized(ev.main.flows, today)
	return ev
}

func flowOf(t Trade) cashFlow {
	if t.Type == Buy {
		return cashFlow{t.Date, -t.Amount()}
	}
	return cashFlow{t.Date, t.Amount()}
}

func lotResults(lots []Lot, price float64, today time.Time) ([]LotResult, *float64) {
	out := make([]LotResult, len(lots))
	var flows []cashFlow
	for i, l := range lots {
		value := l.Quantity * price
		own := []cashFlow{{l.OpenDate, -l.CostBasis}, {today, value}}
		out[i] = LotResult{Lot: l, Value: value, Gain: value - l.CostBasis, Annualized: annualized(own, today)}
		flows = append(flows, own...)
	}
	return out, annualized(flows, today)
}

// convert fills the results in the main currency. It returns the first date without a rate, and false, when one is
// missing. The last flow is the value of today when shares are held.
func (ev *evaluation) convert(m *marketSeries, flows []cashFlow, today time.Time) (time.Time, bool) {
	sorted := slices.Clone(flows)
	slices.SortStableFunc(sorted, func(a, b cashFlow) int { return a.date.Compare(b.date) })
	for _, f := range sorted {
		q, found := m.rate(f.date)
		if !found {
			return f.date, false
		}
		if late := daysBetween(q.Date, f.date); late > maxQuoteAge && late > ev.staleRateDaysLate {
			ev.staleRateDaysLate, ev.staleRate = late, m.problem(StaleRate, q.Date)
		}
		amount := f.amount / q.Value
		ev.main.flows = append(ev.main.flows, cashFlow{f.date, amount})
		if amount < 0 {
			ev.main.invested -= amount
		} else {
			ev.main.proceeds += amount
		}
	}
	if ev.result.Value > 0 {
		q, _ := m.rate(today) // found above
		ev.main.value = ev.result.Value / q.Value
		ev.main.proceeds -= ev.main.value
	}
	return time.Time{}, true
}

func (s *Store) report(ctx context.Context, l *loader, sc Scenario, trades []Trade) (Report, error) {
	out := Report{Scenario: sc, Trades: trades}
	var totals Totals
	var flows []cashFlow
	today := s.valueDay(trades)
	staleRates := map[string]evaluation{} // by currency, the oldest one
	for _, id := range instrumentIDs(trades) {
		m, err := l.get(ctx, id)
		if err != nil {
			return Report{}, err
		}
		ev := evaluate(m, tradesOf(trades, id), today)
		out.Instruments = append(out.Instruments, ev.result)
		if ev.problem != nil {
			out.Problems = append(out.Problems, *ev.problem)
		}
		if ev.stale != nil {
			out.Warnings = append(out.Warnings, *ev.stale)
		}
		if ev.staleRate != nil && ev.staleRateDaysLate > staleRates[m.Currency].staleRateDaysLate {
			staleRates[m.Currency] = ev
		}
		totals.Invested += ev.main.invested
		totals.Proceeds += ev.main.proceeds
		totals.Value += ev.main.value
		flows = append(flows, ev.main.flows...)
	}
	for _, ev := range staleRates {
		out.Warnings = append(out.Warnings, *ev.staleRate)
	}
	if len(out.Problems) == 0 {
		totals.Return = totals.Value + totals.Proceeds - totals.Invested
		totals.Annualized = annualized(flows, today)
		out.Totals = &totals
	}

	slices.SortFunc(out.Instruments, func(a, b InstrumentResult) int {
		return cmp.Or(cmp.Compare(a.Symbol, b.Symbol), cmp.Compare(a.ID, b.ID))
	})
	for _, list := range [][]Problem{out.Problems, out.Warnings} {
		slices.SortFunc(list, func(a, b Problem) int {
			return cmp.Or(cmp.Compare(a.Code, b.Code), cmp.Compare(a.Symbol, b.Symbol), cmp.Compare(a.InstrumentID, b.InstrumentID))
		})
	}
	return out, nil
}

// instrumentIDs returns the instruments of the trades, each one once.
func instrumentIDs(trades []Trade) []uint {
	var ids []uint
	for _, t := range trades {
		ids = append(ids, t.InstrumentID)
	}
	slices.Sort(ids)
	return slices.Compact(ids)
}

// Report values one scenario with the market data of now.
func (s *Store) Report(ctx context.Context, scenarioID uint) (Report, error) {
	sc, err := s.getScenario(ctx, scenarioID)
	if err != nil {
		return Report{}, err
	}
	trades, err := listTradesOf(ctx, s.db, scenarioID)
	if err != nil {
		return Report{}, err
	}
	return s.report(ctx, s.newLoader(), sc, trades)
}

// ListReports values all scenarios, by ID.
func (s *Store) ListReports(ctx context.Context) ([]Report, error) {
	return s.listReports(ctx, s.newLoader())
}

func (s *Store) listReports(ctx context.Context, l *loader) ([]Report, error) {
	scenarios, err := s.listScenarios(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]Report, len(scenarios))
	for i, sc := range scenarios {
		trades, err := listTradesOf(ctx, s.db, sc.ID)
		if err != nil {
			return nil, err
		}
		if out[i], err = s.report(ctx, l, sc, trades); err != nil {
			return nil, err
		}
	}
	return out, nil
}

package papertrading

import (
	"cmp"
	"fmt"
	"math"
	"slices"
	"time"
)

type TradeType string

const (
	Buy  TradeType = "buy"
	Sell TradeType = "sell"
)

// Trade is a hypothetical trade of a scenario. Quantity and Price are in the shares of Date, before any later split.
type Trade struct {
	ID, ScenarioID, InstrumentID uint
	Type                         TradeType
	Date                         time.Time // UTC midnight of the calendar day
	Quantity, Price              float64
}

// Amount is the money of the trade, rounded to cents.
func (t Trade) Amount() float64 { return roundMoney(t.Quantity * t.Price) }

func roundMoney(v float64) float64 { return math.Round(v*100) / 100 }

// SplitFactor returns the factor that converts a share count of the day from into one of the day to.
type SplitFactor func(from, to time.Time) float64

// Lot holds the shares of one buy that are not sold, in the shares of the asOf date of the replay.
type Lot struct {
	OpenDate                                       time.Time
	Quantity, OriginalQty, CostPerShare, CostBasis float64
}

// holding is the result of the trades of one instrument.
type holding struct {
	Lots                                              []Lot // the open lots, the oldest first
	Quantity, CostBasis, Invested, Proceeds, Realized float64
	First, Last                                       time.Time
}

// OversoldError means that a sell has more shares than are held on its date.
type OversoldError struct {
	InstrumentID, TradeID uint
	Symbol                string
	Date                  time.Time
}

func (e *OversoldError) Error() string {
	return fmt.Sprintf("cannot sell more shares of %s than held on %s", e.Symbol, e.Date.Format(time.DateOnly))
}

// sortTrades orders trades by date. On one day, the buys come before the sells, so that the order of entry does not matter.
func sortTrades(trades []Trade) {
	slices.SortFunc(trades, func(a, b Trade) int {
		return cmp.Or(a.Date.Compare(b.Date), cmp.Compare(a.Type, b.Type), cmp.Compare(a.ID, b.ID)) // "buy" < "sell"
	})
}

// openLot is a lot during the replay, in the shares of its open date.
type openLot struct {
	date               time.Time
	quantity, original float64
	cost               float64 // of the quantity
}

// dust is the share count below which a rest counts as nothing: it comes from floating point errors.
func dust(held float64) float64 { return math.Max(1e-6, 1e-9*held) }

type replayer struct {
	factor SplitFactor
	lots   []openLot
	out    holding
}

// held returns the shares held, in the shares of date.
func (r *replayer) held(date time.Time) float64 {
	sum := 0.0
	for _, l := range r.lots {
		sum += l.quantity * r.factor(l.date, date)
	}
	return sum
}

func (r *replayer) apply(t Trade) error {
	if r.out.First.IsZero() {
		r.out.First = t.Date
	}
	r.out.Last = t.Date
	amount := t.Amount()
	if t.Type == Buy {
		r.lots = append(r.lots, openLot{date: t.Date, quantity: t.Quantity, original: t.Quantity, cost: amount})
		r.out.Invested += amount
		return nil
	}

	held := r.held(t.Date)
	if t.Quantity > held+dust(held) {
		return &OversoldError{InstrumentID: t.InstrumentID, TradeID: t.ID, Date: t.Date}
	}
	cost := r.take(t.Quantity, t.Date, dust(held))
	r.out.Proceeds += amount
	r.out.Realized += amount - cost
	return nil
}

// take removes shares of date from the lots, the oldest first, and returns their cost.
func (r *replayer) take(quantity float64, date time.Time, tolerance float64) float64 {
	cost := 0.0
	for len(r.lots) > 0 && quantity > 0 {
		l := &r.lots[0]
		available := l.quantity * r.factor(l.date, date)
		if available <= quantity+tolerance {
			cost += l.cost
			quantity -= available
			r.lots = r.lots[1:]
			continue
		}
		part := quantity / available
		cost += l.cost * part
		l.cost -= l.cost * part
		l.quantity -= l.quantity * part
		quantity = 0
	}
	return cost
}

// replay applies the trades of one instrument up to asOf, a sell takes the oldest shares first. It returns an
// *OversoldError, without its symbol, when a sell has too many shares.
func replay(trades []Trade, factor SplitFactor, asOf time.Time) (holding, error) {
	sorted := slices.Clone(trades)
	sortTrades(sorted)
	r := replayer{factor: factor}
	for _, t := range sorted {
		if t.Date.After(asOf) {
			break
		}
		if err := r.apply(t); err != nil {
			return holding{}, err
		}
	}
	for _, l := range r.lots {
		f := factor(l.date, asOf)
		lot := Lot{OpenDate: l.date, Quantity: l.quantity * f, OriginalQty: l.original * f, CostBasis: l.cost}
		lot.CostPerShare = lot.CostBasis / lot.Quantity
		r.out.Lots = append(r.out.Lots, lot)
		r.out.Quantity += lot.Quantity
		r.out.CostBasis += lot.CostBasis
	}
	return r.out, nil
}

// sellFractions returns, by trade ID, which fraction of the shares held each sell of one instrument sold.
func sellFractions(trades []Trade, factor SplitFactor) (map[uint]float64, error) {
	sorted := slices.Clone(trades)
	sortTrades(sorted)
	r := replayer{factor: factor}
	out := map[uint]float64{}
	for _, t := range sorted {
		if t.Type == Sell {
			if held := r.held(t.Date); held > 0 {
				out[t.ID] = math.Min(1, t.Quantity/held)
			}
		}
		if err := r.apply(t); err != nil {
			return nil, err
		}
	}
	return out, nil
}

package papertrading

import (
	"context"
	"errors"
	"fmt"
	"time"

	"gorm.io/gorm"
)

// maxRecurringBuys limits the trades of one request.
const maxRecurringBuys = 2000

type Interval string

const (
	Weekly    Interval = "weekly"
	Monthly   Interval = "monthly"
	Quarterly Interval = "quarterly"
	Yearly    Interval = "yearly"
)

// RecurringBuy is a plan to buy for the same amount, in the currency of the instrument, at every interval.
type RecurringBuy struct {
	InstrumentID uint
	Amount       float64
	Start, End   time.Time // both days are part of the plan
	Interval     Interval
}

// MissingPriceError means that a buy or a sell has no price on its date and in the days after it.
type MissingPriceError struct {
	Symbol string
	Date   time.Time
	First  *time.Time // the date of the first stored price, nil without any
	Last   *time.Time // the date of the last one
}

func (e *MissingPriceError) Error() string {
	msg := fmt.Sprintf("no price for %s on %s or in the %d days after it", e.Symbol, e.Date.Format(time.DateOnly), maxQuoteAge)
	if e.First == nil {
		return msg + "; it has no stored prices"
	}
	if e.Last != nil && e.Date.After(*e.Last) {
		return msg + "; the last stored price is of " + e.Last.Format(time.DateOnly)
	}
	return msg + "; the first stored price is of " + e.First.Format(time.DateOnly)
}

// addMonths returns the same day n months later, or the last day of that month when it is shorter.
func addMonths(day time.Time, n int) time.Time {
	first := time.Date(day.Year(), day.Month()+time.Month(n), 1, 0, 0, 0, 0, time.UTC)
	last := first.AddDate(0, 1, -1).Day()
	return first.AddDate(0, 0, min(day.Day(), last)-1)
}

// occurrences returns the dates of a plan. It counts each one from the start, so that a short month does not move the
// ones after it. It stops one date after maxRecurringBuys.
func occurrences(start, end time.Time, interval Interval) []time.Time {
	var out []time.Time
	for i := 0; len(out) <= maxRecurringBuys; i++ {
		var date time.Time
		switch interval {
		case Weekly:
			date = start.AddDate(0, 0, 7*i)
		case Monthly:
			date = addMonths(start, i)
		case Quarterly:
			date = addMonths(start, 3*i)
		case Yearly:
			date = addMonths(start, 12*i)
		default:
			return nil
		}
		if date.After(end) {
			break
		}
		out = append(out, date)
	}
	return out
}

// quoteFrom returns the first close on or after day, at most 7 days later, or a *MissingPriceError.
func quoteFrom(closes series, symbol string, day time.Time) (Quote, error) {
	q, found := closes.next(day, maxQuoteAge)
	if found {
		return q, nil
	}
	missing := &MissingPriceError{Symbol: symbol, Date: day}
	if len(closes) > 0 {
		missing.First, missing.Last = &closes[0].Date, &closes[len(closes)-1].Date
	}
	return Quote{}, missing
}

// fill returns the shares that an amount buys on the day, or on the next day with a price. They are not rounded, so that
// the full amount is invested.
func fill(closes series, symbol string, amount float64, day time.Time) (float64, Quote, error) {
	q, err := quoteFrom(closes, symbol, day)
	if err != nil {
		return 0, Quote{}, err
	}
	quantity := amount / q.Value
	if !validNumber(quantity) {
		return 0, Quote{}, ValidationError("the amount is too large for the price of " + symbol)
	}
	return quantity, q, nil
}

func (s *Store) checkRecurringBuy(b RecurringBuy) ([]time.Time, error) {
	if !validNumber(b.Amount) {
		return nil, ValidationError("the amount must be greater than 0, and at most 1e12")
	}
	for _, date := range []time.Time{b.Start, b.End} {
		if err := s.checkDate(date); err != nil {
			return nil, err
		}
	}
	if b.End.Before(b.Start) {
		return nil, ValidationError("the end date cannot be before the start date")
	}
	dates := occurrences(b.Start, b.End, b.Interval)
	if len(dates) == 0 {
		return nil, ValidationError(fmt.Sprintf("unknown interval %q", b.Interval))
	}
	if len(dates) > maxRecurringBuys {
		return nil, ValidationError(fmt.Sprintf("the plan has more than %d buys", maxRecurringBuys))
	}
	return dates, nil
}

// CreateRecurringBuys creates all trades of the plan, or none when one of them has no price. It leaves out a last buy
// that still waits for a price, because it has not happened yet.
func (s *Store) CreateRecurringBuys(ctx context.Context, scenarioID uint, b RecurringBuy) ([]Trade, error) {
	if _, err := s.getScenario(ctx, scenarioID); err != nil {
		return nil, err
	}
	dates, err := s.checkRecurringBuy(b)
	if err != nil {
		return nil, err
	}
	inst, err := s.instrument(ctx, b.InstrumentID)
	if err != nil {
		return nil, err
	}
	closes, err := s.market.Closes(ctx, inst.Symbol)
	if err != nil {
		return nil, fmt.Errorf("failed to get the prices of %s: %w", inst.Symbol, err)
	}

	rows := make([]dbTrade, 0, len(dates))
	for i, date := range dates {
		quantity, q, err := fill(closes, inst.Symbol, b.Amount, date)
		if err != nil {
			var missing *MissingPriceError
			waits := errors.As(err, &missing) && i > 0 && i == len(dates)-1 && daysBetween(date, s.today()) < maxQuoteAge
			if waits {
				break
			}
			return nil, err
		}
		rows = append(rows, tradeToDB(Trade{
			ScenarioID: scenarioID, InstrumentID: b.InstrumentID, Type: Buy, Date: q.Date, Quantity: quantity, Price: q.Value,
		}))
	}
	err = s.changeTrades(ctx, scenarioID, []uint{b.InstrumentID}, func(tx *gorm.DB) error {
		return tx.CreateInBatches(&rows, 200).Error
	})
	if err != nil {
		return nil, err
	}
	out := make([]Trade, len(rows))
	for i, row := range rows {
		out[i] = tradeFromDB(row)
	}
	return out, nil
}

package papertrading

import (
	"context"
	"slices"
	"sort"
	"time"
)

// maxQuoteAge is how many days old a price can be to stand for a day, and how many days a buy can wait for one.
const maxQuoteAge = 7

type Instrument struct {
	ID                     uint
	Symbol, Name, Currency string
}

// Quote is a price or an exchange rate of a calendar day, at UTC midnight.
type Quote struct {
	Date  time.Time
	Value float64
}

// MarketData is what this module needs from market data. app/ passes the implementation in, see app/adapter.
//
// Closes and Rates return all quotes in ascending order, one per day, and none for an unknown series. Closes are as
// traded, not adjusted for splits. Rates tell how much of secondary one unit of main buys.
type MarketData interface {
	// Instrument returns false for a missing or deleted instrument.
	Instrument(ctx context.Context, id uint) (Instrument, bool, error)
	Closes(ctx context.Context, symbol string) ([]Quote, error)
	Rates(ctx context.Context, main, secondary string) ([]Quote, error)
	// SplitFactor also works for a deleted instrument.
	SplitFactor(ctx context.Context, instrumentID uint) (SplitFactor, error)
}

// series holds quotes in ascending order.
type series []Quote

// at returns the last quote on or before day.
func (s series) at(day time.Time) (Quote, bool) {
	i := sort.Search(len(s), func(i int) bool { return s[i].Date.After(day) })
	if i == 0 {
		return Quote{}, false
	}
	return s[i-1], true
}

// within is at, for a quote that is at most days old.
func (s series) within(day time.Time, days int) (Quote, bool) {
	q, found := s.at(day)
	if !found || daysBetween(q.Date, day) > days {
		return Quote{}, false
	}
	return q, true
}

// next returns the first quote on or after day, at most days later.
func (s series) next(day time.Time, days int) (Quote, bool) {
	i, _ := slices.BinarySearchFunc(s, day, func(q Quote, d time.Time) int { return q.Date.Compare(d) })
	if i == len(s) || daysBetween(day, s[i].Date) > days {
		return Quote{}, false
	}
	return s[i], true
}

// daysBetween counts the calendar days between two UTC midnights.
func daysBetween(from, to time.Time) int {
	return int(to.Sub(from) / (24 * time.Hour))
}

// calendarDay returns the calendar day of t, in the location of t, as UTC midnight.
func calendarDay(t time.Time) time.Time {
	y, m, d := t.Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

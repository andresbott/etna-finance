package accounting

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"golang.org/x/text/currency"
)

// fakeMarket is market data in memory. It follows the contract of MarketData: ErrInstrumentNotFound for a missing or
// deleted instrument, the latest value at or before t, and only times in UTC. The tests of app/adapter check the same
// contract against the real market data store.
type fakeMarket struct {
	instruments map[uint]Instrument
	lastID      uint
	series      map[string][]fakePoint // by symbol, or by "main/secondary"
	splits      map[uint][]Split       // active splits by instrument ID
}

type fakePoint struct {
	time  time.Time
	value float64
}

func newFakeMarket() *fakeMarket {
	return &fakeMarket{instruments: map[uint]Instrument{}, series: map[string][]fakePoint{}, splits: map[uint][]Split{}}
}

func (m *fakeMarket) GetInstrument(_ context.Context, id uint) (Instrument, error) {
	inst, ok := m.instruments[id]
	if !ok {
		return Instrument{}, ErrInstrumentNotFound
	}
	return inst, nil
}

// PriceAt returns the price in today's shares, like the adapter: the candle converts with the splits after it.
func (m *fakeMarket) PriceAt(_ context.Context, symbol string, t time.Time) (float64, bool, error) {
	price, found, err := m.at(symbol, t)
	if err != nil || !found || len(m.splits) == 0 {
		return price, found, err
	}
	for id, inst := range m.instruments {
		if inst.Symbol != symbol {
			continue
		}
		factor := splitFactorBetween(m.splits[id], m.candleTime(symbol, t), time.Now())
		return price / factor, true, nil
	}
	return price, found, nil
}

// candleTime returns the time of the newest price at or before t.
func (m *fakeMarket) candleTime(symbol string, t time.Time) time.Time {
	for _, p := range slices.Backward(m.series[symbol]) {
		if !p.time.After(t) {
			return p.time
		}
	}
	return t
}

// Splits returns the active splits of an instrument.
func (m *fakeMarket) Splits(_ context.Context, instrumentID uint) ([]Split, error) {
	return m.splits[instrumentID], nil
}

// addSplit stores an active split of an instrument: from old shares become to new shares on date.
func (m *fakeMarket) addSplit(instrumentID uint, date time.Time, from, to float64) {
	m.splits[instrumentID] = append(m.splits[instrumentID], Split{Date: date, From: from, To: to})
}

func (m *fakeMarket) RateAt(_ context.Context, main, secondary string, t time.Time) (float64, bool, error) {
	return m.at(main+"/"+secondary, t)
}

func (m *fakeMarket) at(name string, t time.Time) (float64, bool, error) {
	if t.Location() != time.UTC {
		return 0, false, errors.New("the time is not in UTC")
	}
	for _, p := range slices.Backward(m.series[name]) {
		if !p.time.After(t) {
			return p.value, true, nil
		}
	}
	return 0, false, nil
}

// addInstrument stores an instrument and returns its ID.
func (m *fakeMarket) addInstrument(symbol string, cur currency.Unit) uint {
	m.lastID++
	m.instruments[m.lastID] = Instrument{Symbol: symbol, Currency: cur}
	return m.lastID
}

// addDeletedInstrument returns the ID of an instrument that is deleted.
func (m *fakeMarket) addDeletedInstrument() uint {
	m.lastID++
	return m.lastID
}

// addPrice stores a price. Add the values of a series in the order of their dates.
func (m *fakeMarket) addPrice(symbol string, t time.Time, price float64) {
	m.series[symbol] = append(m.series[symbol], fakePoint{time: t, value: price})
}

// addRate stores how much of secondary one CHF buys: the main currency is CHF in every test.
func (m *fakeMarket) addRate(secondary string, t time.Time, rate float64) {
	m.addPrice("CHF/"+secondary, t, rate)
}

// Without splits the split factor is 1; with them it multiplies the splits between the two days.
func TestSplitFactorBetween(t *testing.T) {
	day := time.Date(2025, 3, 1, 0, 0, 0, 0, time.UTC)
	if got := splitFactorBetween(nil, day, day.AddDate(0, 1, 0)); got != 1 {
		t.Errorf("without splits: got %v, want 1", got)
	}
	splits := []Split{
		{Date: day.AddDate(0, 0, 10), From: 1, To: 10},
		{Date: day.AddDate(0, 0, 30), From: 1, To: 3},
	}
	for name, tc := range map[string]struct {
		from, to time.Time
		want     float64
	}{
		"across the split":      {day, day.AddDate(0, 0, 20), 10},
		"on the split date":     {day, day.AddDate(0, 0, 10), 10},
		"from the split date":   {day.AddDate(0, 0, 10), day.AddDate(0, 0, 20), 1},
		"before the split":      {day, day.AddDate(0, 0, 5), 1},
		"backwards is inverse":  {day.AddDate(0, 0, 20), day, 0.1},
		"late on the split day": {day, day.AddDate(0, 0, 10).Add(23 * time.Hour), 10},
		"late the day before":   {day.AddDate(0, 0, 9).Add(23 * time.Hour), day.AddDate(0, 0, 10), 10},
		"two splits multiply":   {day, day.AddDate(0, 0, 40), 30},
	} {
		t.Run(name, func(t *testing.T) {
			if got := splitFactorBetween(splits, tc.from, tc.to); got != tc.want {
				t.Errorf("got %v, want %v", got, tc.want)
			}
		})
	}
}

// Without market data, every instrument is missing.
func TestGetInstrumentWithoutMarketData(t *testing.T) {
	store := &Store{}
	if _, err := store.GetInstrument(t.Context(), 1); !errors.Is(err, ErrInstrumentNotFound) {
		t.Errorf("got error %v, want ErrInstrumentNotFound", err)
	}
}

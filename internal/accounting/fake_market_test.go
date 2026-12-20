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
}

type fakePoint struct {
	time  time.Time
	value float64
}

func newFakeMarket() *fakeMarket {
	return &fakeMarket{instruments: map[uint]Instrument{}, series: map[string][]fakePoint{}}
}

func (m *fakeMarket) GetInstrument(_ context.Context, id uint) (Instrument, error) {
	inst, ok := m.instruments[id]
	if !ok {
		return Instrument{}, ErrInstrumentNotFound
	}
	return inst, nil
}

func (m *fakeMarket) PriceAt(_ context.Context, symbol string, t time.Time) (float64, bool, error) {
	return m.at(symbol, t)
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

// Without market data, every instrument is missing.
func TestGetInstrumentWithoutMarketData(t *testing.T) {
	store := &Store{}
	if _, err := store.GetInstrument(t.Context(), 1); !errors.Is(err, ErrInstrumentNotFound) {
		t.Errorf("got error %v, want ErrInstrumentNotFound", err)
	}
}

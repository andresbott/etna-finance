package marketdata

import (
	"errors"
	"testing"

	"github.com/go-bumbu/testdbs"
	"golang.org/x/text/currency"
)

func TestCreateDeletedInstrument(t *testing.T) {
	for _, db := range testdbs.DBs() {
		t.Run(db.DbType(), func(t *testing.T) {
			ctx := t.Context()
			store, err := NewStore(db.ConnDbName("TestCreateDeletedInstrument"))
			if err != nil {
				t.Fatal(err)
			}
			first, err := store.CreateDeletedInstrument(ctx)
			if err != nil {
				t.Fatal(err)
			}
			second, err := store.CreateDeletedInstrument(ctx)
			if err != nil {
				t.Fatal(err)
			}
			if first == 0 || first == second {
				t.Errorf("got the IDs %d and %d, want two different ones", first, second)
			}
			if _, err := store.GetInstrument(ctx, first); !errors.Is(err, ErrInstrumentNotFound) {
				t.Errorf("got error %v, want %v", err, ErrInstrumentNotFound)
			}
			if list, err := store.ListInstruments(ctx); err != nil || len(list) != 0 {
				t.Errorf("got the instruments %v and error %v, want none", list, err)
			}
		})
	}
}

// An update can remove the currency, so a backup can have an instrument without one. A new one needs it.
func TestRestoreInstrumentWithoutCurrency(t *testing.T) {
	for _, db := range testdbs.DBs() {
		t.Run(db.DbType(), func(t *testing.T) {
			ctx := t.Context()
			store, err := NewStore(db.ConnDbName("TestRestoreInstrumentWithoutCurrency"))
			if err != nil {
				t.Fatal(err)
			}
			item := Instrument{Symbol: "AAA", Name: "AAA"}
			var invalid ValidationError
			if _, err := store.CreateInstrument(ctx, item); !errors.As(err, &invalid) {
				t.Errorf("got error %v for a new instrument, want a ValidationError", err)
			}
			id, err := store.RestoreInstrument(ctx, item)
			if err != nil {
				t.Fatal(err)
			}
			got, err := store.GetInstrument(ctx, id)
			if err != nil || got.Symbol != "AAA" || got.Currency != (currency.Unit{}) {
				t.Errorf("got %+v and error %v, want AAA without a currency", got, err)
			}
			if _, err := store.RestoreInstrument(ctx, Instrument{Name: "no symbol"}); !errors.As(err, &invalid) {
				t.Errorf("got error %v without a symbol, want a ValidationError", err)
			}
		})
	}
}

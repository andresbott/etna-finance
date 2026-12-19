package marketdata

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/go-bumbu/testdbs"
	"golang.org/x/text/currency"
	"gorm.io/gorm"
)

// assertOnlyInstrument checks that the store holds one instrument with one price on the given day.
func assertOnlyInstrument(t *testing.T, ctx context.Context, store *Store, symbol string, day time.Time, price float64) {
	t.Helper()
	instruments, err := store.ListInstruments(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(instruments) != 1 || instruments[0].Symbol != symbol {
		t.Errorf("got instruments %+v, want only %s", instruments, symbol)
	}
	symbols, err := store.ListPriceSymbols(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(symbols) != 1 || symbols[0] != symbol {
		t.Errorf("got price series %v, want only %s", symbols, symbol)
	}
	record, found, err := store.PriceAt(ctx, symbol, day)
	if err != nil {
		t.Fatal(err)
	}
	if !found || record.Close != price {
		t.Errorf("got price %+v, want %v", record, price)
	}
}

func TestWithTx(t *testing.T) {
	day := time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)
	for _, db := range testdbs.DBs() {
		t.Run(db.DbType(), func(t *testing.T) {
			// With one connection, a query outside the transaction blocks until the timeout.
			ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
			defer cancel()
			conn := db.ConnDbName("TestMarketdataWithTx")
			sqlDB, err := conn.DB()
			if err != nil {
				t.Fatal(err)
			}
			sqlDB.SetMaxOpenConns(1)
			store, err := NewStore(conn)
			if err != nil {
				t.Fatal(err)
			}

			fill := func(s *Store, symbol string, price float64) error {
				_, err := s.CreateInstrument(ctx, Instrument{Symbol: symbol, Name: symbol, Currency: currency.USD})
				if err != nil {
					return err
				}
				return s.IngestPrice(ctx, symbol, PricePoint{Time: day, Close: price})
			}

			if err := fill(store, "OLD", 1); err != nil {
				t.Fatal(err)
			}
			replace := func(tx *gorm.DB) error {
				bound, err := store.WithTx(tx)
				if err != nil {
					return err
				}
				if err := bound.WipeData(ctx); err != nil {
					return err
				}
				return fill(bound, "NEW", 2)
			}

			errForced := errors.New("forced")
			err = conn.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
				if err := replace(tx); err != nil {
					return err
				}
				return errForced
			})
			if !errors.Is(err, errForced) {
				t.Fatalf("got error %v, want the forced one", err)
			}
			assertOnlyInstrument(t, ctx, store, "OLD", day, 1)

			if err := conn.WithContext(ctx).Transaction(replace); err != nil {
				t.Fatal(err)
			}
			assertOnlyInstrument(t, ctx, store, "NEW", day, 2)
			if err := store.IngestPrice(ctx, "NEW", PricePoint{Time: day.AddDate(0, 0, 1), Close: 3}); err != nil {
				t.Errorf("the original store cannot write after the commit: %v", err)
			}
		})
	}
}

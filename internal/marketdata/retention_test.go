package marketdata

import (
	"context"
	"testing"
	"time"

	"github.com/go-bumbu/testdbs"
	"gorm.io/gorm"
)

const testYear = 365 * 24 * time.Hour

// assertRetention checks the stored retention of one series.
func assertRetention(ctx context.Context, t *testing.T, store *Store, name string, want time.Duration) {
	t.Helper()
	got, err := store.store.GetSeries(ctx, name)
	if err != nil {
		t.Fatalf("GetSeries %q: %v", name, err)
	}
	if got.Retention != want {
		t.Errorf("retention of %q = %v, want %v", name, got.Retention, want)
	}
}

// assertRetentionRecords checks that the price, the EPS and the rate written by fillRetentionSeries are stored.
func assertRetentionRecords(ctx context.Context, t *testing.T, store *Store, day time.Time) {
	t.Helper()
	prices, err := store.PriceHistory(ctx, "AAA", time.Time{}, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	if len(prices) != 1 || !prices[0].Time.Equal(day) || prices[0].Open != 1 || prices[0].Close != 2 || prices[0].Volume != 5 {
		t.Errorf("got prices %+v, want the one written before", prices)
	}
	eps, err := store.EPSHistory(ctx, "AAA", time.Time{}, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	if len(eps) != 1 || !eps[0].Time.Equal(day) || eps[0].Basic != 3 || eps[0].Diluted != 4 {
		t.Errorf("got EPS %+v, want the one written before", eps)
	}
	rates, err := store.RateHistory(ctx, "CHF", "USD", time.Time{}, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	if len(rates) != 1 || !rates[0].Time.Equal(day) || rates[0].Rate != 1.1 {
		t.Errorf("got rates %+v, want the one written before", rates)
	}
}

// fillRetentionSeries registers a price, an EPS and an FX series and writes one record to each.
func fillRetentionSeries(ctx context.Context, t *testing.T, store *Store, day time.Time) {
	t.Helper()
	for _, err := range []error{
		store.RegisterInstrument(ctx, "AAA"),
		store.RegisterEPSSeries(ctx, "AAA"),
		store.RegisterPair(ctx, "CHF", "USD"),
		store.IngestPrice(ctx, "AAA", PricePoint{Time: day, Open: 1, High: 2, Low: 1, Close: 2, Volume: 5}),
		store.IngestEPS(ctx, "AAA", EPSPoint{Time: day, Basic: 3, Diluted: 4}),
		store.IngestRate(ctx, "CHF", "USD", day, 1.1),
	} {
		if err != nil {
			t.Fatal(err)
		}
	}
}

// TestRetentionSync asserts that opening the store with another retention changes the existing series and keeps their
// records.
func TestRetentionSync(t *testing.T) {
	day := time.Date(2025, 1, 2, 0, 0, 0, 0, time.UTC)
	for _, db := range testdbs.DBs() {
		t.Run(db.DbType(), func(t *testing.T) {
			ctx := t.Context()
			conn := db.ConnDbName("TestRetentionSync")
			store, err := NewStore(conn)
			if err != nil {
				t.Fatal(err)
			}
			fillRetentionSeries(ctx, t, store, day)
			for _, name := range []string{seriesName("AAA"), epsSeriesName("AAA"), fxSeriesName("CHF", "USD")} {
				assertRetention(ctx, t, store, name, 10*testYear)
			}

			store, err = NewStore(conn, WithRetention(Retention{Price: 20 * testYear, EPS: 15 * testYear, FX: 12 * testYear}))
			if err != nil {
				t.Fatal(err)
			}
			assertRetention(ctx, t, store, seriesName("AAA"), 20*testYear)
			assertRetention(ctx, t, store, epsSeriesName("AAA"), 15*testYear)
			assertRetention(ctx, t, store, fxSeriesName("CHF", "USD"), 12*testYear)
			assertRetentionRecords(ctx, t, store, day)
		})
	}
}

// TestRetentionAppliesToNewSeries asserts that a new series gets the configured retention, in a transaction too.
func TestRetentionAppliesToNewSeries(t *testing.T) {
	for _, db := range testdbs.DBs() {
		t.Run(db.DbType(), func(t *testing.T) {
			ctx := t.Context()
			conn := db.ConnDbName("TestRetentionAppliesToNewSeries")
			retention := DefaultRetention()
			retention.Price = 30 * testYear
			store, err := NewStore(conn, WithRetention(retention))
			if err != nil {
				t.Fatal(err)
			}
			if err := store.RegisterInstrument(ctx, "AAA"); err != nil {
				t.Fatal(err)
			}
			err = conn.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
				bound, err := store.WithTx(tx)
				if err != nil {
					return err
				}
				return bound.RegisterInstrument(ctx, "BBB")
			})
			if err != nil {
				t.Fatal(err)
			}
			assertRetention(ctx, t, store, seriesName("AAA"), 30*testYear)
			assertRetention(ctx, t, store, seriesName("BBB"), 30*testYear)
		})
	}
}

func TestPriceRetentionStart(t *testing.T) {
	store := &Store{retention: DefaultRetention()}
	got := store.PriceRetentionStart(time.Date(2026, 12, 26, 15, 0, 0, 0, time.UTC))
	if want := time.Date(2016, 12, 29, 0, 0, 0, 0, time.UTC); !got.Equal(want) {
		t.Errorf("PriceRetentionStart = %v, want %v", got, want)
	}
}

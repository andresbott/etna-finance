package marketdata

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/go-bumbu/testdbs"
	"github.com/go-bumbu/timeseries"
	"github.com/google/go-cmp/cmp"

	"github.com/andresbott/etna/internal/marketdata/importer"
)

func TestIngestMissingPrices(t *testing.T) {
	flat := func(at time.Time, price float64) PricePoint {
		return PricePoint{Time: at, Open: price, High: price, Low: price, Close: price, Volume: price}
	}
	for _, db := range testdbs.DBs() {
		t.Run(db.DbType(), func(t *testing.T) {
			t.Run("writes_only_unpriced_days", func(t *testing.T) {
				ctx := t.Context()
				store := newStooqStore(t, db, "TestIngestMissingPrices_days", 100*testYear, nil)
				// A candle before the hour of the first point, and one after the hour of the last point
				ingestFlatPrice(ctx, t, store, splitDay(2026, 1, 5))
				ingestFlatPrice(ctx, t, store, splitDay(2026, 1, 7).Add(23*time.Hour))

				missing := flat(splitDay(2026, 1, 6).Add(5*time.Hour), 2)
				got, err := store.IngestMissingPrices(ctx, "ADBE", []PricePoint{
					flat(splitDay(2026, 1, 7).Add(5*time.Hour), 3),
					missing,
					flat(splitDay(2026, 1, 6).Add(6*time.Hour), 4), // the same day again
					flat(splitDay(2026, 1, 5).Add(5*time.Hour), 1),
				})
				if err != nil {
					t.Fatal(err)
				}
				if diff := cmp.Diff([]PricePoint{missing}, got); diff != "" {
					t.Errorf("written points mismatch (-want +got):\n%s", diff)
				}
				assertCloses(ctx, t, store, map[time.Time]float64{
					splitDay(2026, 1, 5): 99, missing.Time: 2, splitDay(2026, 1, 7).Add(23 * time.Hour): 99,
				})
			})

			t.Run("concurrent_calls_leave_one_candle_per_day", func(t *testing.T) {
				ctx := t.Context()
				store := newStooqStore(t, db, "TestIngestMissingPrices_race", 100*testYear, nil)
				const days = 20
				for i := range days {
					at := splitDay(2026, 1, 1).AddDate(0, 0, i)
					written := make(chan int, 2)
					for _, hour := range []time.Duration{0, 5 * time.Hour} {
						go func() {
							got, err := store.IngestMissingPrices(ctx, "ADBE", []PricePoint{flat(at.Add(hour), 1)})
							if err != nil {
								t.Error(err)
							}
							written <- len(got)
						}()
					}
					if n := <-written + <-written; n != 1 {
						t.Errorf("%v: wrote %d points, want 1", at, n)
					}
				}
				recs, err := store.PriceHistory(ctx, "ADBE", time.Time{}, time.Time{})
				if err != nil || len(recs) != days {
					t.Errorf("got %d candles (error %v), want %d", len(recs), err, days)
				}
			})

			t.Run("empty_input", func(t *testing.T) {
				ctx := t.Context()
				store := newStooqStore(t, db, "TestIngestMissingPrices_empty", 100*testYear, nil)
				if got, err := store.IngestMissingPrices(ctx, "ADBE", nil); err != nil || len(got) != 0 {
					t.Errorf("no points: got %v, error %v", got, err)
				}
				if _, err := store.IngestMissingPrices(ctx, "", []PricePoint{flat(splitDay(2026, 1, 5), 1)}); err == nil {
					t.Error("expected an error for an empty symbol")
				}
			})
		})
	}
}

func TestIngestPricesBulk(t *testing.T) {
	for _, db := range testdbs.DBs() {
		t.Run(db.DbType(), func(t *testing.T) {
			ctx := t.Context()
			dbCon := db.ConnDbName("TestIngestPricesBulk")
			store, err := NewStore(dbCon)
			if err != nil {
				t.Fatal(err)
			}

			t.Run("empty symbol returns error", func(t *testing.T) {
				err := store.IngestPricesBulk(ctx, "", []PricePoint{{Time: time.Now(), Close: 1.0}})
				if err == nil {
					t.Fatal("expected error for empty symbol")
				}
			})

			t.Run("empty points is no-op", func(t *testing.T) {
				err := store.IngestPricesBulk(ctx, "NOOP", nil)
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
			})

			t.Run("bulk ingest multiple points", func(t *testing.T) {
				points := []PricePoint{
					{Time: time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC), Open: 99.0, High: 105.0, Low: 98.0, Close: 100.0, Volume: 1000},
					{Time: time.Date(2025, 1, 2, 0, 0, 0, 0, time.UTC), Open: 100.5, High: 106.0, Low: 99.5, Close: 101.0, Volume: 1200},
					{Time: time.Date(2025, 1, 3, 0, 0, 0, 0, time.UTC), Open: 101.0, High: 107.0, Low: 100.0, Close: 102.0, Volume: 1100},
				}
				if err := store.RegisterInstrument(ctx, "BULK"); err != nil {
					t.Fatalf("register: %v", err)
				}
				err := store.IngestPricesBulk(ctx, "BULK", points)
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}

				records, err := store.PriceHistory(ctx, "BULK", time.Time{}, time.Time{})
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				if len(records) != 3 {
					t.Fatalf("expected 3 records, got %d", len(records))
				}

				// Verify all five OHLCV fields round-trip correctly
				r := records[0]
				if r.Open != 99.0 || r.High != 105.0 || r.Low != 98.0 || r.Close != 100.0 || r.Volume != 1000 {
					t.Errorf("record 0 OHLCV mismatch: got Open=%f High=%f Low=%f Close=%f Volume=%f",
						r.Open, r.High, r.Low, r.Close, r.Volume)
				}
			})

			t.Run("non-UTC times are normalized to UTC", func(t *testing.T) {
				cet := time.FixedZone("CET", 60*60)
				// 01:00 CET is the same instant as 00:00 UTC.
				local := time.Date(2025, 1, 10, 1, 0, 0, 0, cet)
				if err := store.RegisterInstrument(ctx, "TZ"); err != nil {
					t.Fatalf("register: %v", err)
				}
				if err := store.IngestPricesBulk(ctx, "TZ", []PricePoint{{Time: local, Close: 50.0}}); err != nil {
					t.Fatalf("unexpected error ingesting non-UTC time: %v", err)
				}
				records, err := store.PriceHistory(ctx, "TZ", time.Time{}, time.Time{})
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				if len(records) != 1 {
					t.Fatalf("expected 1 record, got %d", len(records))
				}
				if !records[0].Time.Equal(local) {
					t.Errorf("instant changed: got %v want %v", records[0].Time, local)
				}
				if records[0].Time.Location() != time.UTC {
					t.Errorf("expected UTC location, got %q", records[0].Time.Location())
				}
			})
		})
	}
}

func TestPriceHistory(t *testing.T) {
	for _, db := range testdbs.DBs() {
		t.Run(db.DbType(), func(t *testing.T) {
			ctx := t.Context()
			dbCon := db.ConnDbName("TestPriceHistory")
			store, err := NewStore(dbCon)
			if err != nil {
				t.Fatal(err)
			}

			// Seed data
			base := time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)
			if err := store.RegisterInstrument(ctx, "HIST"); err != nil {
				t.Fatalf("register: %v", err)
			}
			for i := range 5 {
				price := float64(100 + i)
				err := store.IngestPrice(ctx, "HIST", PricePoint{
					Time: base.AddDate(0, 0, i), Open: price, High: price + 1, Low: price - 1, Close: price,
				})
				if err != nil {
					t.Fatalf("seed ingest: %v", err)
				}
			}

			t.Run("empty symbol returns error", func(t *testing.T) {
				_, err := store.PriceHistory(ctx, "", time.Time{}, time.Time{})
				if err == nil {
					t.Fatal("expected error for empty symbol")
				}
			})

			t.Run("non-existent symbol returns nil", func(t *testing.T) {
				records, err := store.PriceHistory(ctx, "DOESNOTEXIST", time.Time{}, time.Time{})
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				if records != nil {
					t.Errorf("expected nil, got %v", records)
				}
			})

			t.Run("all records unbounded", func(t *testing.T) {
				records, err := store.PriceHistory(ctx, "HIST", time.Time{}, time.Time{})
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				if len(records) != 5 {
					t.Fatalf("expected 5 records, got %d", len(records))
				}
				for _, r := range records {
					if r.Symbol != "HIST" {
						t.Errorf("expected symbol HIST, got %q", r.Symbol)
					}
				}
			})

			t.Run("bounded range", func(t *testing.T) {
				start := base.AddDate(0, 0, 1)
				end := base.AddDate(0, 0, 3)
				records, err := store.PriceHistory(ctx, "HIST", start, end)
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				if len(records) < 1 {
					t.Fatal("expected at least 1 record in range")
				}
				for _, r := range records {
					if r.Time.Before(start) || r.Time.After(end) {
						t.Errorf("record time %v outside range [%v, %v]", r.Time, start, end)
					}
				}
			})
		})
	}
}

func TestLatestPrice(t *testing.T) {
	for _, db := range testdbs.DBs() {
		t.Run(db.DbType(), func(t *testing.T) {
			ctx := t.Context()
			dbCon := db.ConnDbName("TestLatestPrice")
			store, err := NewStore(dbCon)
			if err != nil {
				t.Fatal(err)
			}

			t.Run("empty symbol returns error", func(t *testing.T) {
				_, _, err := store.LatestPrice(ctx, "")
				if err == nil {
					t.Fatal("expected error for empty symbol")
				}
			})

			t.Run("non-existent symbol is not found", func(t *testing.T) {
				rec, found, err := store.LatestPrice(ctx, "NOPE")
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				if found {
					t.Errorf("expected no record, got %+v", rec)
				}
			})

			t.Run("returns most recent price", func(t *testing.T) {
				base := time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)
				if err := store.RegisterInstrument(ctx, "LATEST"); err != nil {
					t.Fatalf("register: %v", err)
				}
				if err := store.IngestPrice(ctx, "LATEST", PricePoint{Time: base, Close: 50.0}); err != nil {
					t.Fatalf("seed ingest: %v", err)
				}
				if err := store.IngestPrice(ctx, "LATEST", PricePoint{Time: base.AddDate(0, 0, 1), Close: 55.0}); err != nil {
					t.Fatalf("seed ingest: %v", err)
				}
				if err := store.IngestPrice(ctx, "LATEST", PricePoint{Time: base.AddDate(0, 0, 2), Close: 60.0}); err != nil {
					t.Fatalf("seed ingest: %v", err)
				}

				rec, found, err := store.LatestPrice(ctx, "LATEST")
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				if !found {
					t.Fatal("expected a record, got none")
				}
				if rec.Symbol != "LATEST" {
					t.Errorf("expected symbol LATEST, got %q", rec.Symbol)
				}
				if rec.Close != 60.0 {
					t.Errorf("expected close 60.0, got %f", rec.Close)
				}
			})
		})
	}
}

func TestEditPrice(t *testing.T) {
	for _, db := range testdbs.DBs() {
		t.Run(db.DbType(), func(t *testing.T) {
			ctx := t.Context()
			dbCon := db.ConnDbName("TestEditPrice")
			store, err := NewStore(dbCon)
			if err != nil {
				t.Fatal(err)
			}

			t.Run("update close value", func(t *testing.T) {
				base := time.Date(2025, 6, 1, 0, 0, 0, 0, time.UTC)
				if err := store.RegisterInstrument(ctx, "UPD"); err != nil {
					t.Fatalf("register: %v", err)
				}
				err := store.IngestPrice(ctx, "UPD", PricePoint{Time: base, Close: 200.0})
				if err != nil {
					t.Fatal(err)
				}

				// Edit in-place (same time, new close)
				err = store.EditPrice(ctx, "UPD", base, PricePoint{Time: base, Close: 250.0})
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}

				updated, err := store.PriceHistory(ctx, "UPD", time.Time{}, time.Time{})
				if err != nil {
					t.Fatal(err)
				}
				if len(updated) == 0 {
					t.Fatal("expected records after edit")
				}
				if updated[0].Close != 250.0 {
					t.Errorf("expected close 250.0, got %f", updated[0].Close)
				}
			})

			t.Run("editing a record's date is rejected", func(t *testing.T) {
				base := time.Date(2025, 7, 1, 0, 0, 0, 0, time.UTC)
				newTime := time.Date(2025, 7, 15, 0, 0, 0, 0, time.UTC)
				if err := store.RegisterInstrument(ctx, "UPDT"); err != nil {
					t.Fatalf("register: %v", err)
				}
				if err := store.IngestPrice(ctx, "UPDT", PricePoint{Time: base, Close: 300.0}); err != nil {
					t.Fatal(err)
				}

				// The date is the record's identity: an edit cannot move it to a new timestamp.
				err := store.EditPrice(ctx, "UPDT", base, PricePoint{Time: newTime, Close: 310.0})
				if !errors.Is(err, ErrDateImmutable) {
					t.Fatalf("EditPrice with changed date err = %v, want ErrDateImmutable", err)
				}

				// Nothing changed: the original record is intact and no record exists at newTime.
				orig, err := store.PriceHistory(ctx, "UPDT", base, base)
				if err != nil {
					t.Fatal(err)
				}
				if len(orig) != 1 || orig[0].Close != 300.0 {
					t.Fatalf("expected original record unchanged (close 300), got %+v", orig)
				}
				atNew, err := store.PriceHistory(ctx, "UPDT", newTime, newTime)
				if err != nil {
					t.Fatal(err)
				}
				if len(atNew) != 0 {
					t.Fatalf("expected no record at new time, got %d", len(atNew))
				}
			})
		})
	}
}

func TestDeletePriceAt(t *testing.T) {
	for _, db := range testdbs.DBs() {
		t.Run(db.DbType(), func(t *testing.T) {
			ctx := t.Context()
			dbCon := db.ConnDbName("TestDeletePriceAt")
			store, err := NewStore(dbCon)
			if err != nil {
				t.Fatal(err)
			}

			base := time.Date(2025, 3, 1, 0, 0, 0, 0, time.UTC)
			if err := store.RegisterInstrument(ctx, "DEL"); err != nil {
				t.Fatalf("register: %v", err)
			}
			err = store.IngestPrice(ctx, "DEL", PricePoint{Time: base, Close: 400.0})
			if err != nil {
				t.Fatal(err)
			}

			t.Run("delete existing record", func(t *testing.T) {
				err := store.DeletePriceAt(ctx, "DEL", base)
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}

				after, err := store.PriceHistory(ctx, "DEL", time.Time{}, time.Time{})
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				for _, r := range after {
					if r.Time.Equal(base) {
						t.Error("record should have been deleted")
					}
				}
			})

			t.Run("delete missing record returns ErrRecordNotFound", func(t *testing.T) {
				err := store.DeletePriceAt(ctx, "DEL", base)
				if !errors.Is(err, ErrRecordNotFound) {
					t.Fatalf("err = %v, want ErrRecordNotFound", err)
				}
			})
		})
	}
}

func TestDeletePricesInRange(t *testing.T) {
	first, last := splitDay(2025, 1, 1), splitDay(2025, 1, 3)
	early := time.Date(2025, 1, 2, 5, 0, 0, 0, time.UTC)
	for _, db := range testdbs.DBs() {
		t.Run(db.DbType(), func(t *testing.T) {
			ctx := t.Context()
			store := openSplitStore(t, db, "TestDeletePricesInRange")
			for _, symbol := range []string{"DEL", "KEEP"} {
				if err := store.RegisterInstrument(ctx, symbol); err != nil {
					t.Fatal(err)
				}
				points := []PricePoint{{Time: first, Close: 1}, {Time: early, Close: 2}, {Time: last, Close: 3}}
				if err := store.IngestPricesBulk(ctx, symbol, points); err != nil {
					t.Fatal(err)
				}
			}
			assertTimes := func(symbol string, want ...time.Time) {
				t.Helper()
				recs, err := store.PriceHistory(ctx, symbol, time.Time{}, time.Time{})
				if err != nil {
					t.Fatal(err)
				}
				var got []time.Time
				for _, r := range recs {
					got = append(got, r.Time)
				}
				if diff := cmp.Diff(want, got); diff != "" {
					t.Errorf("times of %s mismatch (-want +got):\n%s", symbol, diff)
				}
			}

			var invalid ValidationError
			if err := store.DeletePricesInRange(ctx, "DEL", last, first); !errors.As(err, &invalid) {
				t.Errorf("end before start: err = %v, want a ValidationError", err)
			}
			if err := store.DeletePricesInRange(ctx, "", first, last); err == nil {
				t.Error("empty symbol: expected an error")
			}
			if err := store.DeletePricesInRange(ctx, "NOPE", first, last); err != nil {
				t.Errorf("unknown symbol: unexpected error: %v", err)
			}
			canceled, cancel := context.WithCancel(ctx)
			cancel()
			if err := store.DeletePricesInRange(canceled, "DEL", first, last); err == nil {
				t.Error("canceled context: expected an error")
			}
			assertTimes("DEL", first, early, last)

			if err := store.DeletePricesInRange(ctx, "DEL", first, splitDay(2025, 1, 2)); err != nil {
				t.Fatal(err)
			}
			assertTimes("DEL", last)
			assertTimes("KEEP", first, early, last)
		})
	}
}

func TestPriceAt(t *testing.T) {
	for _, db := range testdbs.DBs() {
		t.Run(db.DbType(), func(t *testing.T) {
			ctx := t.Context()
			dbCon := db.ConnDbName("TestPriceAt")
			store, err := NewStore(dbCon)
			if err != nil {
				t.Fatal(err)
			}

			base := time.Date(2025, 4, 1, 0, 0, 0, 0, time.UTC)
			if err := store.RegisterInstrument(ctx, "ASOF"); err != nil {
				t.Fatalf("register: %v", err)
			}

			t.Run("no data at or before t is not found", func(t *testing.T) {
				rec, found, err := store.PriceAt(ctx, "ASOF", base)
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				if found {
					t.Fatalf("expected no record, got %+v", rec)
				}
			})

			t.Run("full candle returns record", func(t *testing.T) {
				if err := store.IngestPrice(ctx, "ASOF", PricePoint{
					Time: base, Open: 10, High: 12, Low: 9, Close: 11, Volume: 500,
				}); err != nil {
					t.Fatal(err)
				}
				rec, found, err := store.PriceAt(ctx, "ASOF", base.Add(time.Hour))
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				if !found {
					t.Fatal("expected a record, got none")
				}
				if rec.Open != 10 || rec.High != 12 || rec.Low != 9 || rec.Close != 11 || rec.Volume != 500 {
					t.Fatalf("record = %+v, want full OHLCV 10/12/9/11/500", rec)
				}
			})

			// A partial as-of snapshot (some OHLCV legs missing) must not be silently
			// zero-filled into a real-looking candle — it is rejected as an anomaly.
			t.Run("partial candle is rejected", func(t *testing.T) {
				if err := store.RegisterInstrument(ctx, "PART"); err != nil {
					t.Fatalf("register: %v", err)
				}
				// Write only close, leaving the other OHLCV legs absent at this time.
				if err := store.store.Write(ctx, seriesName("PART"), timeseries.Point{
					Time:   base,
					Values: map[string]float64{"close": 11},
				}); err != nil {
					t.Fatal(err)
				}
				if _, _, err := store.PriceAt(ctx, "PART", base.Add(time.Hour)); err == nil {
					t.Fatal("expected error for partial candle, got nil")
				}
			})
		})
	}
}

func TestPricePointsFromImporter(t *testing.T) {
	t.Run("nil input returns nil", func(t *testing.T) {
		result := PricePointsFromImporter(nil)
		if result != nil {
			t.Errorf("expected nil, got %v", result)
		}
	})

	t.Run("empty slice returns nil", func(t *testing.T) {
		result := PricePointsFromImporter([]importer.PricePoint{})
		if result != nil {
			t.Errorf("expected nil, got %v", result)
		}
	})

	t.Run("converts points correctly", func(t *testing.T) {
		input := []importer.PricePoint{
			{Time: time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC), Open: 9.0, High: 11.0, Low: 8.5, Close: 10.0, Volume: 500},
			{Time: time.Date(2025, 1, 2, 0, 0, 0, 0, time.UTC), Open: 19.0, High: 21.0, Low: 18.5, Close: 20.0, Volume: 600},
			{Time: time.Date(2025, 1, 3, 0, 0, 0, 0, time.UTC), Open: 29.0, High: 31.0, Low: 28.5, Close: 30.0, Volume: 700},
		}
		want := []PricePoint{
			{Time: time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC), Open: 9.0, High: 11.0, Low: 8.5, Close: 10.0, Volume: 500},
			{Time: time.Date(2025, 1, 2, 0, 0, 0, 0, time.UTC), Open: 19.0, High: 21.0, Low: 18.5, Close: 20.0, Volume: 600},
			{Time: time.Date(2025, 1, 3, 0, 0, 0, 0, time.UTC), Open: 29.0, High: 31.0, Low: 28.5, Close: 30.0, Volume: 700},
		}
		got := PricePointsFromImporter(input)
		if diff := cmp.Diff(want, got); diff != "" {
			t.Errorf("mismatch (-want +got):\n%s", diff)
		}
	})
}

func TestMaintenance(t *testing.T) {
	for _, db := range testdbs.DBs() {
		t.Run(db.DbType(), func(t *testing.T) {
			ctx := t.Context()
			dbCon := db.ConnDbName("TestMaintenance")
			store, err := NewStore(dbCon)
			if err != nil {
				t.Fatal(err)
			}

			// Seed some data so maintenance has something to work with
			base := time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)
			if err := store.RegisterInstrument(ctx, "MAINT"); err != nil {
				t.Fatalf("register: %v", err)
			}
			for i := range 3 {
				_ = store.IngestPrice(ctx, "MAINT", PricePoint{Time: base.AddDate(0, 0, i), Close: float64(100 + i)})
			}

			t.Run("maintenance runs without error", func(t *testing.T) {
				err := store.Maintenance(ctx)
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
			})

			t.Run("maintenance on empty store", func(t *testing.T) {
				dbCon2 := db.ConnDbName("TestMaintenanceEmpty")
				store2, err := NewStore(dbCon2)
				if err != nil {
					t.Fatal(err)
				}
				err = store2.Maintenance(t.Context())
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
			})
		})
	}
}

func ingestSplitPrices(ctx context.Context, t *testing.T, store *Store) {
	t.Helper()
	for _, p := range []PricePoint{
		{Time: splitDay(2026, 5, 29), Open: 300, High: 330, Low: 270, Close: 300, Volume: 1000},
		{Time: splitDay(2026, 6, 1), Open: 100, High: 110, Low: 90, Close: 100, Volume: 3000},
	} {
		if err := store.IngestPrice(ctx, "AAPL", p); err != nil {
			t.Fatal(err)
		}
	}
}

func TestAdjustedPriceHistory_SplitInRange(t *testing.T) {
	for _, db := range testdbs.DBs() {
		t.Run(db.DbType(), func(t *testing.T) {
			ctx := t.Context()
			store, inst := newSplitTestStore(t, db, "TestAdjustedPriceHistory_SplitInRange")
			mustCreateSplit(ctx, t, store, Split{InstrumentID: inst, Date: splitDay(2026, 6, 1), From: 1, To: 3})
			ingestSplitPrices(ctx, t, store)

			got, err := store.AdjustedPriceHistory(ctx, "AAPL", time.Time{}, time.Time{})
			if err != nil {
				t.Fatal(err)
			}
			if len(got) != 2 {
				t.Fatalf("want 2 records, got %d", len(got))
			}
			if got[0].Close != 100 || got[1].Close != 100 {
				t.Errorf("adjusted closes: want 100 and 100, got %v and %v", got[0].Close, got[1].Close)
			}
			if got[0].Open != 100 || got[0].High != 110 || got[0].Low != 90 {
				t.Errorf("adjusted OHL: want 100/110/90, got %+v", got[0])
			}
			if got[0].Volume != 3000 || got[1].Volume != 3000 {
				t.Errorf("adjusted volumes: want 3000 and 3000, got %v and %v", got[0].Volume, got[1].Volume)
			}

			stored, err := store.PriceHistory(ctx, "AAPL", time.Time{}, time.Time{})
			if err != nil {
				t.Fatal(err)
			}
			if stored[0].Close != 300 {
				t.Errorf("PriceHistory must keep the real value 300, got %v", stored[0].Close)
			}
		})
	}
}

func TestAdjustedPriceAt_BeforeSplit(t *testing.T) {
	for _, db := range testdbs.DBs() {
		t.Run(db.DbType(), func(t *testing.T) {
			ctx := t.Context()
			store, inst := newSplitTestStore(t, db, "TestAdjustedPriceAt_BeforeSplit")
			mustCreateSplit(ctx, t, store, Split{InstrumentID: inst, Date: splitDay(2026, 6, 1), From: 1, To: 3})
			ingestSplitPrices(ctx, t, store)

			rec, found, err := store.AdjustedPriceAt(ctx, "AAPL", splitDay(2026, 5, 30))
			if err != nil {
				t.Fatal(err)
			}
			if !found {
				t.Fatal("expected a record")
			}
			if rec.Close != 100 {
				t.Errorf("want close 100, got %v", rec.Close)
			}

			latest, found, err := store.AdjustedLatestPrice(ctx, "AAPL")
			if err != nil || !found {
				t.Fatalf("latest: found=%v err=%v", found, err)
			}
			if latest.Close != 100 {
				t.Errorf("latest close: want 100, got %v", latest.Close)
			}
		})
	}
}

func TestAdjustedPriceHistory_NoInstrument(t *testing.T) {
	for _, db := range testdbs.DBs() {
		t.Run(db.DbType(), func(t *testing.T) {
			ctx := t.Context()
			store := openSplitStore(t, db, "TestAdjustedPriceHistory_NoInstrument")
			if err := store.RegisterInstrument(ctx, "NOINST"); err != nil {
				t.Fatal(err)
			}
			if err := store.IngestPrice(ctx, "NOINST", PricePoint{
				Time: splitDay(2026, 5, 29), Open: 3, High: 4, Low: 2, Close: 3, Volume: 7,
			}); err != nil {
				t.Fatal(err)
			}
			got, err := store.AdjustedPriceHistory(ctx, "NOINST", time.Time{}, time.Time{})
			if err != nil {
				t.Fatal(err)
			}
			if len(got) != 1 || got[0].Close != 3 || got[0].Volume != 7 {
				t.Errorf("values must be unchanged, got %+v", got)
			}
		})
	}
}

func TestAdjustedPriceAt_AfterSplitUsesCandleTime(t *testing.T) {
	for _, db := range testdbs.DBs() {
		t.Run(db.DbType(), func(t *testing.T) {
			ctx := t.Context()
			store, inst := newSplitTestStore(t, db, "TestAdjustedPriceAt_AfterSplitUsesCandleTime")
			mustCreateSplit(ctx, t, store, Split{InstrumentID: inst, Date: splitDay(2026, 6, 1), From: 1, To: 3})
			if err := store.IngestPrice(ctx, "AAPL", PricePoint{
				Time: splitDay(2026, 5, 29), Open: 300, High: 330, Low: 270, Close: 300, Volume: 1000,
			}); err != nil {
				t.Fatal(err)
			}

			rec, found, err := store.AdjustedPriceAt(ctx, "AAPL", splitDay(2026, 6, 5))
			if err != nil || !found {
				t.Fatalf("found=%v err=%v", found, err)
			}
			if rec.Close != 100 || rec.Volume != 3000 {
				t.Errorf("candle before the split: want close 100 and volume 3000, got %+v", rec)
			}

			if err := store.IngestPrice(ctx, "AAPL", PricePoint{
				Time: splitDay(2026, 6, 1), Open: 100, High: 110, Low: 90, Close: 100, Volume: 3000,
			}); err != nil {
				t.Fatal(err)
			}
			rec, found, err = store.AdjustedPriceAt(ctx, "AAPL", splitDay(2026, 6, 5))
			if err != nil || !found {
				t.Fatalf("found=%v err=%v", found, err)
			}
			if rec.Close != 100 || rec.Volume != 3000 {
				t.Errorf("candle on the split day: want factor 1, got %+v", rec)
			}
		})
	}
}

func TestAdjustedPriceAt_NoSplits(t *testing.T) {
	for _, db := range testdbs.DBs() {
		t.Run(db.DbType(), func(t *testing.T) {
			ctx := t.Context()
			store, _ := newSplitTestStore(t, db, "TestAdjustedPriceAt_NoSplits")
			if err := store.IngestPrice(ctx, "AAPL", PricePoint{
				Time: splitDay(2020, 5, 29), Open: 300, High: 330, Low: 270, Close: 300, Volume: 1000,
			}); err != nil {
				t.Fatal(err)
			}
			rec, found, err := store.AdjustedPriceAt(ctx, "AAPL", splitDay(2026, 6, 5))
			if err != nil || !found {
				t.Fatalf("found=%v err=%v", found, err)
			}
			if rec.Close != 300 || rec.Volume != 1000 {
				t.Errorf("without splits the values stay, got %+v", rec)
			}
		})
	}
}

func TestAdjustedPriceAt_GapLongerThanLookback(t *testing.T) {
	for _, db := range testdbs.DBs() {
		t.Run(db.DbType(), func(t *testing.T) {
			ctx := t.Context()
			store, inst := newSplitTestStore(t, db, "TestAdjustedPriceAt_GapLongerThanLookback")
			mustCreateSplit(ctx, t, store, Split{InstrumentID: inst, Date: splitDay(2024, 1, 1), From: 1, To: 2})
			mustCreateSplit(ctx, t, store, Split{InstrumentID: inst, Date: splitDay(2025, 1, 1), From: 1, To: 3})
			points := []PricePoint{
				{Time: splitDay(2023, 12, 20), Open: 600, High: 600, Low: 600, Close: 600, Volume: 10},
				{Time: splitDay(2024, 3, 1), Open: 300, High: 300, Low: 300, Close: 300, Volume: 10},
			}
			for _, p := range points {
				if err := store.IngestPrice(ctx, "AAPL", p); err != nil {
					t.Fatal(err)
				}
			}

			// the newest candle is on 2024-03-01, far from the query and after the first split only
			rec, _, err := store.AdjustedPriceAt(ctx, "AAPL", splitDay(2026, 6, 1))
			if err != nil {
				t.Fatal(err)
			}
			if rec.Close != 100 || rec.Volume != 30 {
				t.Errorf("candle after the first split: want close 100, got %+v", rec)
			}

			// the newest candle is before both splits and the last split is long before the query
			rec, _, err = store.AdjustedPriceAt(ctx, "AAPL", splitDay(2024, 2, 1))
			if err != nil {
				t.Fatal(err)
			}
			if rec.Close != 100 || rec.Volume != 60 {
				t.Errorf("candle before both splits: want close 100, got %+v", rec)
			}
		})
	}
}

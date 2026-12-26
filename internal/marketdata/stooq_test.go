package marketdata

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/go-bumbu/testdbs"
	"github.com/google/go-cmp/cmp"
	"golang.org/x/text/currency"

	"github.com/andresbott/etna/internal/marketdata/importer"
)

// stooqRow is a day of a test file. The four prices are the same and the volume is 800.
type stooqRow struct {
	date  string
	price float64
}

var stooqRows = []stooqRow{
	{"19980105", 10},
	{"20040105", 30},
	{"20050523", 31},
	{"20050524", 32},
	{"20261223", 205.06},
}

func stooqFile(rows ...stooqRow) *strings.Reader {
	var b strings.Builder
	b.WriteString("<TICKER>,<PER>,<DATE>,<TIME>,<OPEN>,<HIGH>,<LOW>,<CLOSE>,<VOL>,<OPENINT>\n")
	for _, r := range rows {
		fmt.Fprintf(&b, "ADBE.US,D,%s,000000,%v,%v,%v,%v,800,0\n", r.date, r.price, r.price, r.price, r.price)
	}
	return strings.NewReader(b.String())
}

var adbeSplits = []Split{
	{Date: splitDay(1999, 10, 25), From: 1, To: 2},
	{Date: splitDay(2000, 10, 25), From: 1, To: 2},
	{Date: splitDay(2005, 5, 24), From: 1, To: 2},
}

// newStooqStore returns a store with the instrument ADBE and the given splits.
func newStooqStore(t *testing.T, db testdbs.TargetDb, name string, retention time.Duration, splits []Split) *Store {
	t.Helper()
	store, err := NewStore(db.ConnDbName(name), WithRetention(Retention{Price: retention, EPS: retention, FX: retention}))
	if err != nil {
		t.Fatal(err)
	}
	id, err := store.CreateInstrument(t.Context(), Instrument{Symbol: "ADBE", Name: "Adobe", Currency: currency.USD})
	if err != nil {
		t.Fatal(err)
	}
	for _, sp := range splits {
		sp.InstrumentID = id
		mustCreateSplit(t.Context(), t, store, sp)
	}
	return store
}

// ingestFlatPrice stores a day with 99 for all four prices and a volume of 7.
func ingestFlatPrice(ctx context.Context, t *testing.T, store *Store, at time.Time) {
	t.Helper()
	p := PricePoint{Time: at, Open: 99, High: 99, Low: 99, Close: 99, Volume: 7}
	if err := store.IngestPrice(ctx, "ADBE", p); err != nil {
		t.Fatal(err)
	}
}

func previewStooq(ctx context.Context, t *testing.T, store *Store, rows ...stooqRow) StooqPreview {
	t.Helper()
	got, found, err := store.PreviewStooq(ctx, "ADBE", stooqFile(rows...))
	if err != nil || !found {
		t.Fatalf("preview: found=%v err=%v", found, err)
	}
	return got
}

func importStooq(ctx context.Context, t *testing.T, store *Store, start, end time.Time) int {
	t.Helper()
	added, found, err := store.ImportStooq(ctx, "ADBE", stooqFile(stooqRows...), start, end)
	if err != nil || !found {
		t.Fatalf("import: found=%v err=%v", found, err)
	}
	return added
}

// assertCloses checks the time and the close of every stored price.
func assertCloses(ctx context.Context, t *testing.T, store *Store, want map[time.Time]float64) {
	t.Helper()
	recs, err := store.PriceHistory(ctx, "ADBE", time.Time{}, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	got := map[time.Time]float64{}
	for _, r := range recs {
		got[r.Time.UTC()] = r.Close
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("stored closes mismatch (-want +got):\n%s", diff)
	}
}

func assertSplitDates(t *testing.T, name string, got []Split, want ...time.Time) {
	t.Helper()
	var dates []time.Time
	for _, sp := range got {
		dates = append(dates, sp.Date)
	}
	if diff := cmp.Diff(want, dates); diff != "" {
		t.Errorf("%s mismatch (-want +got):\n%s", name, diff)
	}
}

func TestPreviewStooq(t *testing.T) {
	for _, db := range testdbs.DBs() {
		t.Run(db.DbType(), func(t *testing.T) {
			ctx := t.Context()
			store := newStooqStore(t, db, "TestPreviewStooq", 100*testYear, adbeSplits)

			t.Run("converts_with_splits", func(t *testing.T) {
				got := previewStooq(ctx, t, store, stooqRows...)
				if got.Ticker != "ADBE.US" || !got.First.Equal(splitDay(1998, 1, 5)) || !got.Last.Equal(splitDay(2026, 12, 23)) {
					t.Errorf("got %q from %v to %v", got.Ticker, got.First, got.Last)
				}
				want := []StooqDay{
					{Point: PricePoint{Time: splitDay(1998, 1, 5), Open: 80, High: 80, Low: 80, Close: 80, Volume: 100}},
					{Point: PricePoint{Time: splitDay(2004, 1, 5), Open: 60, High: 60, Low: 60, Close: 60, Volume: 400}},
					{Point: PricePoint{Time: splitDay(2005, 5, 23), Open: 62, High: 62, Low: 62, Close: 62, Volume: 400}},
					{Point: PricePoint{Time: splitDay(2005, 5, 24), Open: 32, High: 32, Low: 32, Close: 32, Volume: 800}},
					{Point: PricePoint{
						Time: splitDay(2026, 12, 23), Open: 205.06, High: 205.06, Low: 205.06, Close: 205.06, Volume: 800,
					}},
				}
				if diff := cmp.Diff(want, got.Days); diff != "" {
					t.Errorf("days mismatch (-want +got):\n%s", diff)
				}
				assertSplitDates(t, "splits", got.Splits, splitDay(1999, 10, 25), splitDay(2000, 10, 25), splitDay(2005, 5, 24))
				assertSplitDates(t, "skipped splits", got.SkippedSplits)
			})

			t.Run("skips_splits_after_the_file", func(t *testing.T) {
				got := previewStooq(ctx, t, store, stooqRow{"19980105", 10}, stooqRow{"20050520", 31})
				if got.Days[0].Point.Close != 40 || got.Days[1].Point.Close != 31 {
					t.Errorf("got %+v, want the closes 40 and 31", got.Days)
				}
				assertSplitDates(t, "splits", got.Splits, splitDay(1999, 10, 25), splitDay(2000, 10, 25))
				assertSplitDates(t, "skipped splits", got.SkippedSplits, splitDay(2005, 5, 24))
			})

			t.Run("split_on_the_last_file_day", func(t *testing.T) {
				got := previewStooq(ctx, t, store, stooqRow{"19980105", 10}, stooqRow{"20050524", 32})
				if got.Days[0].Point.Close != 80 {
					t.Errorf("close of 1998 = %v, want 80", got.Days[0].Point.Close)
				}
				assertSplitDates(t, "skipped splits", got.SkippedSplits)
			})

			t.Run("retention_start", func(t *testing.T) {
				before := store.PriceRetentionStart(time.Now())
				got := previewStooq(ctx, t, store, stooqRows...).RetentionStart
				after := store.PriceRetentionStart(time.Now())
				if got.Before(before) || got.After(after) {
					t.Errorf("retention start = %v, want %v", got, after)
				}
			})

			t.Run("reports_broken_rows", func(t *testing.T) {
				got := previewStooq(ctx, t, store, stooqRow{"20050523", 31}, stooqRow{"20050524", -1})
				if len(got.Days) != 1 || len(got.Errors) != 1 || got.Errors[0].Line != 3 {
					t.Errorf("got days %+v and errors %+v, want one of each", got.Days, got.Errors)
				}
			})

			t.Run("unknown_symbol", func(t *testing.T) {
				_, found, err := store.PreviewStooq(ctx, "NOPE", stooqFile(stooqRows...))
				if err != nil || found {
					t.Errorf("found=%v err=%v, want not found", found, err)
				}
			})

			t.Run("bad_file", func(t *testing.T) {
				_, _, err := store.PreviewStooq(ctx, "ADBE", strings.NewReader("Date,Close\n"))
				if !errors.Is(err, importer.ErrStooqFormat) {
					t.Errorf("err = %v, want ErrStooqFormat", err)
				}
			})

			t.Run("canceled_context", func(t *testing.T) {
				canceled, cancel := context.WithCancel(ctx)
				cancel()
				if _, _, err := store.PreviewStooq(canceled, "ADBE", stooqFile(stooqRows...)); err == nil {
					t.Error("expected an error")
				}
			})
		})
	}
}

func TestPreviewStooq_BrokenRowsAndSplits(t *testing.T) {
	for _, db := range testdbs.DBs() {
		t.Run(db.DbType(), func(t *testing.T) {
			ctx := t.Context()
			store := newStooqStore(t, db, "TestPreviewStooq_BrokenRowsAndSplits", 100*testYear, adbeSplits)

			t.Run("a_future_row_does_not_move_the_last_day", func(t *testing.T) {
				got := previewStooq(ctx, t, store, stooqRow{"19980105", 10}, stooqRow{"20050520", 31}, stooqRow{"20620520", 31})
				if !got.Last.Equal(splitDay(2005, 5, 20)) || got.Days[0].Point.Close != 40 {
					t.Errorf("got the last day %v and %+v, want 2005-05-20 and the first close 40", got.Last, got.Days)
				}
				if len(got.Errors) != 1 || got.Errors[0].Line != 4 {
					t.Errorf("errors = %+v, want one of line 4", got.Errors)
				}
				assertSplitDates(t, "skipped splits", got.SkippedSplits, splitDay(2005, 5, 24))
			})

			t.Run("an_absurd_price_does_not_overflow", func(t *testing.T) {
				got := previewStooq(ctx, t, store, stooqRow{"19980105", 1e308}, stooqRow{"19980106", 10}, stooqRow{"20050524", 32})
				if len(got.Errors) != 1 || got.Errors[0].Line != 2 {
					t.Errorf("errors = %+v, want one of line 2", got.Errors)
				}
				want := []StooqDay{
					{Point: PricePoint{Time: splitDay(1998, 1, 6), Open: 80, High: 80, Low: 80, Close: 80, Volume: 100}},
					{Point: PricePoint{Time: splitDay(2005, 5, 24), Open: 32, High: 32, Low: 32, Close: 32, Volume: 800}},
				}
				if diff := cmp.Diff(want, got.Days); diff != "" {
					t.Errorf("days mismatch (-want +got):\n%s", diff)
				}
			})
		})
	}
}

func TestPreviewStooq_ReverseSplit(t *testing.T) {
	for _, db := range testdbs.DBs() {
		t.Run(db.DbType(), func(t *testing.T) {
			ctx := t.Context()
			splits := []Split{{Date: splitDay(2005, 5, 24), From: 10, To: 1}}
			store := newStooqStore(t, db, "TestPreviewStooq_ReverseSplit", 100*testYear, splits)

			got := previewStooq(ctx, t, store, stooqRow{"20050523", 310}, stooqRow{"20050524", 320})
			old, split := got.Days[0].Point, got.Days[1].Point
			if math.Abs(old.Close-31) > 1e-9 || math.Abs(old.Volume-8000) > 1e-6 {
				t.Errorf("before the split: got %+v, want the close 31 and the volume 8000", old)
			}
			if split.Close != 320 || split.Volume != 800 {
				t.Errorf("on the split day: got %+v, want it unchanged", split)
			}
		})
	}
}

func TestPreviewStooq_ExistingDays(t *testing.T) {
	for _, db := range testdbs.DBs() {
		t.Run(db.DbType(), func(t *testing.T) {
			ctx := t.Context()
			store := newStooqStore(t, db, "TestPreviewStooq_ExistingDays", 100*testYear, adbeSplits)
			ingestFlatPrice(ctx, t, store, time.Date(2026, 12, 23, 5, 0, 0, 0, time.UTC))

			t.Run("marks_existing_days", func(t *testing.T) {
				got := previewStooq(ctx, t, store, stooqRows...)
				for _, day := range got.Days {
					if want := day.Point.Time.Equal(splitDay(2026, 12, 23)); day.Exists != want {
						t.Errorf("%v: exists = %v, want %v", day.Point.Time, day.Exists, want)
					}
				}
				if len(got.ExistingOutside) != 0 {
					t.Errorf("existing outside = %v, want none", got.ExistingOutside)
				}
			})

			t.Run("existing_outside", func(t *testing.T) {
				ingestFlatPrice(ctx, t, store, time.Date(2026, 12, 24, 5, 0, 0, 0, time.UTC))
				ingestFlatPrice(ctx, t, store, time.Date(2026, 12, 24, 6, 0, 0, 0, time.UTC))
				ingestFlatPrice(ctx, t, store, splitDay(2004, 1, 6))
				got := previewStooq(ctx, t, store, stooqRows...)
				want := []time.Time{splitDay(2004, 1, 6), splitDay(2026, 12, 24)}
				if diff := cmp.Diff(want, got.ExistingOutside); diff != "" {
					t.Errorf("existing outside mismatch (-want +got):\n%s", diff)
				}
				if len(got.Days) != len(stooqRows) {
					t.Errorf("got %d days, want only the %d of the file", len(got.Days), len(stooqRows))
				}
			})
		})
	}
}

func TestImportStooq(t *testing.T) {
	first, last := splitDay(1998, 1, 1), splitDay(2026, 12, 31)
	early := time.Date(2026, 12, 23, 5, 0, 0, 0, time.UTC)
	for _, db := range testdbs.DBs() {
		t.Run(db.DbType(), func(t *testing.T) {
			t.Run("fills_gaps_never_overwrites", func(t *testing.T) {
				ctx := t.Context()
				store := newStooqStore(t, db, "TestImportStooq_gaps", 100*testYear, adbeSplits)
				ingestFlatPrice(ctx, t, store, splitDay(2005, 5, 23))
				want := map[time.Time]float64{
					splitDay(1998, 1, 5): 80, splitDay(2004, 1, 5): 60, splitDay(2005, 5, 23): 99,
					splitDay(2005, 5, 24): 32, splitDay(2026, 12, 23): 205.06,
				}
				for _, wantAdded := range []int{4, 0} {
					if added := importStooq(ctx, t, store, first, last); added != wantAdded {
						t.Errorf("added = %d, want %d", added, wantAdded)
					}
					assertCloses(ctx, t, store, want)
				}
			})

			t.Run("keeps_an_early_candle_on_the_last_day", func(t *testing.T) {
				ctx := t.Context()
				store := newStooqStore(t, db, "TestImportStooq_early", 100*testYear, adbeSplits)
				ingestFlatPrice(ctx, t, store, early)
				if added := importStooq(ctx, t, store, first, last); added != 4 {
					t.Errorf("added = %d, want 4", added)
				}
				if err := store.Maintenance(ctx); err != nil {
					t.Fatal(err)
				}
				recs, err := store.PriceHistory(ctx, "ADBE", splitDay(2026, 12, 23), time.Time{})
				if err != nil {
					t.Fatal(err)
				}
				want := []PriceRecord{{Symbol: "ADBE", Time: early, Open: 99, High: 99, Low: 99, Close: 99, Volume: 7}}
				if diff := cmp.Diff(want, recs); diff != "" {
					t.Errorf("last day mismatch (-want +got):\n%s", diff)
				}
			})

			t.Run("respects_range", func(t *testing.T) {
				ctx := t.Context()
				store := newStooqStore(t, db, "TestImportStooq_range", 100*testYear, adbeSplits)
				if added := importStooq(ctx, t, store, splitDay(2004, 1, 1), splitDay(2005, 5, 23)); added != 2 {
					t.Errorf("added = %d, want 2", added)
				}
				assertCloses(ctx, t, store, map[time.Time]float64{splitDay(2004, 1, 5): 60, splitDay(2005, 5, 23): 62})
			})
		})
	}
}

func TestImportStooq_Refuses(t *testing.T) {
	recent := splitDay(2026, 1, 1)
	for _, db := range testdbs.DBs() {
		t.Run(db.DbType(), func(t *testing.T) {
			ctx := t.Context()
			store := newStooqStore(t, db, "TestImportStooq_Refuses", 10*testYear, adbeSplits)

			for name, dates := range map[string][2]time.Time{
				"refuses_before_retention": {splitDay(1998, 1, 1), splitDay(2026, 12, 31)},
				"refuses_end_before_start": {recent, recent.AddDate(0, 0, -1)},
			} {
				t.Run(name, func(t *testing.T) {
					added, _, err := store.ImportStooq(ctx, "ADBE", stooqFile(stooqRows...), dates[0], dates[1])
					var invalid ValidationError
					if !errors.As(err, &invalid) || added != 0 {
						t.Errorf("added=%d err=%v, want a ValidationError", added, err)
					}
					assertCloses(ctx, t, store, map[time.Time]float64{})
				})
			}

			t.Run("unknown_symbol", func(t *testing.T) {
				added, found, err := store.ImportStooq(ctx, "NOPE", stooqFile(stooqRows...), recent, recent)
				if err != nil || found || added != 0 {
					t.Errorf("added=%d found=%v err=%v, want not found", added, found, err)
				}
			})

			t.Run("bad_file", func(t *testing.T) {
				_, _, err := store.ImportStooq(ctx, "ADBE", strings.NewReader(""), recent, recent)
				if !errors.Is(err, importer.ErrStooqFormat) {
					t.Errorf("err = %v, want ErrStooqFormat", err)
				}
			})
		})
	}
}

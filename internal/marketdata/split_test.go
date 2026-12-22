package marketdata

import (
	"context"
	"errors"
	"math"
	"testing"
	"time"

	"github.com/go-bumbu/testdbs"
	"golang.org/x/text/currency"

	"github.com/andresbott/etna/internal/marketdata/importer"
)

func splitDay(y int, m time.Month, d int) time.Time {
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

func openSplitStore(t *testing.T, db testdbs.TargetDb, name string) *Store {
	t.Helper()
	store, err := NewStore(db.ConnDbName(name))
	if err != nil {
		t.Fatal(err)
	}
	return store
}

// newSplitTestStore returns a store with one instrument and the ID of that instrument.
func newSplitTestStore(t *testing.T, db testdbs.TargetDb, name string) (*Store, uint) {
	t.Helper()
	store := openSplitStore(t, db, name)
	id, err := store.CreateInstrument(t.Context(), Instrument{Symbol: "AAPL", Name: "Apple", Currency: currency.USD})
	if err != nil {
		t.Fatal(err)
	}
	return store, id
}

func mustCreateSplit(ctx context.Context, t *testing.T, store *Store, s Split) uint {
	t.Helper()
	id, err := store.CreateSplit(ctx, s)
	if err != nil {
		t.Fatalf("create split: %v", err)
	}
	return id
}

func TestFactorFromSplits_SameDayBoundary(t *testing.T) {
	splits := []Split{{Date: splitDay(2026, 6, 1), From: 1, To: 10}}
	cases := []struct {
		name     string
		from, to time.Time
		want     float64
	}{
		{"split day is in the new shares", splitDay(2026, 5, 31), splitDay(2026, 6, 1), 10},
		{"from the split day on there is no factor", splitDay(2026, 6, 1), splitDay(2026, 6, 2), 1},
		{"same day, reversed hours", time.Date(2026, 6, 1, 15, 0, 0, 0, time.UTC), time.Date(2026, 6, 1, 9, 0, 0, 0, time.UTC), 1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := factorFromSplits(splits, tc.from, tc.to); got != tc.want {
				t.Errorf("want %v, got %v", tc.want, got)
			}
		})
	}
}

func TestFactorFromSplits_MultipleAndReverse(t *testing.T) {
	splits := []Split{
		{Date: splitDay(2021, 3, 1), From: 1, To: 10},
		{Date: splitDay(2023, 1, 2), From: 3, To: 2},
		{Date: splitDay(2025, 5, 5), From: 10, To: 1},
	}
	want := 10 * (2.0 / 3) * 0.1
	if got := factorFromSplits(splits, splitDay(2020, 1, 1), splitDay(2026, 1, 1)); math.Abs(got-want) > 1e-9 {
		t.Errorf("forward: want %v, got %v", want, got)
	}
	if rev := factorFromSplits(splits, splitDay(2026, 1, 1), splitDay(2020, 1, 1)); math.Abs(rev-1/want) > 1e-9 {
		t.Errorf("reverse: want %v, got %v", 1/want, rev)
	}
}

func TestFactorFromSplits_NoSplits(t *testing.T) {
	if got := factorFromSplits(nil, splitDay(2020, 1, 1), splitDay(2026, 1, 1)); got != 1 {
		t.Errorf("want 1, got %v", got)
	}
}

func TestCreateSplit_Validation(t *testing.T) {
	for _, db := range testdbs.DBs() {
		t.Run(db.DbType(), func(t *testing.T) {
			ctx := t.Context()
			store, inst := newSplitTestStore(t, db, "TestCreateSplit_Validation")
			mustCreateSplit(ctx, t, store, Split{InstrumentID: inst, Date: splitDay(2020, 1, 1), From: 1, To: 2})
			tomorrow := time.Now().UTC().AddDate(0, 0, 1)

			cases := []struct {
				name  string
				split Split
			}{
				{"from zero", Split{InstrumentID: inst, Date: splitDay(2021, 1, 1), From: 0, To: 2}},
				{"from negative", Split{InstrumentID: inst, Date: splitDay(2021, 1, 1), From: -1, To: 2}},
				{"to zero", Split{InstrumentID: inst, Date: splitDay(2021, 1, 1), From: 1, To: 0}},
				{"from equals to", Split{InstrumentID: inst, Date: splitDay(2021, 1, 1), From: 2, To: 2}},
				{"tomorrow", Split{InstrumentID: inst, Date: tomorrow, From: 1, To: 2}},
				{"unknown instrument", Split{InstrumentID: inst + 1000, Date: splitDay(2021, 1, 1), From: 1, To: 2}},
				{"duplicate date", Split{InstrumentID: inst, Date: splitDay(2020, 1, 1), From: 1, To: 3}},
			}
			for _, tc := range cases {
				t.Run(tc.name, func(t *testing.T) {
					_, err := store.CreateSplit(ctx, tc.split)
					var ve ValidationError
					if !errors.As(err, &ve) {
						t.Errorf("want a ValidationError, got %v", err)
					}
				})
			}
		})
	}
}

func TestCreateSplit_DeletedRowBlocksDate(t *testing.T) {
	for _, db := range testdbs.DBs() {
		t.Run(db.DbType(), func(t *testing.T) {
			ctx := t.Context()
			store, inst := newSplitTestStore(t, db, "TestCreateSplit_DeletedRowBlocksDate")
			id, err := store.RestoreSplit(ctx, Split{InstrumentID: inst, Date: splitDay(2020, 1, 1), From: 1, To: 2, Source: SplitImported})
			if err != nil {
				t.Fatal(err)
			}
			if err := store.DeleteSplit(ctx, id); err != nil {
				t.Fatal(err)
			}
			_, err = store.CreateSplit(ctx, Split{InstrumentID: inst, Date: splitDay(2020, 1, 1), From: 1, To: 3})
			var ve ValidationError
			if !errors.As(err, &ve) {
				t.Fatalf("want a ValidationError, got %v", err)
			}
		})
	}
}

func TestSplit_GetUpdateDelete(t *testing.T) {
	for _, db := range testdbs.DBs() {
		t.Run(db.DbType(), func(t *testing.T) {
			ctx := t.Context()
			store, inst := newSplitTestStore(t, db, "TestSplit_GetUpdateDelete")
			id := mustCreateSplit(ctx, t, store, Split{InstrumentID: inst, Date: splitDay(2020, 1, 1), From: 1, To: 2, Source: SplitImported})

			got, found, err := store.GetSplit(ctx, id)
			if err != nil || !found {
				t.Fatalf("get: found=%v err=%v", found, err)
			}
			if got.Source != SplitManual || got.To != 2 || !got.Date.Equal(splitDay(2020, 1, 1)) {
				t.Errorf("unexpected split %+v", got)
			}

			if err := store.UpdateSplit(ctx, id, Split{InstrumentID: inst, Date: splitDay(2020, 2, 1), From: 1, To: 4}); err != nil {
				t.Fatal(err)
			}
			got, _, _ = store.GetSplit(ctx, id)
			if got.To != 4 || !got.Date.Equal(splitDay(2020, 2, 1)) {
				t.Errorf("update not applied: %+v", got)
			}

			if err := store.DeleteSplit(ctx, id); err != nil {
				t.Fatal(err)
			}
			if _, found, err := store.GetSplit(ctx, id); err != nil || found {
				t.Errorf("deleted split: found=%v err=%v", found, err)
			}
			all, err := store.ListAllSplits(ctx)
			if err != nil || len(all) != 0 {
				t.Errorf("manual split must be hard deleted: %v %v", all, err)
			}

			if err := store.UpdateSplit(ctx, id, Split{InstrumentID: inst, Date: splitDay(2020, 2, 1), From: 1, To: 4}); !errors.Is(err, ErrRecordNotFound) {
				t.Errorf("update unknown: want ErrRecordNotFound, got %v", err)
			}
			if err := store.DeleteSplit(ctx, id); !errors.Is(err, ErrRecordNotFound) {
				t.Errorf("delete unknown: want ErrRecordNotFound, got %v", err)
			}
		})
	}
}

func TestDeleteSplit_ImportedBecomesTombstone(t *testing.T) {
	for _, db := range testdbs.DBs() {
		t.Run(db.DbType(), func(t *testing.T) {
			ctx := t.Context()
			store, inst := newSplitTestStore(t, db, "TestDeleteSplit_ImportedBecomesTombstone")
			id, err := store.RestoreSplit(ctx, Split{InstrumentID: inst, Date: splitDay(2020, 1, 1), From: 1, To: 2, Source: SplitImported})
			if err != nil {
				t.Fatal(err)
			}
			if err := store.DeleteSplit(ctx, id); err != nil {
				t.Fatal(err)
			}
			active, err := store.ListSplits(ctx, inst)
			if err != nil || len(active) != 0 {
				t.Errorf("want no active split, got %v %v", active, err)
			}
			all, err := store.ListAllSplits(ctx)
			if err != nil {
				t.Fatal(err)
			}
			if len(all) != 1 || !all[0].Deleted {
				t.Errorf("want one deleted split, got %+v", all)
			}
			if _, found, _ := store.GetSplit(ctx, id); found {
				t.Error("GetSplit must not find a deleted split")
			}
		})
	}
}

func TestUpsertImportedSplits_KeepsManualAndDeleted(t *testing.T) {
	for _, db := range testdbs.DBs() {
		t.Run(db.DbType(), func(t *testing.T) {
			ctx := t.Context()
			store, inst := newSplitTestStore(t, db, "TestUpsertImportedSplits_KeepsManualAndDeleted")
			d1, d2, d3 := splitDay(2020, 1, 1), splitDay(2021, 1, 1), splitDay(2022, 1, 1)

			changed, err := store.UpsertImportedSplits(ctx, inst, []Split{
				{Date: d1, From: 1, To: 2}, {Date: d2, From: 1, To: 3},
			})
			if err != nil || !changed {
				t.Fatalf("first import: changed=%v err=%v", changed, err)
			}
			list, _ := store.ListSplits(ctx, inst)
			if len(list) != 2 || list[0].Source != SplitImported || !list[0].Date.Equal(d1) {
				t.Fatalf("unexpected list %+v", list)
			}
			// d1 is edited (manual), d2 is deleted (tombstone).
			if err := store.UpdateSplit(ctx, list[0].ID, Split{InstrumentID: inst, Date: d1, From: 1, To: 5}); err != nil {
				t.Fatal(err)
			}
			if err := store.DeleteSplit(ctx, list[1].ID); err != nil {
				t.Fatal(err)
			}

			changed, err = store.UpsertImportedSplits(ctx, inst, []Split{
				{Date: d1, From: 1, To: 7}, {Date: d2, From: 1, To: 9},
			})
			if err != nil || changed {
				t.Fatalf("second import: changed=%v err=%v", changed, err)
			}
			list, _ = store.ListSplits(ctx, inst)
			if len(list) != 1 || list[0].To != 5 || list[0].Source != SplitManual {
				t.Errorf("manual split must stay: %+v", list)
			}

			changed, err = store.UpsertImportedSplits(ctx, inst, []Split{{Date: d3, From: 1, To: 4}})
			if err != nil || !changed {
				t.Fatalf("new date: changed=%v err=%v", changed, err)
			}
			list, _ = store.ListSplits(ctx, inst)
			if len(list) != 2 || !list[1].Date.Equal(d3) {
				t.Errorf("new split missing: %+v", list)
			}
		})
	}
}

func TestUpsertImportedSplits_UpdatesImportedRatio(t *testing.T) {
	for _, db := range testdbs.DBs() {
		t.Run(db.DbType(), func(t *testing.T) {
			ctx := t.Context()
			store, inst := newSplitTestStore(t, db, "TestUpsertImportedSplits_UpdatesImportedRatio")
			d := splitDay(2020, 1, 1)
			if _, err := store.UpsertImportedSplits(ctx, inst, []Split{{Date: d, From: 1, To: 2}}); err != nil {
				t.Fatal(err)
			}
			if changed, err := store.UpsertImportedSplits(ctx, inst, []Split{{Date: d, From: 1, To: 2}}); err != nil || changed {
				t.Fatalf("same data: changed=%v err=%v", changed, err)
			}
			changed, err := store.UpsertImportedSplits(ctx, inst, []Split{{Date: d, From: 1, To: 3}})
			if err != nil || !changed {
				t.Fatalf("new ratio: changed=%v err=%v", changed, err)
			}
			list, _ := store.ListSplits(ctx, inst)
			if len(list) != 1 || list[0].To != 3 || list[0].Source != SplitImported {
				t.Errorf("ratio not updated: %+v", list)
			}
		})
	}
}

func TestInstrumentIDBySymbol(t *testing.T) {
	for _, db := range testdbs.DBs() {
		t.Run(db.DbType(), func(t *testing.T) {
			ctx := t.Context()
			store, inst := newSplitTestStore(t, db, "TestInstrumentIDBySymbol")
			id, found, err := store.InstrumentIDBySymbol(ctx, "AAPL")
			if err != nil || !found || id != inst {
				t.Errorf("got %d %v %v", id, found, err)
			}
			_, found, err = store.InstrumentIDBySymbol(ctx, "NOPE")
			if err != nil || found {
				t.Errorf("unknown symbol: found=%v err=%v", found, err)
			}
		})
	}
}

func TestWipeData_DeletesSplits(t *testing.T) {
	for _, db := range testdbs.DBs() {
		t.Run(db.DbType(), func(t *testing.T) {
			ctx := t.Context()
			store, inst := newSplitTestStore(t, db, "TestWipeData_DeletesSplits")
			mustCreateSplit(ctx, t, store, Split{InstrumentID: inst, Date: splitDay(2020, 1, 1), From: 1, To: 2})
			if err := store.WipeData(ctx); err != nil {
				t.Fatal(err)
			}
			all, err := store.ListAllSplits(ctx)
			if err != nil || len(all) != 0 {
				t.Errorf("want no splits after wipe: %v %v", all, err)
			}
		})
	}
}

func TestSplitsFromImporter_DropsBadRatios(t *testing.T) {
	d := splitDay(2024, 1, 1)
	got := SplitsFromImporter(7, []importer.SplitPoint{
		{Date: d, From: 1, To: 4},
		{Date: d, From: 0, To: 4},
		{Date: d, From: 1, To: 0},
		{Date: d, From: -1, To: 2},
		{Date: d, From: 2, To: 2},
		{Date: d, From: math.NaN(), To: 2},
		{Date: d, From: 1, To: math.Inf(1)},
	})
	if len(got) != 1 || got[0].InstrumentID != 7 || got[0].From != 1 || got[0].To != 4 || !got[0].Date.Equal(d) {
		t.Errorf("got %+v, want only the 1:4 split", got)
	}
}

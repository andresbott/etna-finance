package accounting

import (
	"errors"
	"math"
	"testing"
	"time"

	"github.com/go-bumbu/testdbs"
	"github.com/google/go-cmp/cmp"
	"github.com/google/go-cmp/cmp/cmpopts"
)

var (
	splitBuyDay = time.Date(2020, 8, 24, 0, 0, 0, 0, time.UTC)
	splitDay    = time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)
	afterSplit  = time.Date(2026, 7, 1, 0, 0, 0, 0, time.UTC)
)

// approx compares the quantities of lots and disposals with the rounding errors of a division.
var approx = cmpopts.EquateApprox(0, 1e-9)

// newSplitFixture has an instrument with a 1 → 10 split on splitDay, and one share bought at 300 on splitBuyDay as lot 1.
func newSplitFixture(t *testing.T, db testdbs.TargetDb, name string) restoreFixture {
	t.Helper()
	f := newRestoreFixture(t, db, name)
	f.market.addSplit(f.instrument, splitDay, 1, 10)
	buy := f.buy(f.inv, 1, 300)
	buy.Date = splitBuyDay
	f.add(t, buy)
	return f
}

func (f restoreFixture) sellOn(date time.Time, quantity, total float64, lots ...LotSelection) StockSell {
	sell := f.sell(quantity, total, 0)
	sell.Date = date
	sell.LotSelections = lots
	return sell
}

// lotRow is a lot with the fields that the split conversion sets.
type lotRow struct {
	ID, AccountID, SourceLotID        uint
	OpenDate, EntryDate               time.Time
	Quantity, OriginalQty, EntryQty   float64
	CostPerShare, CostBasis, ShortQty float64
	Status                            LotStatus
}

func lotRows(t *testing.T, f restoreFixture) []lotRow {
	t.Helper()
	var rows []lotRow
	for _, l := range f.tables(t).Lots {
		rows = append(rows, lotRow{
			l.ID, l.AccountID, l.SourceLotID, l.OpenDate.UTC(), l.EntryDate.UTC(), l.Quantity, l.OriginalQty, l.EntryQty,
			l.CostPerShare, l.CostBasis, l.ShortQty, l.Status,
		})
	}
	return rows
}

// disposalRow is a disposal without its IDs and date.
type disposalRow struct {
	LotID                          uint
	Quantity, EntryQty, RealizedGL float64
}

func disposalRows(t *testing.T, f restoreFixture) []disposalRow {
	t.Helper()
	var rows []disposalRow
	for _, d := range f.tables(t).Disposals {
		rows = append(rows, disposalRow{d.LotID, d.Quantity, d.EntryQty, d.RealizedGL})
	}
	return rows
}

// A sell after the split date is in the new shares: 10 of them close the lot of one old share.
func TestSell_AfterSplit(t *testing.T) {
	for _, db := range testdbs.DBs() {
		t.Run(db.DbType(), func(t *testing.T) {
			checkSellOfTen(t, newSplitFixture(t, db, "sellAfterSplit"), afterSplit)
		})
	}
}

// A sell on the split date is already in the new shares.
func TestSell_OnSplitDate(t *testing.T) {
	for _, db := range testdbs.DBs() {
		t.Run(db.DbType(), func(t *testing.T) {
			checkSellOfTen(t, newSplitFixture(t, db, "sellOnSplitDate"), splitDay)
		})
	}
}

// checkSellOfTen sells 10 new shares at 40 on date, and checks that they close the lot of the fixture.
func checkSellOfTen(t *testing.T, f restoreFixture, date time.Time) {
	t.Helper()
	f.add(t, f.sellOn(date, 10, 400))
	wantLots := []lotRow{{1, f.inv, 0, splitBuyDay, splitBuyDay, 0, 1, 1, 300, 0, 0, LotClosed}}
	if diff := cmp.Diff(wantLots, lotRows(t, f), approx); diff != "" {
		t.Errorf("unexpected lots (-want +got):\n%s", diff)
	}
	if diff := cmp.Diff([]disposalRow{{1, 1, 10, 100}}, disposalRows(t, f), approx); diff != "" {
		t.Errorf("unexpected disposals (-want +got):\n%s", diff)
	}
}

// After a 10 → 1 reverse split, one new share closes a lot of 10 old ones.
func TestSell_AfterReverseSplit(t *testing.T) {
	for _, db := range testdbs.DBs() {
		t.Run(db.DbType(), func(t *testing.T) {
			f := newRestoreFixture(t, db, "sellAfterReverseSplit")
			f.market.addSplit(f.instrument, splitDay, 10, 1)
			buy := f.buy(f.inv, 10, 300)
			buy.Date = splitBuyDay
			f.add(t, buy)
			f.add(t, f.sellOn(afterSplit, 1, 400))
			if diff := cmp.Diff([]disposalRow{{1, 10, 1, 100}}, disposalRows(t, f), approx); diff != "" {
				t.Errorf("unexpected disposals (-want +got):\n%s", diff)
			}
			if lot := lotRows(t, f)[0]; lot.Quantity != 0 || lot.Status != LotClosed {
				t.Errorf("got the lot %+v, want it closed", lot)
			}
		})
	}
}

// A sell before the split is in the old shares.
func TestSell_BeforeSplitUnchanged(t *testing.T) {
	for _, db := range testdbs.DBs() {
		t.Run(db.DbType(), func(t *testing.T) {
			f := newSplitFixture(t, db, "sellBeforeSplit")
			f.add(t, f.sellOn(splitDay.AddDate(0, 0, -1), 1, 400))
			if diff := cmp.Diff([]disposalRow{{1, 1, 1, 100}}, disposalRows(t, f)); diff != "" {
				t.Errorf("unexpected disposals (-want +got):\n%s", diff)
			}
		})
	}
}

// After the split, the lot has 10 shares and no more.
func TestSell_AfterSplitTooMany(t *testing.T) {
	for _, db := range testdbs.DBs() {
		t.Run(db.DbType(), func(t *testing.T) {
			f := newSplitFixture(t, db, "sellAfterSplitTooMany")
			before := f.tables(t)
			_, err := f.store.CreateTransaction(t.Context(), f.sellOn(afterSplit, 11, 440))
			var validation ValidationError
			if !errors.As(err, &validation) {
				t.Fatalf("got error %v, want a ValidationError", err)
			}
			_, err = f.store.CreateTransaction(t.Context(), f.sellOn(afterSplit, 10.5, 440, LotSelection{LotID: 1, Quantity: 10.5}))
			checkRefused(t, err, "lot 1 has only 10.0000 shares available, requested 10.5000", nil)
			if diff := cmp.Diff(before, f.tables(t)); diff != "" {
				t.Errorf("the refused sells changed the tables (-before +after):\n%s", diff)
			}
		})
	}
}

// A selection of a sell after the split is in the new shares.
func TestSellManual_AfterSplit(t *testing.T) {
	for _, db := range testdbs.DBs() {
		t.Run(db.DbType(), func(t *testing.T) {
			f := newSplitFixture(t, db, "sellManualAfterSplit")
			id := f.add(t, f.sellOn(afterSplit, 5, 200, LotSelection{LotID: 1, Quantity: 5}))

			wantLots := []lotRow{{1, f.inv, 0, splitBuyDay, splitBuyDay, 0.5, 1, 1, 300, 150, 0, LotPartial}}
			if diff := cmp.Diff(wantLots, lotRows(t, f), approx); diff != "" {
				t.Errorf("unexpected lots (-want +got):\n%s", diff)
			}
			if diff := cmp.Diff([]disposalRow{{1, 0.5, 5, 50}}, disposalRows(t, f), approx); diff != "" {
				t.Errorf("unexpected disposals (-want +got):\n%s", diff)
			}
			if diff := cmp.Diff([]LotSelection{{LotID: 1, Quantity: 5}}, txAs[StockSell](t, f.get(t, id)).LotSelections); diff != "" {
				t.Errorf("unexpected lot selections (-want +got):\n%s", diff)
			}

			// The sell of the rest closes the lot.
			f.add(t, f.sellOn(afterSplit, 5, 200, LotSelection{LotID: 1, Quantity: 5}))
			if lot := lotRows(t, f)[0]; lot.Quantity != 0 || lot.Status != LotClosed {
				t.Errorf("got the lot %+v, want it closed", lot)
			}
		})
	}
}

// A transfer after the split moves new shares. The new lot keeps the open date and the cost of the old one, in its units.
func TestTransfer_AfterSplit(t *testing.T) {
	for _, db := range testdbs.DBs() {
		t.Run(db.DbType(), func(t *testing.T) {
			f := newSplitFixture(t, db, "transferAfterSplit")
			move := f.move(f.inv, f.rsu, 4)
			move.Date = afterSplit
			id := f.add(t, move)

			want := []lotRow{
				{1, f.inv, 0, splitBuyDay, splitBuyDay, 0.6, 1, 1, 300, 180, 0, LotPartial},
				{2, f.rsu, 1, splitBuyDay, afterSplit, 0.4, 0.4, 4, 300, 120, 0, LotOpen},
			}
			if diff := cmp.Diff(want, lotRows(t, f), approx); diff != "" {
				t.Errorf("unexpected lots (-want +got):\n%s", diff)
			}

			// An update moves the new quantity in the shares of the transfer date.
			if err := f.store.UpdateTransaction(t.Context(), StockTransferUpdate{Quantity: ptr(10.0)}, id); err != nil {
				t.Fatal(err)
			}
			want = []lotRow{
				{1, f.inv, 0, splitBuyDay, splitBuyDay, 0, 1, 1, 300, 0, 0, LotClosed},
				{3, f.rsu, 1, splitBuyDay, afterSplit, 1, 1, 10, 300, 300, 0, LotOpen},
			}
			if diff := cmp.Diff(want, lotRows(t, f), approx); diff != "" {
				t.Errorf("unexpected lots after the update (-want +got):\n%s", diff)
			}

			// The delete gives the shares back.
			if err := f.store.DeleteTransaction(t.Context(), id); err != nil {
				t.Fatal(err)
			}
			want = []lotRow{{1, f.inv, 0, splitBuyDay, splitBuyDay, 1, 1, 1, 300, 300, 0, LotOpen}}
			if diff := cmp.Diff(want, lotRows(t, f), approx); diff != "" {
				t.Errorf("unexpected lots after the delete (-want +got):\n%s", diff)
			}
		})
	}
}

// The selections of a vest and a forfeit after the split are in the new shares, and a delete gives them back.
func TestVestAndForfeit_AfterSplit(t *testing.T) {
	for _, db := range testdbs.DBs() {
		t.Run(db.DbType(), func(t *testing.T) {
			f := newRestoreFixture(t, db, "vestAndForfeitAfterSplit")
			f.market.addSplit(f.instrument, splitDay, 1, 10)
			grant := f.grant(f.rsu)
			grant.Date, grant.Quantity, grant.FairMarketValue = splitBuyDay, 1, 300
			f.add(t, grant)

			vest := f.vest(LotSelection{LotID: 1, Quantity: 4})
			vest.Date, vest.VestingPrice = afterSplit, 40
			vestID := f.add(t, vest)
			forfeit := f.forfeit(LotSelection{LotID: 1, Quantity: 6})
			forfeit.Date = afterSplit.AddDate(0, 1, 0)
			forfeitID := f.add(t, forfeit)

			want := []lotRow{
				{1, f.rsu, 0, splitBuyDay, splitBuyDay, 0, 1, 1, 300, 0, 0, LotClosed},
				{2, f.inv, 0, afterSplit, afterSplit, 4, 4, 4, 40, 160, 0, LotOpen},
			}
			if diff := cmp.Diff(want, lotRows(t, f), approx); diff != "" {
				t.Errorf("unexpected lots (-want +got):\n%s", diff)
			}
			if diff := cmp.Diff([]disposalRow{{1, 0.4, 4, 0}, {1, 0.6, 6, 0}}, disposalRows(t, f), approx); diff != "" {
				t.Errorf("unexpected disposals (-want +got):\n%s", diff)
			}
			if diff := cmp.Diff([]LotSelection{{LotID: 1, Quantity: 4}}, txAs[StockVest](t, f.get(t, vestID)).LotSelections); diff != "" {
				t.Errorf("unexpected lot selections of the vest (-want +got):\n%s", diff)
			}

			// An update without selections keeps them.
			if err := f.store.UpdateTransaction(t.Context(), StockForfeitUpdate{Notes: ptr("new")}, forfeitID); err != nil {
				t.Fatal(err)
			}
			if err := f.store.UpdateTransaction(t.Context(), StockVestUpdate{VestingPrice: ptr(50.0)}, vestID); err != nil {
				t.Fatal(err)
			}
			if diff := cmp.Diff([]disposalRow{{1, 0.6, 6, 0}, {1, 0.4, 4, 0}}, disposalRows(t, f), approx); diff != "" {
				t.Errorf("unexpected disposals after the updates (-want +got):\n%s", diff)
			}

			// A later lot, half forfeited, must not get the shares of the vest back: they are 4 new shares, 0.4 old ones.
			later := splitBuyDay.AddDate(0, 0, 1)
			grant.Date = later
			f.add(t, grant) // lot 4
			other := f.forfeit(LotSelection{LotID: 4, Quantity: 5})
			other.Date = afterSplit
			f.add(t, other)

			for _, id := range []uint{forfeitID, vestID} {
				if err := f.store.DeleteTransaction(t.Context(), id); err != nil {
					t.Fatal(err)
				}
			}
			want = []lotRow{
				{1, f.rsu, 0, splitBuyDay, splitBuyDay, 1, 1, 1, 300, 300, 0, LotOpen},
				{4, f.rsu, 0, later, later, 0.5, 1, 1, 300, 150, 0, LotPartial},
			}
			if diff := cmp.Diff(want, lotRows(t, f), approx); diff != "" {
				t.Errorf("unexpected lots after the deletes (-want +got):\n%s", diff)
			}
		})
	}
}

// An update without selections takes the same shares again from the oldest lots, in the shares of the operation date.
func TestVestAndForfeitFIFO_AfterSplit(t *testing.T) {
	for _, db := range testdbs.DBs() {
		t.Run(db.DbType(), func(t *testing.T) {
			f := newRestoreFixture(t, db, "vestAndForfeitFIFOAfterSplit")
			f.market.addSplit(f.instrument, splitDay, 1, 10)
			grant := f.grant(f.rsu)
			grant.Date, grant.Quantity, grant.FairMarketValue = splitBuyDay, 1, 300
			f.add(t, grant)
			vest := f.vest(LotSelection{LotID: 1, Quantity: 4})
			vest.Date = afterSplit
			vestID := f.add(t, vest)
			forfeit := f.forfeit(LotSelection{LotID: 1, Quantity: 6})
			forfeit.Date = afterSplit
			forfeitID := f.add(t, forfeit)

			if err := f.store.UpdateTransaction(t.Context(), StockForfeitUpdate{LotSelections: []LotSelection{}}, forfeitID); err != nil {
				t.Fatal(err)
			}
			if err := f.store.UpdateTransaction(t.Context(), StockVestUpdate{LotSelections: []LotSelection{}}, vestID); err != nil {
				t.Fatal(err)
			}
			if diff := cmp.Diff([]disposalRow{{1, 0.6, 6, 0}, {1, 0.4, 4, 0}}, disposalRows(t, f), approx); diff != "" {
				t.Errorf("unexpected disposals (-want +got):\n%s", diff)
			}
			if lot := lotRows(t, f)[0]; math.Abs(lot.Quantity) > 1e-9 || lot.Status != LotClosed {
				t.Errorf("got the source lot %+v, want it closed", lot)
			}
		})
	}
}

// The migration fills the new fields of the rows written before they existed, and changes nothing on a second run.
func TestMigration_FillsEntryFields(t *testing.T) {
	for _, db := range testdbs.DBs() {
		t.Run(db.DbType(), func(t *testing.T) {
			f := newRestoreFixture(t, db, "migrationFillsEntryFields")
			f.add(t, f.buy(f.inv, 10, 100))   // lot 1
			f.add(t, f.move(f.inv, f.rsu, 4)) // lot 2, from lot 1
			f.add(t, f.move(f.inv, f.rsu, 2)) // lot 3, from lot 1, unmatched below
			f.add(t, f.sell(3, 60, 0))        // a disposal of lot 1
			f.add(t, f.vest(LotSelection{LotID: 2, Quantity: 1}))
			moveDay := f.day.AddDate(0, 0, 3)
			if err := f.store.db.Model(&dbTrade{}).Where("trade_type = ?", TransferInTrade).Update("date", moveDay).Error; err != nil {
				t.Fatal(err)
			}
			// the trade dates of the transfers moved, so the expected rows get them too
			want := f.tables(t)
			want.Lots[1].EntryDate, want.Lots[2].EntryDate = moveDay, moveDay
			want.Lots[2].SourceLotID, want.Lots[2].CostPerShare = 0, 11

			for _, sql := range []string{
				"UPDATE db_lots SET entry_qty = 0, entry_date = NULL, source_lot_id = 0 WHERE id <> 2",
				"UPDATE db_lot_disposals SET entry_qty = 0",
				"UPDATE db_lots SET cost_per_share = 11 WHERE id = 3",
			} {
				if err := f.store.db.Exec(sql).Error; err != nil {
					t.Fatal(err)
				}
			}
			if err := f.store.db.Model(&dbLot{}).Where("id = 2").Updates(map[string]any{"entry_qty": 0, "entry_date": time.Time{}, "source_lot_id": 0}).Error; err != nil {
				t.Fatal(err)
			}

			for run := range 2 {
				if _, err := NewStore(f.store.db, f.market); err != nil {
					t.Fatal(err)
				}
				got := f.tables(t)
				if diff := cmp.Diff(want.Lots, got.Lots, cmpopts.IgnoreFields(dbLot{}, "CreatedAt"), timeEqual); diff != "" {
					t.Errorf("run %d: unexpected lots (-want +got):\n%s", run, diff)
				}
				if diff := cmp.Diff(want.Disposals, got.Disposals, timeEqual); diff != "" {
					t.Errorf("run %d: unexpected disposals (-want +got):\n%s", run, diff)
				}
			}
		})
	}
}

// timeEqual compares times by their instant, without the location.
var timeEqual = cmp.Comparer(func(a, b time.Time) bool { return a.Equal(b) })

// newFractionalFixture has an instrument with a 1 → 10 split on splitDay, and two lots bought before it: 0.57 shares at
// 57 on splitBuyDay as lot 1, and in rsuLots, 0.57 and 1 granted shares in the rsu account instead.
func newFractionalFixture(t *testing.T, db testdbs.TargetDb, name string, grants bool) restoreFixture {
	t.Helper()
	f := newRestoreFixture(t, db, name)
	f.market.addSplit(f.instrument, splitDay, 1, 10)
	for i, quantity := range []float64{0.57, 1} {
		if grants {
			grant := f.grant(f.rsu)
			grant.Date, grant.Quantity, grant.FairMarketValue = splitBuyDay.AddDate(0, 0, i), quantity, 100
			f.add(t, grant)
			continue
		}
		buy := f.buy(f.inv, quantity, quantity*100)
		buy.Date = splitBuyDay.AddDate(0, 0, i)
		f.add(t, buy)
	}
	return f
}

// 0.57 old shares are 5.7 new ones, although 0.57 * 10 is 5.6999999999999993 in floats. 0.3 shares before a 1 → 3 split
// are 0.9, although 0.3 * 3 is 0.8999999999999999.
func TestSellAndTransferAll_FractionalAfterSplit(t *testing.T) {
	for _, db := range testdbs.DBs() {
		for _, tc := range []struct {
			name             string
			bought, from, to float64
			sold             float64
		}{
			{"tenfold", 0.57, 1, 10, 5.7},
			{"threefold", 0.3, 1, 3, 0.9},
		} {
			fixture := func(t *testing.T, name string) restoreFixture {
				t.Helper()
				f := newRestoreFixture(t, db, name+tc.name)
				f.market.addSplit(f.instrument, splitDay, tc.from, tc.to)
				buy := f.buy(f.inv, tc.bought, 100)
				buy.Date = splitBuyDay
				f.add(t, buy)
				return f
			}
			t.Run(db.DbType()+"/sell/"+tc.name, func(t *testing.T) {
				f := fixture(t, "sellAllFractional")
				f.add(t, f.sellOn(afterSplit, tc.sold, 150))
				want := []lotRow{{1, f.inv, 0, splitBuyDay, splitBuyDay, 0, tc.bought, tc.bought, 100 / tc.bought, 0, 0, LotClosed}}
				if diff := cmp.Diff(want, lotRows(t, f), approx); diff != "" {
					t.Errorf("unexpected lots (-want +got):\n%s", diff)
				}
				if diff := cmp.Diff([]disposalRow{{1, tc.bought, tc.sold, 50}}, disposalRows(t, f)); diff != "" {
					t.Errorf("unexpected disposals (-want +got):\n%s", diff)
				}
			})
			t.Run(db.DbType()+"/transfer/"+tc.name, func(t *testing.T) {
				f := fixture(t, "transferAllFractional")
				move := f.move(f.inv, f.rsu, tc.sold)
				move.Date = afterSplit
				f.add(t, move)
				want := []lotRow{
					{1, f.inv, 0, splitBuyDay, splitBuyDay, 0, tc.bought, tc.bought, 100 / tc.bought, 0, 0, LotClosed},
					{2, f.rsu, 1, splitBuyDay, afterSplit, tc.bought, tc.bought, tc.sold, 100 / tc.bought, 100, 0, LotOpen},
				}
				if diff := cmp.Diff(want, lotRows(t, f)); diff != "" {
					t.Errorf("unexpected lots (-want +got):\n%s", diff)
				}
			})
		}
	}
}

// A transfer, vest or delete that takes all shares of a lot with a factor that is not exact in floats leaves the next
// lot as it is: no rounding dust is taken from it or given back to it.
func TestNoDust_AfterSplit(t *testing.T) {
	later := splitBuyDay.AddDate(0, 0, 1)
	for _, db := range testdbs.DBs() {
		t.Run(db.DbType()+"/transfer", func(t *testing.T) {
			f := newFractionalFixture(t, db, "noDustTransfer", false)
			move := f.move(f.inv, f.rsu, 5.7)
			move.Date = afterSplit
			id := f.add(t, move)
			want := []lotRow{
				{1, f.inv, 0, splitBuyDay, splitBuyDay, 0, 0.57, 0.57, 100, 0, 0, LotClosed},
				{2, f.inv, 0, later, later, 1, 1, 1, 100, 100, 0, LotOpen},
				{3, f.rsu, 1, splitBuyDay, afterSplit, 0.57, 0.57, 5.7, 100, 57, 0, LotOpen},
			}
			if diff := cmp.Diff(want, lotRows(t, f)); diff != "" {
				t.Errorf("unexpected lots (-want +got):\n%s", diff)
			}

			// The second lot is sold; the delete of the transfer gives back only the shares of the first one.
			f.add(t, f.sellOn(afterSplit, 10, 100, LotSelection{LotID: 2, Quantity: 10}))
			if err := f.store.DeleteTransaction(t.Context(), id); err != nil {
				t.Fatal(err)
			}
			want = []lotRow{
				{1, f.inv, 0, splitBuyDay, splitBuyDay, 0.57, 0.57, 0.57, 100, 57, 0, LotOpen},
				{2, f.inv, 0, later, later, 0, 1, 1, 100, 0, 0, LotClosed},
			}
			if diff := cmp.Diff(want, lotRows(t, f)); diff != "" {
				t.Errorf("unexpected lots after the delete (-want +got):\n%s", diff)
			}
		})
		t.Run(db.DbType()+"/vest", func(t *testing.T) {
			f := newFractionalFixture(t, db, "noDustVest", true)
			vest := f.vest(LotSelection{LotID: 1, Quantity: 5.7})
			vest.Date = afterSplit
			id := f.add(t, vest)
			if err := f.store.UpdateTransaction(t.Context(), StockVestUpdate{LotSelections: []LotSelection{}}, id); err != nil {
				t.Fatal(err)
			}
			want := []lotRow{
				{1, f.rsu, 0, splitBuyDay, splitBuyDay, 0, 0.57, 0.57, 100, 0, 0, LotClosed},
				{2, f.rsu, 0, later, later, 1, 1, 1, 100, 100, 0, LotOpen},
				{4, f.inv, 0, afterSplit, afterSplit, 5.7, 5.7, 5.7, 20, 114, 0, LotOpen},
			}
			if diff := cmp.Diff(want, lotRows(t, f), approx); diff != "" {
				t.Errorf("unexpected lots (-want +got):\n%s", diff)
			}
		})
	}
}

package accounting

import (
	"errors"
	"testing"

	"github.com/go-bumbu/testdbs"
	"github.com/google/go-cmp/cmp"
)

// checkRefusedEdit checks that an edit fails with a ValidationError and changes no table.
func checkRefusedEdit(t *testing.T, f restoreFixture, update TransactionUpdate, id uint) {
	t.Helper()
	before := f.tables(t)
	err := f.store.UpdateTransaction(t.Context(), update, id)
	var validation ValidationError
	if !errors.As(err, &validation) {
		t.Fatalf("got error %v, want a ValidationError", err)
	}
	if diff := cmp.Diff(before, f.tables(t)); diff != "" {
		t.Errorf("the refused edit changed the tables (-before +after):\n%s", diff)
	}
}

// New trades after the recompute use the lots that exist: a short lot stays as it is, and the flag stays on.
func TestShortLot_NewTrades(t *testing.T) {
	for _, db := range testdbs.DBs() {
		t.Run(db.DbType(), func(t *testing.T) {
			ctx := t.Context()
			f, shortID := newShortSellFixture(t, db, "shortLotNewTrades")
			buy := f.buy(f.inv, 5, 2500)
			buy.Date = afterSplit.AddDate(0, 1, 0)
			f.add(t, buy)
			if diff := cmp.Diff(positionOf{5, 2500, 500, true}, positionRow(f.position(ctx, t, f.inv))); diff != "" {
				t.Errorf("unexpected position after the buy (-want +got):\n%s", diff)
			}

			sellID := f.add(t, f.sellOn(afterSplit.AddDate(0, 2, 0), 2, 1200))
			wantLots := []lotRow{
				{1, f.inv, 0, splitBuyDay, splitBuyDay, 0, 1, 1, 300, 0, 9, LotClosed},
				{2, f.inv, 0, buy.Date, buy.Date, 3, 5, 5, 500, 1500, 0, LotPartial},
			}
			if diff := cmp.Diff(wantLots, lotRows(t, f), approx); diff != "" {
				t.Errorf("unexpected lots (-want +got):\n%s", diff)
			}
			if diff := cmp.Diff([]disposalRow{{1, 10, 10, 100}, {2, 2, 2, 200}}, disposalRows(t, f), approx); diff != "" {
				t.Errorf("unexpected disposals (-want +got):\n%s", diff)
			}
			if diff := cmp.Diff(positionOf{3, 1500, 500, true}, positionRow(f.position(ctx, t, f.inv))); diff != "" {
				t.Errorf("unexpected position after the sell (-want +got):\n%s", diff)
			}
			if sell := txAs[StockSell](t, f.get(t, sellID)); sell.ShortAfterSplit || sell.RealizedGainLoss != 200 {
				t.Errorf("got the new sell %+v, want no warning and a gain of 200", sell)
			}
			if sell := txAs[StockSell](t, f.get(t, shortID)); !sell.ShortAfterSplit || sell.RealizedGainLoss != 100 {
				t.Errorf("got the short sell %+v, want the warning and a gain of 100", sell)
			}
		})
	}
}

// The list of transactions carries the warning of a short sell, as GetTransaction does, and only on that sell.
func TestListTransactions_ShortAfterSplit(t *testing.T) {
	for _, db := range testdbs.DBs() {
		t.Run(db.DbType(), func(t *testing.T) {
			ctx := t.Context()
			f, shortID := newShortSellFixture(t, db, "listShortAfterSplit")
			buy := f.buy(f.inv, 5, 2500)
			buy.Date = afterSplit.AddDate(0, 1, 0)
			f.add(t, buy)
			sellID := f.add(t, f.sellOn(afterSplit.AddDate(0, 2, 0), 2, 1200))

			txs, _, err := f.store.ListTransactions(ctx, ListOpts{
				StartDate: splitBuyDay.AddDate(-1, 0, 0),
				EndDate:   afterSplit.AddDate(1, 0, 0),
				Types:     []TxType{StockSellTransaction},
			})
			if err != nil {
				t.Fatal(err)
			}
			got := map[uint]bool{}
			for _, tx := range txs {
				sell, ok := tx.(StockSell)
				if !ok {
					t.Fatalf("got %T in the list, want only stock sells", tx)
				}
				got[sell.ID] = sell.ShortAfterSplit
			}
			if diff := cmp.Diff(map[uint]bool{shortID: true, sellID: false}, got); diff != "" {
				t.Errorf("unexpected short flags by sell (-want +got):\n%s", diff)
			}
		})
	}
}

// newShortTransferFixture has one share bought at 300 as lot 1, and a transfer of 10 to the RSU account after a 1 → 10
// split that is then deleted, with the recompute done: lot 1 is short by 9. It returns the ID of the transfer.
func newShortTransferFixture(t *testing.T, db testdbs.TargetDb, name string) (restoreFixture, uint) {
	t.Helper()
	f := newSplitFixture(t, db, name)
	move := f.move(f.inv, f.rsu, 10)
	move.Date = afterSplit
	id := f.add(t, move)
	f.market.splits[f.instrument] = nil
	f.recompute(t.Context(), t)
	if lot := lotRows(t, f)[0]; lot.ShortQty != 9 {
		t.Fatalf("got the lot %+v, want it short by 9", lot)
	}
	return f, id
}

// Deleting a transfer that is short after a split gives the lot back as it was.
func TestShortTransfer_Delete(t *testing.T) {
	for _, db := range testdbs.DBs() {
		t.Run(db.DbType(), func(t *testing.T) {
			ctx := t.Context()
			f, id := newShortTransferFixture(t, db, "shortTransferDelete")
			if err := f.store.DeleteTransaction(ctx, id); err != nil {
				t.Fatal(err)
			}
			wantLots := []lotRow{{1, f.inv, 0, splitBuyDay, splitBuyDay, 1, 1, 1, 300, 300, 0, LotOpen}}
			if diff := cmp.Diff(wantLots, lotRows(t, f), approx); diff != "" {
				t.Errorf("unexpected lots (-want +got):\n%s", diff)
			}
			if diff := cmp.Diff(positionOf{1, 300, 300, false}, positionRow(f.position(ctx, t, f.inv))); diff != "" {
				t.Errorf("unexpected position of the source (-want +got):\n%s", diff)
			}
			if diff := cmp.Diff(positionOf{0, 0, 0, false}, positionRow(f.position(ctx, t, f.rsu))); diff != "" {
				t.Errorf("unexpected position of the target (-want +got):\n%s", diff)
			}
		})
	}
}

// An edit of a short transfer that keeps its shares is refused; one to the shares that exist clears the shortfall.
func TestShortTransfer_Edit(t *testing.T) {
	for _, db := range testdbs.DBs() {
		t.Run(db.DbType(), func(t *testing.T) {
			ctx := t.Context()
			f, id := newShortTransferFixture(t, db, "shortTransferEdit")
			checkRefusedEdit(t, f, StockTransferUpdate{Notes: ptr("typo")}, id)

			if err := f.store.UpdateTransaction(ctx, StockTransferUpdate{Quantity: ptr(1.0)}, id); err != nil {
				t.Fatal(err)
			}
			wantLots := []lotRow{
				{1, f.inv, 0, splitBuyDay, splitBuyDay, 0, 1, 1, 300, 0, 0, LotClosed},
				{3, f.rsu, 1, splitBuyDay, afterSplit, 1, 1, 1, 300, 300, 0, LotOpen},
			}
			if diff := cmp.Diff(wantLots, lotRows(t, f), approx); diff != "" {
				t.Errorf("unexpected lots (-want +got):\n%s", diff)
			}
			if diff := cmp.Diff(positionOf{0, 0, 0, false}, positionRow(f.position(ctx, t, f.inv))); diff != "" {
				t.Errorf("unexpected position of the source (-want +got):\n%s", diff)
			}
			if diff := cmp.Diff(positionOf{1, 300, 300, false}, positionRow(f.position(ctx, t, f.rsu))); diff != "" {
				t.Errorf("unexpected position of the target (-want +got):\n%s", diff)
			}
		})
	}
}

// newShortVestFixture has one share granted at 300 as lot 1, and a vest of 10 at 40 after a 1 → 10 split that is then
// deleted, with the recompute done: lot 1 is short by 9. It returns the ID of the vest.
func newShortVestFixture(t *testing.T, db testdbs.TargetDb, name string) (restoreFixture, uint) {
	t.Helper()
	f := newRestoreFixture(t, db, name)
	f.market.addSplit(f.instrument, splitDay, 1, 10)
	grant := f.grant(f.rsu)
	grant.Date, grant.Quantity, grant.FairMarketValue = splitBuyDay, 1, 300
	f.add(t, grant)
	vest := f.vest(LotSelection{LotID: 1, Quantity: 10})
	vest.Date, vest.VestingPrice = afterSplit, 40
	id := f.add(t, vest)
	f.market.splits[f.instrument] = nil
	f.recompute(t.Context(), t)
	if lot := lotRows(t, f)[0]; lot.ShortQty != 9 {
		t.Fatalf("got the lot %+v, want it short by 9", lot)
	}
	return f, id
}

// Deleting a vest that is short after a split gives the grant lot back as it was.
func TestShortVest_Delete(t *testing.T) {
	for _, db := range testdbs.DBs() {
		t.Run(db.DbType(), func(t *testing.T) {
			ctx := t.Context()
			f, id := newShortVestFixture(t, db, "shortVestDelete")
			if err := f.store.DeleteTransaction(ctx, id); err != nil {
				t.Fatal(err)
			}
			wantLots := []lotRow{{1, f.rsu, 0, splitBuyDay, splitBuyDay, 1, 1, 1, 300, 300, 0, LotOpen}}
			if diff := cmp.Diff(wantLots, lotRows(t, f), approx); diff != "" {
				t.Errorf("unexpected lots (-want +got):\n%s", diff)
			}
			if diff := cmp.Diff(positionOf{1, 300, 300, false}, positionRow(f.position(ctx, t, f.rsu))); diff != "" {
				t.Errorf("unexpected position of the grant account (-want +got):\n%s", diff)
			}
			if diff := cmp.Diff(positionOf{0, 0, 0, false}, positionRow(f.position(ctx, t, f.inv))); diff != "" {
				t.Errorf("unexpected position of the vest account (-want +got):\n%s", diff)
			}
		})
	}
}

// An edit of a short vest that keeps its shares is refused, with the stored selections or with FIFO ones; an edit to
// the shares that exist clears the shortfall.
func TestShortVest_Edit(t *testing.T) {
	for _, db := range testdbs.DBs() {
		t.Run(db.DbType(), func(t *testing.T) {
			ctx := t.Context()
			f, id := newShortVestFixture(t, db, "shortVestEdit")
			checkRefusedEdit(t, f, StockVestUpdate{Description: ptr("renamed")}, id)
			checkRefusedEdit(t, f, StockVestUpdate{Description: ptr("renamed"), LotSelections: []LotSelection{}}, id)

			if err := f.store.UpdateTransaction(ctx, StockVestUpdate{LotSelections: []LotSelection{{LotID: 1, Quantity: 1}}}, id); err != nil {
				t.Fatal(err)
			}
			wantLots := []lotRow{
				{1, f.rsu, 0, splitBuyDay, splitBuyDay, 0, 1, 1, 300, 0, 0, LotClosed},
				{3, f.inv, 0, afterSplit, afterSplit, 1, 1, 1, 40, 40, 0, LotOpen},
			}
			if diff := cmp.Diff(wantLots, lotRows(t, f), approx); diff != "" {
				t.Errorf("unexpected lots (-want +got):\n%s", diff)
			}
			if diff := cmp.Diff(positionOf{0, 0, 0, false}, positionRow(f.position(ctx, t, f.rsu))); diff != "" {
				t.Errorf("unexpected position of the grant account (-want +got):\n%s", diff)
			}
			if diff := cmp.Diff(positionOf{1, 40, 40, false}, positionRow(f.position(ctx, t, f.inv))); diff != "" {
				t.Errorf("unexpected position of the vest account (-want +got):\n%s", diff)
			}
			if vest := txAs[StockVest](t, f.get(t, id)); vest.Quantity != 1 {
				t.Errorf("got the vest %+v, want 1 share", vest)
			}
		})
	}
}

// A FIFO edit of a vest selects from the settled lots: the give-back must not refill a short lot with phantom shares.
func TestShortVest_EditSelectsSettledLots(t *testing.T) {
	for _, db := range testdbs.DBs() {
		t.Run(db.DbType(), func(t *testing.T) {
			ctx := t.Context()
			f := newRestoreFixture(t, db, "shortVestEditFIFO")
			f.market.addSplit(f.instrument, splitDay, 1, 10)
			for i := range 2 {
				grant := f.grant(f.rsu)
				grant.Date, grant.Quantity, grant.FairMarketValue = splitBuyDay.AddDate(i, 0, 0), 1, 300
				f.add(t, grant)
			}
			forfeit := f.forfeit(LotSelection{LotID: 1, Quantity: 10})
			forfeit.Date = afterSplit
			f.add(t, forfeit)
			vest := f.vest(LotSelection{LotID: 2, Quantity: 1})
			vest.Date, vest.VestingPrice = afterSplit, 40
			id := f.add(t, vest)
			f.market.splits[f.instrument] = nil
			f.recompute(ctx, t)

			if err := f.store.UpdateTransaction(ctx, StockVestUpdate{LotSelections: []LotSelection{}}, id); err != nil {
				t.Fatal(err)
			}
			if diff := cmp.Diff([]LotSelection{{LotID: 2, Quantity: 1}}, txAs[StockVest](t, f.get(t, id)).LotSelections); diff != "" {
				t.Errorf("unexpected lot selections (-want +got):\n%s", diff)
			}
			lots := lotRows(t, f)
			if lots[0].Quantity != 0 || lots[0].ShortQty != 9 || lots[1].Quantity != 0 || lots[1].Status != LotClosed {
				t.Errorf("got the lots %+v, want lot 1 short by 9 and lot 2 closed", lots)
			}
		})
	}
}

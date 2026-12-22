package accounting

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/go-bumbu/testdbs"
	"github.com/google/go-cmp/cmp"
	"github.com/google/go-cmp/cmp/cmpopts"
)

// recompute runs RecomputeSplitUnits for the instrument of the fixture.
func (f restoreFixture) recompute(ctx context.Context, t *testing.T) {
	t.Helper()
	if err := f.store.RecomputeSplitUnits(ctx, f.instrument); err != nil {
		t.Fatal(err)
	}
}

// position returns the stored position of an account in the instrument of the fixture.
func (f restoreFixture) position(ctx context.Context, t *testing.T, account uint) Position {
	t.Helper()
	pos, err := f.store.GetPosition(ctx, account, f.instrument)
	if err != nil {
		t.Fatal(err)
	}
	return pos
}

// positionOf is a position without its IDs.
type positionOf struct {
	Quantity, CostBasis, AvgCost float64
	ShortAfterSplit              bool
}

func positionRow(p Position) positionOf {
	return positionOf{p.Quantity, p.CostBasis, p.AvgCost, p.ShortAfterSplit}
}

// ignoreUpdatedAt leaves out the time at which a position was written.
var ignoreUpdatedAt = cmpopts.IgnoreFields(dbPosition{}, "UpdatedAt")

// A split that is added between a buy and a sell makes the sell take fewer shares of the lot: its gain, the lot, the
// position and the entries of the sell change.
func TestRecomputeSplitUnits_SplitBetweenBuyAndSell(t *testing.T) {
	for _, db := range testdbs.DBs() {
		t.Run(db.DbType(), func(t *testing.T) {
			ctx := t.Context()
			f := newRestoreFixture(t, db, "recomputeBuyAndSell")
			buy := f.buy(f.inv, 10, 3000)
			buy.Date = splitBuyDay
			f.add(t, buy)
			sell := f.sellOn(afterSplit, 10, 400)
			sell.Fees = 5
			sellID := f.add(t, sell)
			if lot := lotRows(t, f)[0]; lot.Status != LotClosed {
				t.Fatalf("got the lot %+v, want it closed before the split", lot)
			}

			f.market.addSplit(f.instrument, splitDay, 1, 10)
			f.recompute(ctx, t)

			wantLots := []lotRow{{1, f.inv, 0, splitBuyDay, splitBuyDay, 9, 10, 10, 300, 2700, 0, LotPartial}}
			if diff := cmp.Diff(wantLots, lotRows(t, f), approx); diff != "" {
				t.Errorf("unexpected lots (-want +got):\n%s", diff)
			}
			if diff := cmp.Diff([]disposalRow{{1, 1, 10, 100}}, disposalRows(t, f), approx); diff != "" {
				t.Errorf("unexpected disposals (-want +got):\n%s", diff)
			}
			if lot := f.tables(t).Lots[0]; lot.ClosedDate != nil {
				t.Errorf("got the closed date %v, want none for a partial lot", lot.ClosedDate)
			}
			if diff := cmp.Diff(positionOf{90, 2700, 30, false}, positionRow(f.position(ctx, t, f.inv)), approx); diff != "" {
				t.Errorf("unexpected position (-want +got):\n%s", diff)
			}
			wantEntries := []entryOf{
				{f.cash, 395, stockCashInEntry},
				{f.cash, 95, incomeEntry},
				{f.cash, -5, expenseEntry},
				{f.inv, -300, stockSellEntry},
			}
			if diff := cmp.Diff(wantEntries, f.entriesOf(t, sellID)); diff != "" {
				t.Errorf("unexpected entries of the sell (-want +got):\n%s", diff)
			}
			got := txAs[StockSell](t, f.get(t, sellID))
			if got.CostBasis != 300 || got.RealizedGainLoss != 95 || got.Fees != 5 || got.ShortAfterSplit {
				t.Errorf("got the sell %+v, want cost 300, gain 95, fees 5 and no short", got)
			}
		})
	}
}

// A split that is added between a buy and a transfer makes the transfer move fewer lot units.
func TestRecomputeSplitUnits_SplitBetweenBuyAndTransfer(t *testing.T) {
	for _, db := range testdbs.DBs() {
		t.Run(db.DbType(), func(t *testing.T) {
			ctx := t.Context()
			f := newRestoreFixture(t, db, "recomputeBuyAndTransfer")
			buy := f.buy(f.inv, 10, 3000)
			buy.Date = splitBuyDay
			f.add(t, buy)
			move := f.move(f.inv, f.rsu, 4)
			move.Date = afterSplit
			f.add(t, move)

			f.market.addSplit(f.instrument, splitDay, 1, 10)
			f.recompute(ctx, t)

			want := []lotRow{
				{1, f.inv, 0, splitBuyDay, splitBuyDay, 9.6, 10, 10, 300, 2880, 0, LotPartial},
				{2, f.rsu, 1, splitBuyDay, afterSplit, 0.4, 0.4, 4, 300, 120, 0, LotOpen},
			}
			if diff := cmp.Diff(want, lotRows(t, f), approx); diff != "" {
				t.Errorf("unexpected lots (-want +got):\n%s", diff)
			}
			if diff := cmp.Diff(positionOf{96, 2880, 30, false}, positionRow(f.position(ctx, t, f.inv)), approx); diff != "" {
				t.Errorf("unexpected position of the source (-want +got):\n%s", diff)
			}
			if diff := cmp.Diff(positionOf{4, 120, 30, false}, positionRow(f.position(ctx, t, f.rsu)), approx); diff != "" {
				t.Errorf("unexpected position of the target (-want +got):\n%s", diff)
			}
		})
	}
}

// A deleted split can leave a sell with more shares than its lot had: the lot records the missing units, and the
// position and the sell carry the warning. The sell takes the shares that exist: the part beyond them carries no cost.
func TestRecomputeSplitUnits_ShortAfterSplit(t *testing.T) {
	for _, db := range testdbs.DBs() {
		t.Run(db.DbType(), func(t *testing.T) {
			ctx := t.Context()
			f, sellID := newShortSellFixture(t, db, "recomputeShortAfterSplit")

			wantLots := []lotRow{{1, f.inv, 0, splitBuyDay, splitBuyDay, 0, 1, 1, 300, 0, 9, LotClosed}}
			if diff := cmp.Diff(wantLots, lotRows(t, f), approx); diff != "" {
				t.Errorf("unexpected lots (-want +got):\n%s", diff)
			}
			if lot := f.tables(t).Lots[0]; lot.ClosedDate == nil || !lot.ClosedDate.Equal(afterSplit) {
				t.Errorf("got the closed date %v, want %v", lot.ClosedDate, afterSplit)
			}
			if diff := cmp.Diff([]disposalRow{{1, 10, 10, 100}}, disposalRows(t, f), approx); diff != "" {
				t.Errorf("unexpected disposals (-want +got):\n%s", diff)
			}
			wantEntries := []entryOf{
				{f.cash, 400, stockCashInEntry},
				{f.cash, 100, incomeEntry},
				{f.inv, -300, stockSellEntry},
			}
			if diff := cmp.Diff(wantEntries, f.entriesOf(t, sellID)); diff != "" {
				t.Errorf("unexpected entries of the sell (-want +got):\n%s", diff)
			}
			if diff := cmp.Diff(positionOf{0, 0, 0, true}, positionRow(f.position(ctx, t, f.inv))); diff != "" {
				t.Errorf("unexpected position (-want +got):\n%s", diff)
			}
			positions, err := f.store.ListPositions(ctx, ListPositionsOpts{AccountID: f.inv})
			if err != nil {
				t.Fatal(err)
			}
			if len(positions) != 1 || !positions[0].ShortAfterSplit {
				t.Errorf("got the positions %+v, want the short one listed", positions)
			}
			sell := txAs[StockSell](t, f.get(t, sellID))
			if !sell.ShortAfterSplit || sell.CostBasis != 300 || sell.RealizedGainLoss != 100 {
				t.Errorf("got the sell %+v, want the short warning, cost 300 and a gain of 100", sell)
			}

			// The split comes back: the warning goes away.
			f.market.addSplit(f.instrument, splitDay, 1, 10)
			f.recompute(ctx, t)
			if diff := cmp.Diff(positionOf{0, 0, 0, false}, positionRow(f.position(ctx, t, f.inv))); diff != "" {
				t.Errorf("unexpected position after the split is back (-want +got):\n%s", diff)
			}
			if sell := txAs[StockSell](t, f.get(t, sellID)); sell.ShortAfterSplit || sell.RealizedGainLoss != 100 {
				t.Errorf("got the sell %+v, want no warning and a gain of 100", sell)
			}
		})
	}
}

// newShortSellFixture has one share bought at 300 as lot 1, and a sell of 10 at 400 after a 1 → 10 split that is then
// deleted, with the recompute done: the sell is short by 9. It returns the ID of the sell.
func newShortSellFixture(t *testing.T, db testdbs.TargetDb, name string) (restoreFixture, uint) {
	t.Helper()
	f := newSplitFixture(t, db, name)
	sellID := f.add(t, f.sellOn(afterSplit, 10, 400))
	f.market.splits[f.instrument] = nil
	f.recompute(t.Context(), t)
	return f, sellID
}

// Deleting a sell that is short after a split gives the lot back as it was, without the shortfall.
func TestShortSell_Delete(t *testing.T) {
	for _, db := range testdbs.DBs() {
		t.Run(db.DbType(), func(t *testing.T) {
			ctx := t.Context()
			f, sellID := newShortSellFixture(t, db, "shortSellDelete")
			if err := f.store.DeleteTransaction(ctx, sellID); err != nil {
				t.Fatal(err)
			}
			wantLots := []lotRow{{1, f.inv, 0, splitBuyDay, splitBuyDay, 1, 1, 1, 300, 300, 0, LotOpen}}
			if diff := cmp.Diff(wantLots, lotRows(t, f), approx); diff != "" {
				t.Errorf("unexpected lots (-want +got):\n%s", diff)
			}
			if lot := f.tables(t).Lots[0]; lot.ClosedDate != nil {
				t.Errorf("got the closed date %v, want none", lot.ClosedDate)
			}
			if diff := cmp.Diff(positionOf{1, 300, 300, false}, positionRow(f.position(ctx, t, f.inv))); diff != "" {
				t.Errorf("unexpected position (-want +got):\n%s", diff)
			}
		})
	}
}

// Editing a sell that is short after a split to the shares that exist clears the shortfall; an edit that keeps too many
// shares is refused and changes nothing.
func TestShortSell_Edit(t *testing.T) {
	for _, db := range testdbs.DBs() {
		t.Run(db.DbType(), func(t *testing.T) {
			ctx := t.Context()
			f, sellID := newShortSellFixture(t, db, "shortSellEdit")

			before := f.tables(t)
			err := f.store.UpdateTransaction(ctx, StockSellUpdate{TotalAmount: ptr(500.0)}, sellID)
			var validation ValidationError
			if !errors.As(err, &validation) {
				t.Fatalf("got error %v, want a ValidationError", err)
			}
			if diff := cmp.Diff(before, f.tables(t)); diff != "" {
				t.Errorf("the refused edit changed the tables (-before +after):\n%s", diff)
			}

			if err := f.store.UpdateTransaction(ctx, StockSellUpdate{Quantity: ptr(1.0)}, sellID); err != nil {
				t.Fatal(err)
			}
			wantLots := []lotRow{{1, f.inv, 0, splitBuyDay, splitBuyDay, 0, 1, 1, 300, 0, 0, LotClosed}}
			if diff := cmp.Diff(wantLots, lotRows(t, f), approx); diff != "" {
				t.Errorf("unexpected lots (-want +got):\n%s", diff)
			}
			if diff := cmp.Diff([]disposalRow{{1, 1, 1, 100}}, disposalRows(t, f), approx); diff != "" {
				t.Errorf("unexpected disposals (-want +got):\n%s", diff)
			}
			if diff := cmp.Diff(positionOf{0, 0, 0, false}, positionRow(f.position(ctx, t, f.inv))); diff != "" {
				t.Errorf("unexpected position (-want +got):\n%s", diff)
			}
			if sell := txAs[StockSell](t, f.get(t, sellID)); sell.ShortAfterSplit || sell.RealizedGainLoss != 100 {
				t.Errorf("got the sell %+v, want no warning and a gain of 100", sell)
			}
		})
	}
}

// A reverse split (10 → 1) added before a sell makes the sell take 10 lot units for each share.
func TestRecomputeSplitUnits_ReverseSplit(t *testing.T) {
	for _, db := range testdbs.DBs() {
		t.Run(db.DbType(), func(t *testing.T) {
			ctx := t.Context()
			f := newRestoreFixture(t, db, "recomputeReverseSplit")
			buy := f.buy(f.inv, 20, 3000)
			buy.Date = splitBuyDay
			f.add(t, buy)
			sellID := f.add(t, f.sellOn(afterSplit, 1, 400))

			f.market.addSplit(f.instrument, splitDay, 10, 1)
			f.recompute(ctx, t)

			wantLots := []lotRow{{1, f.inv, 0, splitBuyDay, splitBuyDay, 10, 20, 20, 150, 1500, 0, LotPartial}}
			if diff := cmp.Diff(wantLots, lotRows(t, f), approx); diff != "" {
				t.Errorf("unexpected lots (-want +got):\n%s", diff)
			}
			if diff := cmp.Diff([]disposalRow{{1, 10, 1, -1100}}, disposalRows(t, f), approx); diff != "" {
				t.Errorf("unexpected disposals (-want +got):\n%s", diff)
			}
			if diff := cmp.Diff(positionOf{1, 1500, 1500, false}, positionRow(f.position(ctx, t, f.inv)), approx); diff != "" {
				t.Errorf("unexpected position (-want +got):\n%s", diff)
			}
			wantEntries := []entryOf{
				{f.cash, 400, stockCashInEntry},
				{f.cash, -1100, expenseEntry},
				{f.inv, -1500, stockSellEntry},
			}
			if diff := cmp.Diff(wantEntries, f.entriesOf(t, sellID)); diff != "" {
				t.Errorf("unexpected entries of the sell (-want +got):\n%s", diff)
			}
		})
	}
}

// A sell that took two lots takes a tenth of each after a 1 → 10 split is added before it.
func TestRecomputeSplitUnits_SellOfTwoLots(t *testing.T) {
	for _, db := range testdbs.DBs() {
		t.Run(db.DbType(), func(t *testing.T) {
			ctx := t.Context()
			f := newSplitFixture(t, db, "recomputeSellOfTwoLots")
			f.market.splits[f.instrument] = nil
			second := f.buy(f.inv, 1, 500)
			second.Date = splitBuyDay.AddDate(1, 0, 0)
			f.add(t, second)
			sellID := f.add(t, f.sellOn(afterSplit, 2, 80))

			f.market.addSplit(f.instrument, splitDay, 1, 10)
			f.recompute(ctx, t)

			wantLots := []lotRow{
				{1, f.inv, 0, splitBuyDay, splitBuyDay, 0.9, 1, 1, 300, 270, 0, LotPartial},
				{2, f.inv, 0, second.Date, second.Date, 0.9, 1, 1, 500, 450, 0, LotPartial},
			}
			if diff := cmp.Diff(wantLots, lotRows(t, f), approx); diff != "" {
				t.Errorf("unexpected lots (-want +got):\n%s", diff)
			}
			if diff := cmp.Diff([]disposalRow{{1, 0.1, 1, 10}, {2, 0.1, 1, -10}}, disposalRows(t, f), approx); diff != "" {
				t.Errorf("unexpected disposals (-want +got):\n%s", diff)
			}
			if diff := cmp.Diff(positionOf{18, 720, 40, false}, positionRow(f.position(ctx, t, f.inv)), approx); diff != "" {
				t.Errorf("unexpected position (-want +got):\n%s", diff)
			}
			wantEntries := []entryOf{{f.cash, 80, stockCashInEntry}, {f.inv, -80, stockSellEntry}}
			if diff := cmp.Diff(wantEntries, f.entriesOf(t, sellID)); diff != "" {
				t.Errorf("unexpected entries of the sell (-want +got):\n%s", diff)
			}
		})
	}
}

// A second run changes nothing.
func TestRecomputeSplitUnits_Idempotent(t *testing.T) {
	for _, db := range testdbs.DBs() {
		t.Run(db.DbType(), func(t *testing.T) {
			ctx := t.Context()
			f := newRestoreFixture(t, db, "recomputeIdempotent")
			buy := f.buy(f.inv, 10, 3000)
			buy.Date = splitBuyDay
			f.add(t, buy)
			move := f.move(f.inv, f.rsu, 4)
			move.Date = afterSplit
			f.add(t, move)
			f.add(t, f.sellOn(afterSplit, 5, 400))
			f.market.addSplit(f.instrument, splitDay, 1, 10)

			f.recompute(ctx, t)
			first := f.tables(t)
			f.recompute(ctx, t)
			if diff := cmp.Diff(first, f.tables(t), ignoreUpdatedAt); diff != "" {
				t.Errorf("the second run changed the tables (-first +second):\n%s", diff)
			}
		})
	}
}

// captureLog sends the default slog logger into a buffer until the end of the test.
func captureLog(t *testing.T) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, nil)))
	t.Cleanup(func() { slog.SetDefault(prev) })
	return &buf
}

// Without the source of a transfer-in lot, the lot units cannot be derived: the lots, the disposals and the entries stay
// as they are, and the run logs the lot. The positions still count today's shares of the lots, so that they match the
// adjusted prices.
func TestRecomputeSplitUnits_UnlinkedTransfer(t *testing.T) {
	for _, db := range testdbs.DBs() {
		t.Run(db.DbType(), func(t *testing.T) {
			ctx := t.Context()
			f := newRestoreFixture(t, db, "recomputeUnlinked")
			buy := f.buy(f.inv, 10, 3000)
			buy.Date = splitBuyDay
			f.add(t, buy)
			move := f.move(f.inv, f.rsu, 4)
			move.Date = afterSplit
			f.add(t, move)
			if err := f.store.db.WithContext(ctx).Model(&dbLot{}).Where("id = ?", 2).Update("source_lot_id", 0).Error; err != nil {
				t.Fatal(err)
			}
			f.market.addSplit(f.instrument, splitDay, 1, 10)
			before := f.tables(t)
			logs := captureLog(t)

			if err := f.store.RecomputeSplitUnits(ctx, f.instrument); err != nil {
				t.Fatal(err)
			}
			after := f.tables(t)
			before.Positions, after.Positions = nil, nil
			if diff := cmp.Diff(before, after); diff != "" {
				t.Errorf("the run changed the lots or the transactions (-before +after):\n%s", diff)
			}
			if diff := cmp.Diff(positionOf{60, 1800, 30, false}, positionRow(f.position(ctx, t, f.inv)), approx); diff != "" {
				t.Errorf("unexpected position of the source (-want +got):\n%s", diff)
			}
			if diff := cmp.Diff(positionOf{40, 1200, 30, false}, positionRow(f.position(ctx, t, f.rsu)), approx); diff != "" {
				t.Errorf("unexpected position of the target (-want +got):\n%s", diff)
			}
			if got := logs.String(); !strings.Contains(got, "no source lot") || !strings.Contains(got, "lot=2") {
				t.Errorf("got the log %q, want a warning for lot 2", got)
			}
		})
	}
}

// A delete that cannot settle an instrument with an unlinked transfer lot logs the lot.
func TestSettleInstrument_UnlinkedTransferLogs(t *testing.T) {
	for _, db := range testdbs.DBs() {
		t.Run(db.DbType(), func(t *testing.T) {
			ctx := t.Context()
			f := newSplitFixture(t, db, "settleUnlinked")
			move := f.move(f.inv, f.rsu, 4)
			move.Date = afterSplit
			f.add(t, move)
			sellID := f.add(t, f.sellOn(afterSplit, 2, 100))
			if err := f.store.db.WithContext(ctx).Model(&dbLot{}).Where("id = ?", 2).Update("source_lot_id", 0).Error; err != nil {
				t.Fatal(err)
			}
			logs := captureLog(t)

			if err := f.store.DeleteTransaction(ctx, sellID); err != nil {
				t.Fatal(err)
			}
			if got := logs.String(); !strings.Contains(got, "no source lot") || !strings.Contains(got, "lot=2") {
				t.Errorf("got the log %q, want a warning for lot 2", got)
			}
		})
	}
}

// A vest lot opens on the vest date, so a split before it does not change it; the source lot of the grant changes.
func TestRecomputeSplitUnits_Vest(t *testing.T) {
	for _, db := range testdbs.DBs() {
		t.Run(db.DbType(), func(t *testing.T) {
			ctx := t.Context()
			f := newRestoreFixture(t, db, "recomputeVest")
			grant := f.grant(f.rsu)
			grant.Date, grant.Quantity, grant.FairMarketValue = splitBuyDay, 10, 300
			f.add(t, grant)
			vest := f.vest(LotSelection{LotID: 1, Quantity: 4})
			vest.Date, vest.VestingPrice = afterSplit, 40
			f.add(t, vest)

			f.market.addSplit(f.instrument, splitDay, 1, 10)
			f.recompute(ctx, t)

			want := []lotRow{
				{1, f.rsu, 0, splitBuyDay, splitBuyDay, 9.6, 10, 10, 300, 2880, 0, LotPartial},
				{2, f.inv, 0, afterSplit, afterSplit, 4, 4, 4, 40, 160, 0, LotOpen},
			}
			if diff := cmp.Diff(want, lotRows(t, f), approx); diff != "" {
				t.Errorf("unexpected lots (-want +got):\n%s", diff)
			}
			if diff := cmp.Diff([]disposalRow{{1, 0.4, 4, 0}}, disposalRows(t, f), approx); diff != "" {
				t.Errorf("unexpected disposals (-want +got):\n%s", diff)
			}
			if diff := cmp.Diff(positionOf{96, 2880, 30, false}, positionRow(f.position(ctx, t, f.rsu)), approx); diff != "" {
				t.Errorf("unexpected position of the grant account (-want +got):\n%s", diff)
			}
		})
	}
}

// A position counts today's shares: one share bought at 300 before a 1 → 10 split is 10 shares at 30.
func TestPosition_TodayShares(t *testing.T) {
	for _, db := range testdbs.DBs() {
		t.Run(db.DbType(), func(t *testing.T) {
			ctx := t.Context()
			f := newSplitFixture(t, db, "positionTodayShares")
			if diff := cmp.Diff(positionOf{10, 300, 30, false}, positionRow(f.position(ctx, t, f.inv))); diff != "" {
				t.Errorf("unexpected position (-want +got):\n%s", diff)
			}
			// A sell of 5 new shares leaves 5.
			f.add(t, f.sellOn(afterSplit, 5, 200))
			if diff := cmp.Diff(positionOf{5, 150, 30, false}, positionRow(f.position(ctx, t, f.inv)), approx); diff != "" {
				t.Errorf("unexpected position after the sell (-want +got):\n%s", diff)
			}
		})
	}
}

// The shares of an account at a date are in today's shares, because the prices of the market data are too.
func TestPositionsAtDate_TodayShares(t *testing.T) {
	for _, db := range testdbs.DBs() {
		t.Run(db.DbType(), func(t *testing.T) {
			ctx := t.Context()
			f := newSplitFixture(t, db, "positionsAtDateTodayShares")
			for name, date := range map[string]time.Time{
				"before the split": splitDay.AddDate(0, 0, -1),
				"after the split":  afterSplit,
			} {
				t.Run(name, func(t *testing.T) {
					got, err := f.store.positionsAtDate(ctx, f.inv, date)
					if err != nil {
						t.Fatal(err)
					}
					if diff := cmp.Diff(map[uint]float64{f.instrument: 10}, got); diff != "" {
						t.Errorf("unexpected positions (-want +got):\n%s", diff)
					}
				})
			}
		})
	}
}

// With AsOf, the lots are in the shares of that date; without it, in lot units.
func TestListLots_AsOf(t *testing.T) {
	for _, db := range testdbs.DBs() {
		t.Run(db.DbType(), func(t *testing.T) {
			ctx := t.Context()
			f := newSplitFixture(t, db, "listLotsAsOf")
			before, after := splitDay.AddDate(0, 0, -1), afterSplit
			for name, tc := range map[string]struct {
				asOf                            *time.Time
				quantity, originalQty, perShare float64
			}{
				"without AsOf":     {nil, 1, 1, 300},
				"before the split": {&before, 1, 1, 300},
				"after the split":  {&after, 10, 10, 30},
			} {
				t.Run(name, func(t *testing.T) {
					lots, err := f.store.ListLots(ctx, ListLotsOpts{AccountID: f.inv, AsOf: tc.asOf})
					if err != nil {
						t.Fatal(err)
					}
					if len(lots) != 1 {
						t.Fatalf("got %d lots, want 1", len(lots))
					}
					got := lots[0]
					if got.Quantity != tc.quantity || got.OriginalQty != tc.originalQty || got.CostPerShare != tc.perShare || got.CostBasis != 300 {
						t.Errorf("got the lot %+v, want %v of %v at %v, cost 300", got, tc.quantity, tc.originalQty, tc.perShare)
					}
				})
			}
		})
	}
}

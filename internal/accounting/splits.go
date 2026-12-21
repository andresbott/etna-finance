package accounting

import (
	"cmp"
	"context"
	"fmt"
	"log/slog"
	"math"
	"slices"
	"time"

	"gorm.io/gorm"
)

// RecomputeSplitUnits derives the lot units of all lots and disposals of an instrument again, after its splits changed.
// The shares that were entered (EntryQty) do not change; the lot units, the realized gains, the entries of the sells and
// the positions follow them:
//  1. a lot gets OriginalQty = EntryQty / factor(OpenDate, EntryDate);
//  2. a disposal gets Quantity = EntryQty / factor(lot open date, disposal date);
//  3. the settle step, see settleInstrumentRows.
//
// A transfer-in lot without a source lot cannot be derived: then it logs the lot, leaves the lots, the disposals and the
// entries as they are, and only updates the positions of the instrument to today's shares of its lots, so that they
// match the prices, which follow the splits. The splits are loaded before the write transaction, so it reads no market
// data inside it.
func (store *Store) RecomputeSplitUnits(ctx context.Context, instrumentID uint) error {
	loaded, err := store.loadSplits(ctx, instrumentID)
	if err != nil {
		return err
	}
	splits := loaded[instrumentID]
	return store.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		return store.recomputeSplitUnits(ctx, tx, splits, instrumentID)
	})
}

// recomputeSplitUnits does the work of RecomputeSplitUnits in tx.
func (store *Store) recomputeSplitUnits(ctx context.Context, tx *gorm.DB, splits []Split, instrumentID uint) error {
	lotID, found, err := unlinkedTransferLot(ctx, tx, instrumentID)
	if err != nil {
		return err
	}
	rows, err := loadInstrumentRows(ctx, tx, instrumentID)
	if err != nil || len(rows.lots) == 0 {
		return err
	}
	if found {
		logUnlinkedLot(lotID, instrumentID, "the lot units are not derived again, only the positions are updated")
		return store.updateInstrumentPositions(ctx, tx, splits, instrumentID, rows.lots)
	}
	byID := make(map[uint]*dbLot, len(rows.lots))
	for i := range rows.lots {
		lot := &rows.lots[i]
		lot.OriginalQty = lot.EntryQty / splitFactorBetween(splits, lot.OpenDate, lot.EntryDate)
		byID[lot.ID] = lot
	}
	for i := range rows.disposals {
		d := &rows.disposals[i]
		d.Quantity = d.EntryQty / splitFactorBetween(splits, byID[d.LotID].OpenDate, d.Date)
	}
	costs := settleLots(rows)
	return store.saveSettled(ctx, tx, splits, instrumentID, rows, costs)
}

// settleInstrument runs the settle step for an instrument after a delete or an update of a stock transaction, in the
// same DB transaction, so that the lots, the gains and the positions are derived again from what remains. The give-back
// code of the delete does not know of ShortQty; this step does.
//
// It only runs for an instrument with splits or with a short lot. Without them nothing was converted, and the writers
// keep the lots exactly as before splits existed, rounding errors included, which the restore of a backup relies on.
//
// It leaves the rows as they are when they cannot be settled: a transfer-in lot without a source lot, which it logs, or
// a lot that would become short. A delete or update takes no shares, so a new shortfall means that the source links are
// wrong, for example after a migration that matched the wrong source lot.
func (store *Store) settleInstrument(ctx context.Context, tx *gorm.DB, splits []Split, instrumentID uint) error {
	rows, err := loadInstrumentRows(ctx, tx, instrumentID)
	if err != nil || len(rows.lots) == 0 {
		return err
	}
	shortBefore := make(map[uint]float64, len(rows.lots))
	anyShort := false
	for _, lot := range rows.lots {
		shortBefore[lot.ID] = lot.ShortQty
		anyShort = anyShort || lot.ShortQty > 0
	}
	if len(splits) == 0 && !anyShort {
		return nil
	}
	lotID, found, err := unlinkedTransferLot(ctx, tx, instrumentID)
	if err != nil {
		return err
	}
	if found {
		logUnlinkedLot(lotID, instrumentID, "the lots are not settled again")
		return nil
	}
	costs := settleLots(rows)
	for _, lot := range rows.lots {
		if lot.ShortQty > shortBefore[lot.ID]+LotQtyEpsilon {
			return nil
		}
	}
	return store.saveSettled(ctx, tx, splits, instrumentID, rows, costs)
}

// instrumentRows holds the lots of an instrument, their disposals, and which trades of the disposals are sells.
type instrumentRows struct {
	lots      []dbLot
	disposals []dbLotDisposal
	sells     map[uint]bool
}

// loadInstrumentRows loads the lots of an instrument with their disposals.
func loadInstrumentRows(ctx context.Context, tx *gorm.DB, instrumentID uint) (instrumentRows, error) {
	var rows instrumentRows
	if err := tx.WithContext(ctx).Where("instrument_id = ?", instrumentID).Order("id ASC").Find(&rows.lots).Error; err != nil {
		return rows, fmt.Errorf("failed to load the lots: %w", err)
	}
	if len(rows.lots) == 0 {
		return rows, nil
	}
	lotIDs := make([]uint, len(rows.lots))
	for i, lot := range rows.lots {
		lotIDs[i] = lot.ID
	}
	if err := tx.WithContext(ctx).Where("lot_id IN ?", lotIDs).Order("id ASC").Find(&rows.disposals).Error; err != nil {
		return rows, fmt.Errorf("failed to load the disposals: %w", err)
	}
	sells, err := sellTradeIDs(ctx, tx, rows.disposals)
	if err != nil {
		return rows, err
	}
	rows.sells = sells
	return rows, nil
}

// unlinkedTransferLot returns the first lot of a stock transfer of the instrument that has no source lot: without it,
// the lot units of the transfer cannot be derived, nor what the transfer took from its source. The lot of a vest opens
// on the vest date and needs none.
func unlinkedTransferLot(ctx context.Context, tx *gorm.DB, instrumentID uint) (uint, bool, error) {
	var unlinked []uint
	if err := tx.WithContext(ctx).Model(&dbLot{}).
		Joins("JOIN db_trades ON db_trades.id = db_lots.trade_id").
		Joins("JOIN db_transactions ON db_transactions.id = db_trades.transaction_id").
		Where("db_lots.instrument_id = ? AND db_lots.source_lot_id = 0 AND db_trades.trade_type = ? AND db_transactions.type = ?",
			instrumentID, TransferInTrade, StockTransferTransaction).
		Order("db_lots.id ASC").
		Limit(1).
		Pluck("db_lots.id", &unlinked).Error; err != nil {
		return 0, false, fmt.Errorf("failed to check the sources of the transfer lots: %w", err)
	}
	if len(unlinked) == 0 {
		return 0, false, nil
	}
	return unlinked[0], true, nil
}

// logUnlinkedLot warns that a transfer-in lot has no source lot, so that the lots of its instrument cannot be derived.
func logUnlinkedLot(lotID, instrumentID uint, consequence string) {
	slog.Warn("a transferred lot has no source lot, "+consequence,
		slog.Uint64("lot", uint64(lotID)), slog.Uint64("instrument", uint64(instrumentID)))
}

// sellTradeIDs returns which of the trades of the disposals are sells: the others are vests and forfeits.
func sellTradeIDs(ctx context.Context, tx *gorm.DB, disposals []dbLotDisposal) (map[uint]bool, error) {
	sells := map[uint]bool{}
	if len(disposals) == 0 {
		return sells, nil
	}
	tradeIDs := make([]uint, len(disposals))
	for i, d := range disposals {
		tradeIDs[i] = d.SellTradeID
	}
	var ids []uint
	if err := tx.WithContext(ctx).Model(&dbTrade{}).
		Where("id IN ? AND trade_type = ?", tradeIDs, SellTrade).
		Pluck("id", &ids).Error; err != nil {
		return nil, fmt.Errorf("failed to load the sell trades: %w", err)
	}
	for _, id := range ids {
		sells[id] = true
	}
	return sells, nil
}

// dustOf returns the quantity of a lot that is only a rounding error: the quantities of a lot are derived by divisions
// and added up, so the rest of a lot that was taken in full is rarely exactly 0.
func dustOf(originalQty float64) float64 {
	return max(FloatError, FloatError*math.Abs(originalQty))
}

// lotUse is a disposal of a lot, or a lot transferred from it, in lot units.
type lotUse struct {
	date     time.Time
	transfer bool // a lot transferred from the lot; disposals come first on the same date
	id       uint // of the disposal or of the transferred lot
	quantity float64
	disposal *dbLotDisposal // nil for a transfer
}

// settleLots is the settle step in memory. Each lot is taken by its disposals and the lots transferred from it, in date
// order. A disposal of a sell costs the shares that the lot still has, up to its quantity: the part beyond them carries
// no cost, and is the ShortQty of the lot. It sets the gains of the sell disposals, and the quantity, shortfall, status,
// closed date and cost basis of each lot, as the writers of the lots set them. It returns the cost of each sell trade.
func settleLots(rows instrumentRows) map[uint]float64 {
	uses := map[uint][]lotUse{}
	for i := range rows.disposals {
		d := &rows.disposals[i]
		uses[d.LotID] = append(uses[d.LotID], lotUse{date: d.Date, id: d.ID, quantity: d.Quantity, disposal: d})
	}
	for _, lot := range rows.lots {
		if lot.SourceLotID != 0 {
			uses[lot.SourceLotID] = append(uses[lot.SourceLotID], lotUse{date: lot.EntryDate, transfer: true, id: lot.ID, quantity: lot.OriginalQty})
		}
	}
	costs := map[uint]float64{}
	for i := range rows.lots {
		settleLot(&rows.lots[i], uses[rows.lots[i].ID], rows.sells, costs)
	}
	return costs
}

// settleLot settles one lot, see settleLots, and adds the cost of its sell disposals to costs.
func settleLot(lot *dbLot, uses []lotUse, sells map[uint]bool, costs map[uint]float64) {
	slices.SortFunc(uses, func(a, b lotUse) int {
		if c := a.date.Compare(b.date); c != 0 {
			return c
		}
		if a.transfer != b.transfer {
			if a.transfer {
				return 1
			}
			return -1
		}
		return cmp.Compare(a.id, b.id)
	})
	dust := dustOf(lot.OriginalQty)
	rest := lot.OriginalQty
	var last time.Time
	for _, u := range uses {
		if d := u.disposal; d != nil && sells[d.SellTradeID] {
			taken := u.quantity
			if taken > rest+dust {
				taken = max(rest, 0)
			}
			cost := roundMoney(taken * lot.CostPerShare)
			d.RealizedGL = roundMoney(d.Proceeds - cost)
			costs[d.SellTradeID] += cost
		}
		rest -= u.quantity
		if u.date.After(last) {
			last = u.date
		}
	}
	if math.Abs(rest) <= dust {
		rest = 0
	}
	lot.Quantity = max(rest, 0)
	lot.ShortQty = max(-rest, 0)
	switch {
	case lot.Quantity == 0:
		lot.Status = LotClosed
		if len(uses) == 0 {
			last = lot.EntryDate
		}
		lot.ClosedDate = &last
	case len(uses) == 0:
		lot.Status = LotOpen
		lot.ClosedDate = nil
	default:
		lot.Status = LotPartial
		lot.ClosedDate = nil
	}
	lot.CostBasis = roundMoney(lot.Quantity * lot.CostPerShare)
}

// saveSettled saves the settled disposals and lots, writes the entries of the sells whose cost changed, and updates the
// positions of every account with lots of the instrument.
func (store *Store) saveSettled(ctx context.Context, tx *gorm.DB, splits []Split, instrumentID uint, rows instrumentRows, costs map[uint]float64) error {
	for i := range rows.disposals {
		if err := tx.WithContext(ctx).Save(&rows.disposals[i]).Error; err != nil {
			return fmt.Errorf("failed to update disposal %d: %w", rows.disposals[i].ID, err)
		}
	}
	for i := range rows.lots {
		if err := tx.WithContext(ctx).Save(&rows.lots[i]).Error; err != nil {
			return fmt.Errorf("failed to update lot %d: %w", rows.lots[i].ID, err)
		}
	}
	tradeIDs := make([]uint, 0, len(costs))
	for id := range costs {
		tradeIDs = append(tradeIDs, id)
	}
	slices.Sort(tradeIDs)
	for _, id := range tradeIDs {
		if err := rewriteSellCost(ctx, tx, id, roundMoney(costs[id])); err != nil {
			return err
		}
	}
	return store.updateInstrumentPositions(ctx, tx, splits, instrumentID, rows.lots)
}

// rewriteSellCost writes the entries of the sell of a trade again with a new cost, as writeStockSell builds them, unless
// the stored cost is the same. The fees are the gross proceeds minus the cash that the sell brought in.
func rewriteSellCost(ctx context.Context, tx *gorm.DB, tradeID uint, costBasis float64) error {
	var trade dbTrade
	if err := tx.WithContext(ctx).Where("id = ?", tradeID).First(&trade).Error; err != nil {
		return fmt.Errorf("failed to load sell trade %d: %w", tradeID, err)
	}
	var stored dbTransaction
	if err := tx.WithContext(ctx).Preload("Entries").Preload("Trades").Where("id = ?", trade.TransactionID).First(&stored).Error; err != nil {
		return fmt.Errorf("failed to load the transaction of sell trade %d: %w", tradeID, err)
	}
	read, err := stockSellFromDb(stored)
	if err != nil {
		return err
	}
	sell, ok := read.(StockSell)
	if !ok {
		return fmt.Errorf("transaction %d of sell trade %d is not a stock sell", stored.ID, tradeID)
	}
	storedCost := 0.0
	for _, e := range stored.Entries {
		switch e.EntryType {
		case stockSellEntry:
			storedCost = -e.Amount
		case stockCashInEntry:
			sell.Fees = roundMoney(sell.TotalAmount - e.Amount)
		default:
			// the gain, loss and fee entries follow from the cost and the fees
		}
	}
	if roundMoney(storedCost) == costBasis {
		return nil
	}

	if err := tx.WithContext(ctx).Where("transaction_id = ?", stored.ID).Delete(&dbEntry{}).Error; err != nil {
		return fmt.Errorf("failed to delete the entries of transaction %d: %w", stored.ID, err)
	}
	entries := sellEntries(sell, sell.Fees, costBasis)
	for i := range entries {
		entries[i].TransactionID = stored.ID
	}
	if err := tx.WithContext(ctx).Create(&entries).Error; err != nil {
		return fmt.Errorf("failed to write the entries of transaction %d: %w", stored.ID, err)
	}
	return nil
}

// updateInstrumentPositions updates the positions of every account that has lots of the instrument.
func (store *Store) updateInstrumentPositions(ctx context.Context, tx *gorm.DB, splits []Split, instrumentID uint, lots []dbLot) error {
	var accountIDs []uint
	for _, lot := range lots {
		if !slices.Contains(accountIDs, lot.AccountID) {
			accountIDs = append(accountIDs, lot.AccountID)
		}
	}
	for _, accountID := range accountIDs {
		if err := store.updatePosition(ctx, tx, splits, accountID, instrumentID); err != nil {
			return err
		}
	}
	return nil
}

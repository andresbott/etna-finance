package accounting

import (
	"context"
	"errors"
	"fmt"
	"math"
	"slices"
	"time"
)

// RestoreTransaction stores a transaction of a backup as it was, and returns its new ID. It does not apply the
// checks for new entries, because later changes are allowed to break them: an account gets another type or
// currency, a category is deleted, or the fees of a sell reach its total amount. A deleted account or instrument
// needs the ID of a placeholder, see CreateDeletedAccount.
//
// It takes the shares of a stock transaction from the used lots, see ListShareSources. For shares that these lack, it
// takes the oldest lots, like CreateTransaction. The cost always comes from the stored lots, and it calculates the gain
// of a sell again. The date of the lots does not matter. It returns a ValidationError if there are not enough shares.
func (store *Store) RestoreTransaction(ctx context.Context, input Transaction, used []UsedLot) (uint, error) {
	switch item := input.(type) {
	case Income:
		return store.restoreEntries(ctx, incomeToDb(item))
	case Expense:
		return store.restoreEntries(ctx, expenseToDb(item))
	case Transfer:
		return store.restoreEntries(ctx, transferToDb(item))
	case BalanceStatus:
		return store.restoreEntries(ctx, balanceStatusToDb(item))
	case Revaluation:
		return store.restoreEntries(ctx, revaluationToDb(item))
	case StockBuy:
		return store.restoreStockBuy(ctx, item)
	case StockSell:
		return store.restoreStockSell(ctx, item, used)
	case StockGrant:
		return store.restoreStockGrant(ctx, item)
	case StockTransfer:
		return store.restoreStockTransfer(ctx, item, used)
	case StockVest:
		return store.restoreStockVest(ctx, item, used)
	case StockForfeit:
		return store.restoreStockForfeit(ctx, item, used)
	default:
		return 0, errors.New("invalid transaction type")
	}
}

func (store *Store) restoreEntries(ctx context.Context, tx dbTransaction) (uint, error) {
	for _, entry := range tx.Entries {
		if entry.AccountID == 0 {
			return 0, ValidationError("account id is required")
		}
	}
	if err := store.db.WithContext(ctx).Create(&tx).Error; err != nil {
		return 0, err
	}
	return tx.ID, nil
}

// checkRestoredStock refuses what no change of the data can cause.
func checkRestoredStock(quantity float64, instrumentID uint, accountIDs ...uint) error {
	if quantity <= 0 {
		return ValidationError("quantity must be positive")
	}
	return checkRestoredIDs(instrumentID, accountIDs...)
}

// checkRestoredRelease is checkRestoredStock for a vest or forfeit: an edit of its lots can leave it with 0 shares.
func checkRestoredRelease(quantity float64, instrumentID uint, accountIDs ...uint) error {
	if quantity < 0 {
		return ValidationError("quantity must not be negative")
	}
	return checkRestoredIDs(instrumentID, accountIDs...)
}

func checkRestoredIDs(instrumentID uint, accountIDs ...uint) error {
	if instrumentID == 0 {
		return ValidationError("instrument id is required")
	}
	if slices.Contains(accountIDs, 0) {
		return ValidationError("account id is required")
	}
	return nil
}

func (store *Store) restoreStockBuy(ctx context.Context, item StockBuy) (uint, error) {
	if err := checkRestoredStock(item.Quantity, item.InstrumentID, item.InvestmentAccountID, item.CashAccountID); err != nil {
		return 0, err
	}
	currency, err := store.tradeCurrency(ctx, item.InstrumentID)
	if err != nil {
		return 0, err
	}
	return store.writeStockBuy(ctx, item, currency)
}

func (store *Store) restoreStockSell(ctx context.Context, item StockSell, used []UsedLot) (uint, error) {
	if err := checkRestoredStock(item.Quantity, item.InstrumentID, item.InvestmentAccountID, item.CashAccountID); err != nil {
		return 0, err
	}
	lots, _, err := store.selectLots(ctx, item.InvestmentAccountID, item.InstrumentID, item.Quantity, used, true, item.Date)
	if err != nil {
		return 0, err
	}
	item.LotSelections = lots
	if len(lots) == 0 {
		item.LotSelections = []LotSelection{{}} // takes no shares, while no selection would look for some
	}
	currency, err := store.tradeCurrency(ctx, item.InstrumentID)
	if err != nil {
		return 0, err
	}
	noCheck := func(dbTransaction) error { return nil }
	id, err := store.writeStockSell(ctx, item, currency, LotTolerance, noCheck)
	if err != nil {
		return 0, err
	}
	return id, store.closeEmptyLots(ctx, item.InstrumentID, item.Date, item.InvestmentAccountID)
}

func (store *Store) restoreStockGrant(ctx context.Context, item StockGrant) (uint, error) {
	if err := checkRestoredStock(item.Quantity, item.InstrumentID, item.AccountID); err != nil {
		return 0, err
	}
	currency, err := store.tradeCurrency(ctx, item.InstrumentID)
	if err != nil {
		return 0, err
	}
	return store.writeStockGrant(ctx, item, currency)
}

func (store *Store) restoreStockTransfer(ctx context.Context, item StockTransfer, used []UsedLot) (uint, error) {
	if err := checkRestoredStock(item.Quantity, item.InstrumentID, item.SourceAccountID, item.TargetAccountID); err != nil {
		return 0, err
	}
	lots, available, err := store.selectLots(ctx, item.SourceAccountID, item.InstrumentID, item.Quantity, used, false, item.Date)
	if err != nil {
		return 0, err
	}
	id, err := store.writeStockTransfer(ctx, item, math.Min(item.Quantity, available), lots)
	if err != nil {
		return 0, err
	}
	return id, store.closeEmptyLots(ctx, item.InstrumentID, item.Date, item.SourceAccountID, item.TargetAccountID)
}

func (store *Store) restoreStockVest(ctx context.Context, item StockVest, used []UsedLot) (uint, error) {
	if err := checkRestoredRelease(item.Quantity, item.InstrumentID, item.SourceAccountID, item.TargetAccountID); err != nil {
		return 0, err
	}
	var err error
	item.LotSelections, _, err = store.selectLots(ctx, item.SourceAccountID, item.InstrumentID, item.Quantity, used, false, item.Date)
	if err != nil {
		return 0, err
	}
	id, err := store.writeStockVest(ctx, item, LotTolerance)
	if err != nil {
		return 0, err
	}
	return id, store.closeEmptyLots(ctx, item.InstrumentID, item.Date, item.SourceAccountID, item.TargetAccountID)
}

func (store *Store) restoreStockForfeit(ctx context.Context, item StockForfeit, used []UsedLot) (uint, error) {
	if err := checkRestoredRelease(item.Quantity, item.InstrumentID, item.AccountID); err != nil {
		return 0, err
	}
	var err error
	item.LotSelections, _, err = store.selectLots(ctx, item.AccountID, item.InstrumentID, item.Quantity, used, false, item.Date)
	if err != nil {
		return 0, err
	}
	id, err := store.writeStockForfeit(ctx, item, LotTolerance)
	if err != nil {
		return 0, err
	}
	return id, store.closeEmptyLots(ctx, item.InstrumentID, item.Date, item.AccountID)
}

// UsedLot is a part of a lot that a transaction took its shares from. It has no ID, because a restore creates new lots.
// Lots with the same date and cost are equal.
type UsedLot struct {
	OpenDate     time.Time
	CostPerShare float64
	Quantity     float64
}

// IsFrom reports whether a lot with this date and cost is the used one.
func (u UsedLot) IsFrom(openDate time.Time, costPerShare float64) bool {
	return u.OpenDate.Equal(openDate) && math.Abs(u.CostPerShare-costPerShare) <= FloatError*math.Abs(costPerShare)
}

// ShareSource tells how a stock transaction got its shares, so that a restore can repeat it.
type ShareSource struct {
	// Order is the position of the transaction in the order in which they took or brought shares. Each edit of a
	// transaction takes its shares again, so it moves the transaction to the end.
	Order uint
	// Lots are the lots that the shares came from, with the quantities in the shares of the date of the transaction, as
	// it took them. There are none for a buy or grant. Shares of a lot that does not exist any more can be missing,
	// because the buy was edited or deleted later.
	Lots []UsedLot
}

// ListShareSources returns the sources of all stock transactions by transaction ID.
func (store *Store) ListShareSources(ctx context.Context) (map[uint]ShareSource, error) {
	var trades []dbTrade
	var lots []dbLot
	var disposals []dbLotDisposal
	for _, target := range []any{&trades, &lots, &disposals} {
		if err := store.db.WithContext(ctx).Order("id ASC").Find(target).Error; err != nil {
			return nil, err
		}
	}
	var transferIDs []uint
	if err := store.db.WithContext(ctx).Model(&dbTransaction{}).Where("type = ?", StockTransferTransaction).Pluck("id", &transferIDs).Error; err != nil {
		return nil, err
	}
	isTransfer := map[uint]bool{}
	for _, id := range transferIDs {
		isTransfer[id] = true
	}

	lotsByID := map[uint]dbLot{}
	newLots := map[uint][]UsedLot{} // by the ID of the trade that created them
	for _, lot := range lots {
		lotsByID[lot.ID] = lot
		newLots[lot.TradeID] = append(newLots[lot.TradeID], UsedLot{lot.OpenDate, lot.CostPerShare, lot.EntryQty})
	}
	usedLots := map[uint][]UsedLot{} // by the ID of the trade that took the shares
	for _, d := range disposals {
		if lot, ok := lotsByID[d.LotID]; ok {
			usedLots[d.SellTradeID] = append(usedLots[d.SellTradeID], UsedLot{lot.OpenDate, lot.CostPerShare, d.EntryQty})
		}
	}

	sources := map[uint]ShareSource{}
	for _, trade := range trades {
		source := sources[trade.TransactionID]
		source.Order = trade.ID // the highest one, because the trades are sorted
		source.Lots = append(source.Lots, usedLots[trade.ID]...)
		if trade.TradeType == TransferInTrade && isTransfer[trade.TransactionID] {
			// A transfer has no disposals, but its new lots have the date and the cost of the old ones
			source.Lots = newLots[trade.ID]
		}
		sources[trade.TransactionID] = source
	}
	return sources, nil
}

// FloatError is larger than any error of adding up share quantities, and smaller than any real quantity.
const FloatError = 1e-9

// LotTolerance is how far the quantities of a restored transaction and its lots can be apart. etna accepts LotQtyEpsilon
// for a new entry, and the restore accepts the rounding errors of a difference of exactly that too.
const LotTolerance = LotQtyEpsilon + FloatError

// LotShares are the shares that a transaction takes from a lot. They can be up to LotTolerance more than the lot has.
type LotShares struct {
	Lot      int // the index of the lot
	Quantity float64
}

// TakeShares selects the shares of a transaction of a backup from the lots of a position, the oldest one first. It takes
// them from the used lots, and the shares that these lack from the oldest lots, like CreateTransaction. It returns false
// if there are not enough shares.
//
// The backup and the restore both use it, so they agree on what can be restored. It accepts all that etna accepts: each
// used lot can have up to LotQtyEpsilon less than the transaction took from it, and the sum of the lots of a sell can
// differ from its quantity by as much. A quantity that is only a rounding error needs no shares: etna stores it when a
// transaction takes the rest of a lot that is empty but for that error.
func TakeShares(lots []UsedLot, quantity float64, used []UsedLot, isSell bool) ([]LotShares, bool) {
	s := shareSelection{lots: slices.Clone(lots), remaining: quantity}
	for _, u := range used {
		s.takeUsed(u)
	}
	if len(s.taken) > 0 && s.remaining <= LotTolerance {
		return s.taken, true
	}
	ok := s.takeOldest(isSell)
	return s.taken, ok
}

type shareSelection struct {
	lots      []UsedLot // with the shares that are left
	remaining float64   // the shares that the transaction still needs
	taken     []LotShares
}

func (s *shareSelection) take(lot int, quantity float64) {
	s.taken = append(s.taken, LotShares{lot, quantity})
	s.lots[lot].Quantity = max(0, s.lots[lot].Quantity-quantity)
	s.remaining -= quantity
}

// emptied reports whether this transaction took all shares of a lot. The store closes such a lot at once, so the
// transaction can take nothing more from it.
func (s *shareSelection) emptied(lot int) bool {
	return s.lots[lot].Quantity <= 0 && slices.ContainsFunc(s.taken, func(t LotShares) bool { return t.Lot == lot })
}

// takeUsed takes the shares of a used lot, as far as its equal lots have them. It prefers one lot for all of them: first
// a lot that has exactly these shares, then one that has more, and then one that has a little less.
func (s *shareSelection) takeUsed(u UsedLot) {
	// The used lots of a sell can have a little more than its quantity, for example when it closed a lot
	left := min(u.Quantity, s.remaining+LotTolerance)
	if left <= 0 {
		return
	}
	for _, spare := range []struct{ from, to float64 }{{-FloatError, FloatError}, {0, math.Inf(1)}, {-LotTolerance, 0}} {
		i := slices.IndexFunc(s.lots, func(lot UsedLot) bool {
			rest := lot.Quantity - left
			return lot.Quantity > 0 && rest >= spare.from && rest <= spare.to && u.IsFrom(lot.OpenDate, lot.CostPerShare)
		})
		if i >= 0 {
			s.take(i, left)
			return
		}
	}
	for i, lot := range s.lots {
		if !u.IsFrom(lot.OpenDate, lot.CostPerShare) || s.emptied(i) {
			continue
		}
		// In etna, a lot of 0 shares can still have had a rounding error
		if left <= lot.Quantity+LotTolerance {
			s.take(i, left)
			return
		}
		if lot.Quantity > 0 {
			left -= lot.Quantity
			s.take(i, lot.Quantity)
		}
	}
}

// takeOldest takes the remaining shares from the oldest lots. It returns false if there are not enough.
func (s *shareSelection) takeOldest(isSell bool) bool {
	available := 0.0
	for _, lot := range s.lots {
		available += lot.Quantity
	}
	excess := s.remaining - available
	if s.remaining > FloatError && (available <= 0 || excess > LotTolerance) {
		return false
	}
	small := 0.0 // a sell does not take the shares of a lot that has no more, see allocateLotsForSell
	if isSell && excess <= FloatError {
		small = LotQtyEpsilon
	}
	for i, lot := range s.lots {
		if s.remaining <= small {
			return true
		}
		quantity := min(lot.Quantity, s.remaining)
		if quantity <= small {
			s.remaining -= max(0, quantity)
			continue
		}
		s.take(i, quantity)
	}
	if excess > 0 && len(s.taken) > 0 {
		s.taken[len(s.taken)-1].Quantity += excess
	}
	return true
}

// closeEmptyLots closes the lots of an instrument that have a rounding error instead of shares. The restored lots can
// have other rounding errors than the original ones, so a transaction that took a whole lot can leave such a remainder.
func (store *Store) closeEmptyLots(ctx context.Context, instrumentID uint, date time.Time, accountIDs ...uint) error {
	splits, err := store.loadSplits(ctx, instrumentID)
	if err != nil {
		return err
	}
	for _, accountID := range accountIDs {
		result := store.db.WithContext(ctx).Model(&dbLot{}).
			// the dust rule of dustOf, in SQL: original_qty is never negative
			Where("account_id = ? AND instrument_id = ? AND quantity > 0 AND (quantity <= ? OR quantity <= original_qty * ?)",
				accountID, instrumentID, FloatError, FloatError).
			Updates(map[string]any{"quantity": 0, "cost_basis": 0, "status": LotClosed, "closed_date": date})
		if result.Error != nil {
			return fmt.Errorf("failed to close the empty lots: %w", result.Error)
		}
		if result.RowsAffected == 0 {
			continue
		}
		if err := store.updatePosition(ctx, store.db, splits[instrumentID], accountID, instrumentID); err != nil {
			return err
		}
	}
	return nil
}

// reopenLot undoes closeEmptyLots for a lot that a transaction takes a rounding error from, or up to LotQtyEpsilon more.
// etna never takes shares from a closed lot, so there the lot still had the error. The transaction then closes it again.
func (store *Store) reopenLot(ctx context.Context, id uint, quantity float64) error {
	err := store.db.WithContext(ctx).Model(&dbLot{}).Where("id = ?", id).
		Updates(map[string]any{"quantity": quantity, "status": LotPartial, "closed_date": nil}).Error
	if err != nil {
		return fmt.Errorf("failed to reopen lot %d: %w", id, err)
	}
	return nil
}

// selectLots selects the shares of a transaction from the lots of a position, see TakeShares. The quantities, those of
// the used lots and the selections are in the shares of the date of the transaction; the lots keep their stored date and
// cost, so that the used lots find them. It also returns how many shares the position has on that date.
func (store *Store) selectLots(ctx context.Context, accountID, instrumentID uint, quantity float64, used []UsedLot, isSell bool, date time.Time) ([]LotSelection, float64, error) {
	splits, err := store.loadSplits(ctx, instrumentID)
	if err != nil {
		return nil, 0, err
	}
	lots, err := store.ListLots(ctx, ListLotsOpts{AccountID: accountID, InstrumentID: instrumentID})
	if err != nil {
		return nil, 0, err
	}
	held := make([]UsedLot, len(lots))
	factors := make([]float64, len(lots))
	for i, lot := range lots {
		factors[i] = splitFactorBetween(splits[instrumentID], lot.OpenDate, date)
		held[i] = UsedLot{lot.OpenDate, lot.CostPerShare, lot.Quantity * factors[i]} // 0 shares for a closed lot
	}
	taken, ok := TakeShares(held, quantity, used, isSell)
	var selections []LotSelection
	for _, shares := range taken {
		lot := lots[shares.Lot]
		if ok && lot.Status == LotClosed {
			held[shares.Lot].Quantity = min(shares.Quantity, FloatError)
			if err := store.reopenLot(ctx, lot.ID, held[shares.Lot].Quantity/factors[shares.Lot]); err != nil {
				return nil, 0, err
			}
		}
		selections = append(selections, LotSelection{LotID: lot.ID, Quantity: shares.Quantity})
	}
	available := 0.0
	for _, lot := range held {
		available += lot.Quantity
	}
	if !ok {
		return nil, 0, ValidationError(fmt.Sprintf("not enough lots: need %g more shares", quantity-available))
	}
	return selections, available, nil
}

// tradeCurrency returns the currency of an instrument, or no currency for a deleted one.
func (store *Store) tradeCurrency(ctx context.Context, instrumentID uint) (string, error) {
	instrument, err := store.GetInstrument(ctx, instrumentID)
	if errors.Is(err, ErrInstrumentNotFound) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	return instrument.Currency.String(), nil
}

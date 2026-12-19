package accounting

import (
	"context"
	"errors"
	"fmt"
	"math"
	"slices"
	"time"

	"github.com/andresbott/etna/internal/marketdata"
)

// RestoreTransaction stores a transaction of a backup as it was, and returns its new ID. It does not apply the
// checks for new entries, because later changes are allowed to break them: an account gets another type or
// currency, a category is deleted, or the fees of a sell reach its total amount. A deleted account or instrument
// needs the ID of a placeholder, see CreateDeletedAccount.
//
// It takes the shares of a stock transaction from the used lots, see ListShareSources. For shares that these lack, it
// takes the oldest lots, like CreateTransaction. The cost always comes from the stored lots, and it calculates the gain
// of a sell again. The date of the lots does not matter. It returns an ErrValidation if there are not enough shares.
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
			return 0, ErrValidation("account id is required")
		}
	}
	if err := store.db.WithContext(ctx).Create(&tx).Error; err != nil {
		return 0, err
	}
	return tx.Id, nil
}

// checkRestoredStock refuses what no change of the data can cause.
func checkRestoredStock(quantity float64, instrumentID uint, accountIDs ...uint) error {
	if quantity <= 0 {
		return ErrValidation("quantity must be positive")
	}
	return checkRestoredIDs(instrumentID, accountIDs...)
}

// checkRestoredRelease is checkRestoredStock for a vest or forfeit: an edit of its lots can leave it with 0 shares.
func checkRestoredRelease(quantity float64, instrumentID uint, accountIDs ...uint) error {
	if quantity < 0 {
		return ErrValidation("quantity must not be negative")
	}
	return checkRestoredIDs(instrumentID, accountIDs...)
}

func checkRestoredIDs(instrumentID uint, accountIDs ...uint) error {
	if instrumentID == 0 {
		return ErrValidation("instrument id is required")
	}
	for _, id := range accountIDs {
		if id == 0 {
			return ErrValidation("account id is required")
		}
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
	lots, available, err := store.selectLots(ctx, item.InvestmentAccountID, item.InstrumentID, item.Quantity, used)
	if err != nil {
		return 0, err
	}
	if len(used) > 0 || item.Quantity > available {
		item.LotSelections = lots // only a manual selection can take more than a lot has
		if len(lots) == 0 {
			item.LotSelections = []LotSelection{{}} // takes no shares, while no selection would look for some
		}
	}
	currency, err := store.tradeCurrency(ctx, item.InstrumentID)
	if err != nil {
		return 0, err
	}
	noCheck := func(dbTransaction) error { return nil }
	id, err := store.writeStockSell(ctx, item, currency, noCheck)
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
	lots, available, err := store.selectLots(ctx, item.SourceAccountID, item.InstrumentID, item.Quantity, used)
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
	item.LotSelections, _, err = store.selectLots(ctx, item.SourceAccountID, item.InstrumentID, item.Quantity, used)
	if err != nil {
		return 0, err
	}
	id, err := store.writeStockVest(ctx, item)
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
	item.LotSelections, _, err = store.selectLots(ctx, item.AccountID, item.InstrumentID, item.Quantity, used)
	if err != nil {
		return 0, err
	}
	id, err := store.writeStockForfeit(ctx, item)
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
	return u.OpenDate.Equal(openDate) && math.Abs(u.CostPerShare-costPerShare) <= floatError*math.Abs(costPerShare)
}

// ShareSource tells how a stock transaction got its shares, so that a restore can repeat it.
type ShareSource struct {
	// Order is the position of the transaction in the order in which they took or brought shares. Each edit of a
	// transaction takes its shares again, so it moves the transaction to the end.
	Order uint
	// Lots are the lots that the shares came from. There are none for a buy or grant. Shares of a lot that does not
	// exist any more can be missing, because the buy was edited or deleted later.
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
		lotsByID[lot.Id] = lot
		newLots[lot.TradeID] = append(newLots[lot.TradeID], UsedLot{lot.OpenDate, lot.CostPerShare, lot.OriginalQty})
	}
	usedLots := map[uint][]UsedLot{} // by the ID of the trade that took the shares
	for _, d := range disposals {
		if lot, ok := lotsByID[d.LotID]; ok {
			usedLots[d.SellTradeID] = append(usedLots[d.SellTradeID], UsedLot{lot.OpenDate, lot.CostPerShare, d.Quantity})
		}
	}

	sources := map[uint]ShareSource{}
	for _, trade := range trades {
		source := sources[trade.TransactionID]
		source.Order = trade.Id // the highest one, because the trades are sorted
		source.Lots = append(source.Lots, usedLots[trade.Id]...)
		if trade.TradeType == TransferInTrade && isTransfer[trade.TransactionID] {
			// A transfer has no disposals, but its new lots have the date and the cost of the old ones
			source.Lots = newLots[trade.Id]
		}
		sources[trade.TransactionID] = source
	}
	return sources, nil
}

// floatError is larger than any error of adding up share quantities, and smaller than any real quantity.
const floatError = 1e-9

// lotTolerance accepts a difference of exactly LotQtyEpsilon too, whatever the rounding errors are.
const lotTolerance = LotQtyEpsilon + floatError

// EnoughShares reports whether a restored transaction finds its shares in a position. A quantity that is larger by at
// most LotQtyEpsilon is accepted, as for a manual selection of lots. A rounding error instead of a quantity needs no
// shares at all: etna stores it when a transaction takes the rest of a lot that is empty but for that error.
func EnoughShares(quantity, available float64) bool {
	return quantity <= floatError || available > 0 && quantity <= available+lotTolerance
}

// closeEmptyLots closes the lots of an instrument that have a rounding error instead of shares. The restored lots can
// have other rounding errors than the original ones, so a transaction that took a whole lot can leave such a remainder.
func (store *Store) closeEmptyLots(ctx context.Context, instrumentID uint, date time.Time, accountIDs ...uint) error {
	for _, accountID := range accountIDs {
		result := store.db.WithContext(ctx).Model(&dbLot{}).
			Where("account_id = ? AND instrument_id = ? AND quantity > 0 AND quantity <= ?", accountID, instrumentID, floatError).
			Updates(map[string]any{"quantity": 0, "cost_basis": 0, "status": LotClosed, "closed_date": date})
		if result.Error != nil {
			return fmt.Errorf("failed to close the empty lots: %w", result.Error)
		}
		if result.RowsAffected == 0 {
			continue
		}
		if err := store.updatePosition(ctx, store.db, accountID, instrumentID); err != nil {
			return err
		}
	}
	return nil
}

// reopenEmptyLots undoes closeEmptyLots for the lots that a transaction takes a rounding error from. etna never takes
// shares from a closed lot, so there the lot still had the remainder. A sell can take up to LotQtyEpsilon more than that.
// The transaction then closes the lot again.
func (store *Store) reopenEmptyLots(ctx context.Context, lots []Lot, used []UsedLot) error {
	for _, u := range used {
		isUsed := func(lot Lot) bool { return u.IsFrom(lot.OpenDate, lot.CostPerShare) }
		hasShares := func(lot Lot) bool { return isUsed(lot) && lot.Status != LotClosed }
		i := slices.IndexFunc(lots, isUsed)
		if i < 0 || u.Quantity > lotTolerance || slices.ContainsFunc(lots, hasShares) {
			continue
		}
		closed := &lots[i]
		closed.Quantity, closed.Status = min(u.Quantity, floatError), LotPartial
		err := store.db.WithContext(ctx).Model(&dbLot{}).Where("id = ?", closed.Id).
			Updates(map[string]any{"quantity": closed.Quantity, "status": closed.Status, "closed_date": nil}).Error
		if err != nil {
			return fmt.Errorf("failed to reopen lot %d: %w", closed.Id, err)
		}
	}
	return nil
}

// selectLots selects the shares of a transaction from the lots of a position: first from the used lots, and then from
// the oldest lots for the shares that the used ones do not have. It also returns how many shares the position has.
// If the quantity or a used lot is a little larger, see EnoughShares, a lot gives more than it has.
func (store *Store) selectLots(ctx context.Context, accountID, instrumentID uint, quantity float64, used []UsedLot) ([]LotSelection, float64, error) {
	lots, err := store.ListLots(ctx, ListLotsOpts{AccountID: accountID, InstrumentID: instrumentID})
	if err != nil {
		return nil, 0, err
	}
	if err := store.reopenEmptyLots(ctx, lots, used); err != nil {
		return nil, 0, err
	}
	available := 0.0
	for _, lot := range lots {
		available += lot.Quantity // 0 for a closed lot
	}
	if !EnoughShares(quantity, available) {
		return nil, 0, ErrValidation(fmt.Sprintf("not enough lots: need %g more shares", quantity-available))
	}

	var selections []LotSelection
	remaining := quantity
	take := func(lot *Lot, limit float64) (taken float64) {
		taken = min(lot.Quantity, limit)
		if taken <= 0 {
			return 0
		}
		selections = append(selections, LotSelection{LotID: lot.Id, Quantity: taken})
		lot.Quantity -= taken
		remaining -= taken
		return taken
	}
	for _, u := range used {
		// The used lots of a sell can have a little more than its quantity, for example when it closed a lot
		left := min(u.Quantity, remaining+lotTolerance)
		for i := range lots {
			lot := &lots[i]
			if !u.IsFrom(lot.OpenDate, lot.CostPerShare) {
				continue
			}
			wanted := left
			left -= take(lot, left)
			if left < wanted && left <= lotTolerance {
				selections[len(selections)-1].Quantity = wanted // also the little that the sell took more than the lot had
				remaining -= left
				break
			}
		}
	}
	// A sell leaves a remainder of at most LotQtyEpsilon in its lot, so the used lots can have a little less
	if len(selections) == 0 || remaining > lotTolerance {
		for i := range lots {
			if remaining <= 0 {
				break
			}
			limit := remaining
			if lots[i].Quantity-remaining < floatError {
				limit = lots[i].Quantity // close the lot, as the original selection of the whole lot did
			}
			take(&lots[i], limit)
		}
	}
	if len(used) == 0 && quantity > available && len(selections) > 0 {
		selections[len(selections)-1].Quantity += quantity - available
	}
	return selections, available, nil
}

// tradeCurrency returns the currency of an instrument, or no currency for a deleted one.
func (store *Store) tradeCurrency(ctx context.Context, instrumentID uint) (string, error) {
	instrument, err := store.GetInstrument(ctx, instrumentID)
	if errors.Is(err, marketdata.ErrInstrumentNotFound) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	return instrument.Currency.String(), nil
}

package accounting

import (
	"context"
	"errors"
	"fmt"
	"math"

	"github.com/andresbott/etna/internal/marketdata"
)

// RestoreTransaction stores a transaction of a backup as it was, and returns its new ID. It does not apply the
// checks for new entries, because later changes are allowed to break them: an account gets another type or
// currency, a category is deleted, or the fees of a sell reach its total amount. A deleted account or instrument
// needs the ID of a placeholder, see CreateDeletedAccount.
//
// Like CreateTransaction, it takes the shares of a stock transaction from the oldest lots and calculates the gain
// of a sell. The date of the lots does not matter. It returns an ErrValidation if there are not enough shares.
func (store *Store) RestoreTransaction(ctx context.Context, input Transaction) (uint, error) {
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
		return store.restoreStockSell(ctx, item)
	case StockGrant:
		return store.restoreStockGrant(ctx, item)
	case StockTransfer:
		return store.restoreStockTransfer(ctx, item)
	case StockVest:
		return store.restoreStockVest(ctx, item)
	case StockForfeit:
		return store.restoreStockForfeit(ctx, item)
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

func (store *Store) restoreStockSell(ctx context.Context, item StockSell) (uint, error) {
	if err := checkRestoredStock(item.Quantity, item.InstrumentID, item.InvestmentAccountID, item.CashAccountID); err != nil {
		return 0, err
	}
	lots, available, err := store.oldestLots(ctx, item.InvestmentAccountID, item.InstrumentID, item.Quantity)
	if err != nil {
		return 0, err
	}
	if item.Quantity > available {
		item.LotSelections = lots // only a manual selection can take more than a lot has
	}
	currency, err := store.tradeCurrency(ctx, item.InstrumentID)
	if err != nil {
		return 0, err
	}
	noCheck := func(dbTransaction) error { return nil }
	return store.writeStockSell(ctx, item, currency, noCheck)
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

func (store *Store) restoreStockTransfer(ctx context.Context, item StockTransfer) (uint, error) {
	if err := checkRestoredStock(item.Quantity, item.InstrumentID, item.SourceAccountID, item.TargetAccountID); err != nil {
		return 0, err
	}
	_, available, err := store.oldestLots(ctx, item.SourceAccountID, item.InstrumentID, item.Quantity)
	if err != nil {
		return 0, err
	}
	return store.writeStockTransfer(ctx, item, math.Min(item.Quantity, available))
}

func (store *Store) restoreStockVest(ctx context.Context, item StockVest) (uint, error) {
	if err := checkRestoredStock(item.Quantity, item.InstrumentID, item.SourceAccountID, item.TargetAccountID); err != nil {
		return 0, err
	}
	var err error
	item.LotSelections, _, err = store.oldestLots(ctx, item.SourceAccountID, item.InstrumentID, item.Quantity)
	if err != nil {
		return 0, err
	}
	return store.writeStockVest(ctx, item)
}

func (store *Store) restoreStockForfeit(ctx context.Context, item StockForfeit) (uint, error) {
	if err := checkRestoredStock(item.Quantity, item.InstrumentID, item.AccountID); err != nil {
		return 0, err
	}
	var err error
	item.LotSelections, _, err = store.oldestLots(ctx, item.AccountID, item.InstrumentID, item.Quantity)
	if err != nil {
		return 0, err
	}
	return store.writeStockForfeit(ctx, item)
}

// floatError is larger than any error of adding up share quantities, and smaller than any real quantity.
const floatError = 1e-9

// oldestLots selects the shares from the oldest lots of a position, and returns how many shares the position has.
// A quantity that is larger by at most LotQtyEpsilon is accepted, as for a manual selection of lots: the last lot
// then gives more than it has.
func (store *Store) oldestLots(ctx context.Context, accountID, instrumentID uint, quantity float64) ([]LotSelection, float64, error) {
	lots, err := store.ListLots(ctx, ListLotsOpts{AccountID: accountID, InstrumentID: instrumentID})
	if err != nil {
		return nil, 0, err
	}
	var selections []LotSelection
	available, remaining := 0.0, quantity
	for _, lot := range lots {
		available += lot.Quantity // 0 for a closed lot
		take := math.Min(lot.Quantity, remaining)
		if take > 0 && lot.Quantity-take < floatError {
			take = lot.Quantity // close the lot, as the original selection of the whole lot did
		}
		if take > 0 {
			selections = append(selections, LotSelection{LotID: lot.Id, Quantity: take})
			remaining -= take
		}
	}
	if len(selections) == 0 || quantity > available+LotQtyEpsilon {
		return nil, 0, ErrValidation(fmt.Sprintf("not enough lots: need %g more shares", quantity-available))
	}
	if quantity > available {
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

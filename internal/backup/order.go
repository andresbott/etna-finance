package backup

import (
	"cmp"
	"math"
	"slices"
	"time"

	"github.com/andresbott/etna/internal/accounting"
)

// orderTransactions returns the order in which a restore creates the transactions, so that each stock transaction finds
// the shares that it took. It also returns the transactions that never find enough shares. The export calls it too, to
// report a backup that cannot be restored.
//
// If shares are missing in the order of orderByShares, it tries once by date. That was the order of older versions of
// etna, so each backup that they could restore can still be restored. If that fails too, it returns the first result.
//
// It leaves out the transactions that have lost their account, like the export does.
func orderTransactions(txs []TransactionV1) (ordered []TransactionV1, missing []MissingShares) {
	sorted := slices.DeleteFunc(slices.Clone(txs), v1LacksAccount)
	slices.SortStableFunc(sorted, func(a, b TransactionV1) int { return cmp.Compare(a.Id, b.Id) })
	ordered, missing = replay(orderByShares(sorted))
	if len(missing) == 0 {
		return ordered, nil
	}
	slices.SortStableFunc(sorted, func(a, b TransactionV1) int { return a.Date.Compare(b.Date) })
	if byDate, stillMissing := replay(sorted); len(stillMissing) == 0 {
		return byDate, nil
	}
	return ordered, missing
}

// orderByShares puts the transactions that take shares in the order in which etna applied them. This is not the order
// by ID, the order of entry, because an edit gives the shares back and takes shares again. A buy or grant comes before
// each of them that was entered or applied after it: an edited buy must stay before the sells of its shares. All other
// transactions keep their place. A backup of an older version has no StockOrder, so it keeps the order by ID.
func orderByShares(byID []TransactionV1) []TransactionV1 {
	var taking, bringing []TransactionV1
	for _, tx := range byID {
		switch from, to := shareAccounts(tx); {
		case from != 0:
			taking = append(taking, tx)
		case to != 0:
			bringing = append(bringing, tx)
		}
	}
	slices.SortStableFunc(taking, func(a, b TransactionV1) int { return cmp.Compare(a.StockOrder, b.StockOrder) })

	var stock []TransactionV1
	for _, tx := range taking {
		bringing = slices.DeleteFunc(bringing, func(b TransactionV1) bool {
			before := b.Id < tx.Id || b.StockOrder < tx.StockOrder
			if before {
				stock = append(stock, b)
			}
			return before
		})
		stock = append(stock, tx)
	}
	stock = append(stock, bringing...)

	ordered := slices.Clone(byID)
	for i, tx := range ordered {
		if from, to := shareAccounts(tx); from != 0 || to != 0 {
			ordered[i], stock = stock[0], stock[1:]
		}
	}
	return ordered
}

// replay moves the shares of the transactions in the given order. A transaction without enough shares waits for the
// later ones that bring them. It returns the resulting order, and the transactions that never find enough shares.
func replay(txs []TransactionV1) (ordered []TransactionV1, missing []MissingShares) {
	held := shareLots{}
	var waiting []TransactionV1
	for _, tx := range txs {
		if !held.apply(tx) {
			waiting = append(waiting, tx)
			continue
		}
		ordered = append(ordered, tx)
		// Start again after each success, because it can bring the shares for an earlier one
		for i := 0; i < len(waiting); i++ {
			if held.apply(waiting[i]) {
				ordered = append(ordered, waiting[i])
				waiting = slices.Delete(waiting, i, i+1)
				i = -1
			}
		}
	}
	for _, tx := range waiting {
		from, _ := shareAccounts(tx)
		missing = append(missing, MissingShares{Transaction: tx, Available: held.available(position{from, tx.InstrumentID})})
	}
	return ordered, missing
}

// shareAccounts returns the accounts that a stock transaction takes shares from and adds shares to, 0 for none.
// Both are 0 for all other transactions.
func shareAccounts(tx TransactionV1) (from, to uint) {
	switch tx.Type {
	case txTypeStockBuy:
		return 0, tx.InvestmentAccountID
	case txTypeStockSell:
		return tx.InvestmentAccountID, 0
	case txTypeStockGrant:
		return 0, tx.AccountID
	case txTypeStockTransfer, txTypeStockVest:
		return tx.SourceAccountID, tx.TargetAccountID
	case txTypeStockForfeit:
		return tx.AccountID, 0
	default:
		return 0, 0
	}
}

type position struct{ accountID, instrumentID uint }

type shareLot struct {
	opened   time.Time
	quantity float64
}

// shareLots holds the lots of each position, the oldest first. It follows the rules of the accounting store for
// the quantities, so that the export knows whether the restore will find the shares.
type shareLots map[position][]shareLot

// apply moves the shares of a transaction. It changes nothing and returns false if there are not enough.
func (s shareLots) apply(tx TransactionV1) bool {
	from, to := shareAccounts(tx)
	lots := []shareLot{{opened: tx.Date, quantity: tx.Quantity}}
	if from != 0 {
		taken, ok := s.take(position{from, tx.InstrumentID}, tx)
		if !ok {
			return false
		}
		if tx.Type == txTypeStockTransfer { // keeps the dates of the lots
			lots = taken
		}
	}
	if to != 0 {
		target := position{to, tx.InstrumentID}
		s[target] = append(s[target], lots...)
		slices.SortStableFunc(s[target], func(a, b shareLot) int { return a.opened.Compare(b.opened) })
	}
	return true
}

func (s shareLots) available(p position) float64 {
	sum := 0.0
	for _, lot := range s[p] {
		sum += lot.quantity
	}
	return sum
}

// take removes the shares of a transaction from the oldest lots and returns them.
func (s shareLots) take(p position, tx TransactionV1) (taken []shareLot, ok bool) {
	lots, available := s[p], s.available(p)
	if !accounting.EnoughShares(tx.Quantity, available) {
		return nil, false
	}
	shares := takenShares(tx)
	if shares > available {
		delete(s, p)
		return lots, true
	}
	dust := 0.0 // a sell leaves what is not larger in its lot
	if tx.Type == txTypeStockSell && len(tx.Lots) == 0 {
		dust = accounting.LotQtyEpsilon
	}
	remaining := shares
	for i := range lots {
		if remaining <= dust {
			break
		}
		quantity := math.Min(lots[i].quantity, remaining)
		remaining -= quantity
		if quantity > dust {
			lots[i].quantity -= quantity
			taken = append(taken, shareLot{opened: lots[i].opened, quantity: quantity})
		}
	}
	s[p] = slices.DeleteFunc(lots, func(lot shareLot) bool { return lot.quantity <= 0 })
	return taken, true
}

// takenShares returns how many shares a transaction takes from its lots. A sell can take up to LotQtyEpsilon more or
// less than its quantity, for example to close a lot, and only its used lots tell that.
func takenShares(tx TransactionV1) float64 {
	if len(tx.Lots) == 0 {
		return tx.Quantity
	}
	sum := 0.0
	for _, lot := range tx.Lots {
		sum += lot.Quantity
	}
	if math.Abs(sum-tx.Quantity) <= accounting.LotQtyEpsilon {
		return sum
	}
	return tx.Quantity // the restore takes the shares of the missing lots from others
}

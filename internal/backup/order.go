package backup

import (
	"cmp"
	"math"
	"slices"
	"time"

	"github.com/andresbott/etna/internal/accounting"
)

// orderTransactions returns the order in which a restore creates the transactions: by ID, which is the order in
// which the user entered them. An order by date gives other gains when an older purchase was entered after a sell,
// because the sell took its shares from the lots that existed then. A transaction without enough shares waits for
// the later ones that bring them. It also returns the transactions that never find enough shares. The export calls
// it too, to report a backup that cannot be restored.
//
// It leaves out the transactions that have lost their account, like the export does.
func orderTransactions(txs []TransactionV1) (ordered []TransactionV1, missing []MissingShares) {
	byID := slices.DeleteFunc(slices.Clone(txs), v1LacksAccount)
	slices.SortStableFunc(byID, func(a, b TransactionV1) int { return cmp.Compare(a.Id, b.Id) })

	held := shareLots{}
	var waiting []TransactionV1
	for _, tx := range byID {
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
	if available <= 0 || tx.Quantity > available+accounting.LotQtyEpsilon {
		return nil, false
	}
	if tx.Quantity > available {
		delete(s, p)
		return lots, true
	}
	dust := 0.0 // a sell leaves what is not larger in its lot
	if tx.Type == txTypeStockSell {
		dust = accounting.LotQtyEpsilon
	}
	remaining := tx.Quantity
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

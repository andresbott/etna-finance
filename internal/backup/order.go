package backup

import (
	"cmp"
	"slices"
	"time"

	"github.com/andresbott/etna/internal/accounting"
)

// orderTransactions returns the order in which a restore creates the transactions, so that each stock transaction finds
// the shares that it took. It also returns the transactions that never find enough shares. The export calls it too, to
// report a backup that cannot be restored. splits are the active splits by instrument ID, see splitTable: a transaction
// after a split counts the shares of a lot from before it in the shares of its own date, as the store does.
//
// If shares are missing in the order of orderByShares, it tries once by date. That was the order of older versions of
// etna, so each backup that they could restore can still be restored. If that fails too, it returns the first result.
//
// The returned stock transactions have the lots that they take their shares from, also when the backup lacks them. The
// restore can then repeat what this function found, and does not have to look for the shares again.
//
// It leaves out the transactions that have lost their account, like the export does.
func orderTransactions(txs []TransactionV1, splits map[uint][]accounting.Split) (ordered []TransactionV1, missing []MissingShares) {
	sorted := slices.DeleteFunc(slices.Clone(txs), v1LacksAccount)
	slices.SortStableFunc(sorted, func(a, b TransactionV1) int { return cmp.Compare(a.ID, b.ID) })
	ordered, missing = replay(orderByShares(sorted), splits)
	if len(missing) == 0 {
		return ordered, nil
	}
	slices.SortStableFunc(sorted, func(a, b TransactionV1) int { return a.Date.Compare(b.Date) })
	if byDate, stillMissing := replay(sorted, splits); len(stillMissing) == 0 {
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
			before := b.ID < tx.ID || b.StockOrder < tx.StockOrder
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
func replay(txs []TransactionV1, splits map[uint][]accounting.Split) (ordered []TransactionV1, missing []MissingShares) {
	held := shareLots{lots: map[position][]accounting.UsedLot{}, splits: splits}
	var waiting []TransactionV1
	for _, tx := range txs {
		if !held.apply(&tx) {
			waiting = append(waiting, tx)
			continue
		}
		ordered = append(ordered, tx)
		// Start again after each success, because it can bring the shares for an earlier one
		for i := 0; i < len(waiting); i++ {
			if held.apply(&waiting[i]) {
				ordered = append(ordered, waiting[i])
				waiting = slices.Delete(waiting, i, i+1)
				i = -1
			}
		}
	}
	for _, tx := range waiting {
		from, _ := shareAccounts(tx)
		missing = append(missing, MissingShares{Transaction: tx, Available: held.available(position{from, tx.InstrumentID}, tx.Date)})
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

// shareLots holds the lots of each position, the oldest first, in lot units: the shares of the open date of the lot. It
// follows the rules of the accounting store, so that the export knows whether the restore will find the shares.
type shareLots struct {
	lots   map[position][]accounting.UsedLot
	splits map[uint][]accounting.Split // the active splits by instrument ID
}

// factor converts the lot units of a lot into the shares of date.
func (s shareLots) factor(instrumentID uint, lot accounting.UsedLot, date time.Time) float64 {
	return accounting.SplitFactorBetween(s.splits[instrumentID], lot.OpenDate, date)
}

// apply moves the shares of a transaction, and sets its lots to the ones that it took them from. It changes nothing and
// returns false if there are not enough.
func (s shareLots) apply(tx *TransactionV1) bool {
	from, to := shareAccounts(*tx)
	created, isNew := createdLot(*tx)
	lots := []accounting.UsedLot{created}
	if from != 0 {
		var ok bool
		if lots, ok = s.take(position{from, tx.InstrumentID}, tx); !ok {
			return false
		}
	}
	if to == 0 {
		return true
	}
	if from != 0 && isNew { // a vest: a transfer keeps the dates and the cost of the lots
		for i, lot := range tx.Lots {
			lots[i] = created
			lots[i].Quantity = lot.Quantity // the lot opens on the date of the vest, so its units are the shares of it
		}
	}
	target := position{to, tx.InstrumentID}
	s.lots[target] = append(s.lots[target], lots...)
	slices.SortStableFunc(s.lots[target], func(a, b accounting.UsedLot) int { return a.OpenDate.Compare(b.OpenDate) })
	return true
}

// available returns the shares of a position on date.
func (s shareLots) available(p position, date time.Time) float64 {
	sum := 0.0
	for _, lot := range s.lots[p] {
		sum += lot.Quantity * s.factor(p.instrumentID, lot, date)
	}
	return sum
}

// take removes the shares of a transaction from the lots of a position, and sets the lots of the transaction, in the
// shares of its date. It returns the removed shares in lot units, which can be a little less than the transaction takes.
func (s shareLots) take(p position, tx *TransactionV1) (removed []accounting.UsedLot, ok bool) {
	lots := s.lots[p]
	factors := make([]float64, len(lots))
	shares := make([]accounting.UsedLot, len(lots)) // in the shares of the date of the transaction
	for i, lot := range lots {
		factors[i] = s.factor(p.instrumentID, lot, tx.Date)
		shares[i] = lot
		shares[i].Quantity = lot.Quantity * factors[i]
	}
	taken, ok := accounting.TakeShares(shares, tx.Quantity, usedLots(*tx), tx.Type == txTypeStockSell)
	if !ok {
		return nil, false
	}
	tx.Lots = nil
	for _, t := range taken {
		lot := &lots[t.Lot]
		moved := *lot
		moved.Quantity = max(0, min(shares[t.Lot].Quantity, t.Quantity)) / factors[t.Lot]
		removed = append(removed, moved)
		tx.Lots = append(tx.Lots, usedLotV1{lot.OpenDate, lot.CostPerShare, t.Quantity})
		shares[t.Lot].Quantity -= t.Quantity
		lot.Quantity = shares[t.Lot].Quantity / factors[t.Lot]
	}
	// A lot of 0 shares stays, because in etna it can have a rounding error, and a later sell can take that and up to
	// LotQtyEpsilon more. After that, the lot is closed.
	kept := lots[:0]
	for i, lot := range lots {
		if shares[i].Quantity >= -accounting.FloatError {
			lot.Quantity = max(0, lot.Quantity)
			kept = append(kept, lot)
		}
	}
	s.lots[p] = kept
	return removed, true
}

// splitTable returns the active splits of a backup by instrument ID. The dates are valid, see checkSplits.
func splitTable(splits []splitV1) map[uint][]accounting.Split {
	table := map[uint][]accounting.Split{}
	for _, sp := range splits {
		if sp.Deleted {
			continue
		}
		date, err := sp.day()
		if err != nil {
			continue
		}
		table[sp.InstrumentID] = append(table[sp.InstrumentID], accounting.Split{Date: date, From: sp.From, To: sp.To})
	}
	return table
}

package backup

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/andresbott/etna/internal/accounting"
)

// addShareSources adds to the stock transactions how they got their shares, so that a restore can repeat it. It leaves
// out the lots that checkLots would refuse: a transfer can still name the lot of a buy that was edited or deleted later.
// The restore takes the oldest lots instead.
func addShareSources(ctx context.Context, store *accounting.Store, txs []TransactionV1) error {
	sources, err := store.ListShareSources(ctx)
	if err != nil {
		return fmt.Errorf("failed to list the lots of the transactions: %w", err)
	}
	origins := newLotOrigins(txs)
	for i := range txs {
		tx := &txs[i]
		source := sources[tx.ID]
		tx.StockOrder = source.Order
		for _, lot := range source.Lots {
			if lot.Quantity > 0 && origins.has(tx.InstrumentID, lot) {
				tx.Lots = append(tx.Lots, usedLotV1(lot))
			}
		}
		if origins.check(*tx) != nil {
			tx.Lots = nil
		}
	}
	return nil
}

// usedLots returns the lots that a transaction took its shares from.
func usedLots(tx TransactionV1) []accounting.UsedLot {
	lots := make([]accounting.UsedLot, len(tx.Lots))
	for i, lot := range tx.Lots {
		lots[i] = accounting.UsedLot(lot)
	}
	return lots
}

// checkLots refuses lots that the export does not write: damaged or invented ones. The restore takes the shares and
// their cost from its own lots, so without this check a wrong lot would give the cost of another one.
func checkLots(txs []TransactionV1) error {
	origins := newLotOrigins(txs)
	for _, tx := range txs {
		if err := origins.check(tx); err != nil {
			return fmt.Errorf("the lots of transaction %d are invalid: %w", tx.ID, err)
		}
	}
	return nil
}

// lotOrigins holds the lots that the buys, grants and vests of a backup create, by instrument ID. Transfers keep the
// date and the cost of a lot, so every lot that a transaction can use is one of them.
type lotOrigins map[uint][]accounting.UsedLot

func newLotOrigins(txs []TransactionV1) lotOrigins {
	origins := lotOrigins{}
	for _, tx := range txs {
		if lot, ok := createdLot(tx); ok {
			origins[tx.InstrumentID] = append(origins[tx.InstrumentID], lot)
		}
	}
	return origins
}

// createdLot returns the lot that a buy, grant or vest creates. A vest creates one for each lot that it takes shares
// from, all with the same date and cost.
func createdLot(tx TransactionV1) (lot accounting.UsedLot, ok bool) {
	lot = accounting.UsedLot{OpenDate: tx.Date, Quantity: tx.Quantity}
	switch tx.Type {
	case txTypeStockBuy:
		lot.CostPerShare = tx.StockAmount / tx.Quantity
	case txTypeStockGrant:
		lot.CostPerShare = tx.FairMarketValue
	case txTypeStockVest:
		lot.CostPerShare = tx.VestingPrice
	default:
		return accounting.UsedLot{}, false
	}
	return lot, true
}

func (o lotOrigins) has(instrumentID uint, lot accounting.UsedLot) bool {
	return slices.ContainsFunc(o[instrumentID], func(origin accounting.UsedLot) bool {
		return lot.IsFrom(origin.OpenDate, origin.CostPerShare)
	})
}

func (o lotOrigins) check(tx TransactionV1) error {
	if len(tx.Lots) == 0 {
		return nil
	}
	if from, _ := shareAccounts(tx); from == 0 {
		return fmt.Errorf("a transaction of the type %q takes no shares", tx.Type)
	}
	sum := 0.0
	for _, lot := range usedLots(tx) {
		if lot.Quantity <= 0 {
			return fmt.Errorf("a lot has the quantity %g", lot.Quantity)
		}
		if !o.has(tx.InstrumentID, lot) {
			return fmt.Errorf("no transaction created a lot on %s for %g per share", lot.OpenDate.Format(time.DateOnly), lot.CostPerShare)
		}
		sum += lot.Quantity
	}
	if sum-tx.Quantity > accounting.LotTolerance {
		return fmt.Errorf("they have %g shares, but the transaction takes only %g", sum, tx.Quantity)
	}
	return nil
}

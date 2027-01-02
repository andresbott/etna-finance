package adapter

import (
	"context"
	"time"

	"github.com/andresbott/etna/internal/accounting"
	"github.com/andresbott/etna/internal/appsettings"
)

// FeatureData tells the settings store which accounts and transactions need an optional feature.
func FeatureData(store *accounting.Store) appsettings.DataSource {
	return featureData{store: store}
}

type featureData struct {
	store *accounting.Store
}

func (d featureData) DataUsage(ctx context.Context) (appsettings.DataUsage, error) {
	var usage appsettings.DataUsage
	accounts, err := d.store.ListAccounts(ctx)
	if err != nil {
		return usage, err
	}
	for _, account := range accounts {
		switch account.Type {
		case accounting.RestrictedStockAccountType:
			usage.RestrictedStock = true
		case accounting.InvestmentAccountType:
			usage.Investment = true
		default:
			// no other account type needs a feature
		}
	}
	// The list has no open end: without an end date it finds nothing.
	_, count, err := d.store.ListTransactions(ctx, accounting.ListOpts{
		EndDate: time.Date(9999, 1, 1, 0, 0, 0, 0, time.UTC),
		Types:   []accounting.TxType{accounting.StockVestTransaction, accounting.StockForfeitTransaction},
		Limit:   1,
	})
	if err != nil {
		return usage, err
	}
	usage.VestOrForfeit = count > 0
	return usage, nil
}

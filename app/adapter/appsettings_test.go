package adapter

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/glebarez/sqlite"
	"golang.org/x/text/currency"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"github.com/andresbott/etna/internal/accounting"
	"github.com/andresbott/etna/internal/appsettings"
	"github.com/andresbott/etna/internal/marketdata"
)

func TestFeatureData(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "test.db")), &gorm.Config{Logger: logger.Discard})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })
	market, err := marketdata.NewStore(db)
	if err != nil {
		t.Fatal(err)
	}
	finance, err := accounting.NewStore(db, MarketData(market))
	if err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	data := FeatureData(finance)
	check := func(step string, want appsettings.DataUsage) {
		t.Helper()
		got, err := data.DataUsage(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if got != want {
			t.Errorf("%s: got %+v, want %+v", step, got, want)
		}
	}
	provider, err := finance.CreateAccountProvider(ctx, accounting.AccountProvider{Name: "p"})
	if err != nil {
		t.Fatal(err)
	}
	account := func(name string, typ accounting.AccountType) uint {
		t.Helper()
		id, err := finance.CreateAccount(ctx, accounting.Account{AccountProviderID: provider, Name: name, Currency: currency.USD, Type: typ})
		if err != nil {
			t.Fatal(err)
		}
		return id
	}

	account("cash", accounting.CashAccountType)
	check("cash account", appsettings.DataUsage{})
	account("investment", accounting.InvestmentAccountType)
	check("investment account", appsettings.DataUsage{Investment: true})
	restricted := account("restricted", accounting.RestrictedStockAccountType)
	check("restricted stock account", appsettings.DataUsage{Investment: true, RestrictedStock: true})

	instrument, err := market.CreateInstrument(ctx, marketdata.Instrument{Symbol: "AAA", Name: "Company", Currency: currency.USD})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := finance.CreateTransaction(ctx, accounting.StockGrant{
		Description: "grant", AccountID: restricted, InstrumentID: instrument, Quantity: 10, FairMarketValue: 5, Date: june(3, 0),
	}); err != nil {
		t.Fatal(err)
	}
	check("grant", appsettings.DataUsage{Investment: true, RestrictedStock: true})
	lots, err := finance.ListLots(ctx, accounting.ListLotsOpts{})
	if err != nil || len(lots) != 1 {
		t.Fatalf("got the lots %v, error %v, want one", lots, err)
	}
	if _, err := finance.CreateTransaction(ctx, accounting.StockForfeit{
		Description: "forfeit", AccountID: restricted, InstrumentID: instrument, Date: june(4, 0),
		LotSelections: []accounting.LotSelection{{LotID: lots[0].ID, Quantity: 1}},
	}); err != nil {
		t.Fatal(err)
	}
	check("forfeit", appsettings.DataUsage{Investment: true, RestrictedStock: true, VestOrForfeit: true})

	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := data.DataUsage(canceled); err == nil {
		t.Error("a failed read gives no error")
	}
}

package backup

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/text/currency"
	"gorm.io/gorm"

	"github.com/andresbott/etna/internal/accounting"
	"github.com/andresbott/etna/internal/marketdata"
)

// The export lists the transactions in pages. Without one read transaction, a delete between two pages
// moves the later ones up, and the export skips a transaction that nobody deleted.
func TestExportIgnoresConcurrentChange(t *testing.T) {
	ctx := t.Context()
	originalLimit := entriesLimit
	entriesLimit = 2
	t.Cleanup(func() { entriesLimit = originalLimit })

	// Two connections to a database file in WAL mode, as in a running etna
	dsn := "file:" + filepath.Join(t.TempDir(), "etna.db") + "?_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)"
	src := newScheduleTestStores(t, dsn)
	other := newScheduleTestStores(t, dsn)
	incomes := src.addIncomes(t, "a", "b", "c", "d", "e")

	// After the first page, another request deletes the newest transaction, which that page contains
	deleted := false
	afterPage := func(tx *gorm.DB) {
		sql := tx.Statement.SQL.String()
		if deleted || !strings.Contains(sql, "FROM `db_transactions`") || !strings.Contains(sql, "LIMIT") {
			return
		}
		deleted = true
		if err := other.accounting.DeleteTransaction(ctx, incomes[4]); err != nil {
			t.Errorf("concurrent delete: %v", err)
		}
	}
	if err := src.db.Callback().Row().After("gorm:row").Register("test:after_page", afterPage); err != nil {
		t.Fatal(err)
	}
	if err := src.db.Callback().Query().After("gorm:query").Register("test:after_page", afterPage); err != nil {
		t.Fatal(err)
	}

	target := filepath.Join(t.TempDir(), "backup.zip")
	if err := ExportToFile(ctx, src.stores(), target); err != nil {
		t.Fatal(err)
	}
	if !deleted {
		t.Fatal("the test deleted no transaction during the export")
	}
	payload, err := readFromZip(target)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, tx := range payload.Transactions {
		got = append(got, tx.Description)
	}
	if strings.Join(got, " ") != "e d c b a" {
		t.Errorf("got transactions %v, want all 5 from the start of the export", got)
	}
}

// With one connection, a store that reads outside the transaction waits for it until the timeout.
func TestExportReadsInOneTransaction(t *testing.T) {
	src := newScheduleTestStores(t, "file:"+filepath.Join(t.TempDir(), "etna.db"))
	sampleData(t, src.accounting, src.marketdata, src.csvimport, src.filestore, src.toolsdata)
	sqlDB, err := src.db.DB()
	if err != nil {
		t.Fatal(err)
	}
	sqlDB.SetMaxOpenConns(1)

	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	if err := ExportToFile(ctx, src.stores(), filepath.Join(t.TempDir(), "backup.zip")); err != nil {
		t.Errorf("a store reads outside the transaction: %v", err)
	}
}

// The accounting store reads the instruments through its market data, which must read in the same transaction.
func TestStoresWithTxBindsMarketDataOfAccounting(t *testing.T) {
	src := newScheduleTestStores(t, "file:"+filepath.Join(t.TempDir(), "etna.db"))
	err := src.db.Transaction(func(tx *gorm.DB) error {
		md, err := src.marketdata.WithTx(tx)
		if err != nil {
			return err
		}
		id, err := md.CreateInstrument(t.Context(), marketdata.Instrument{Symbol: "AAPL", Name: "Apple", Currency: currency.USD})
		if err != nil {
			return err
		}
		bound, err := src.stores().withTx(tx)
		if err != nil {
			return err
		}
		_, err = bound.Accounting.GetInstrument(t.Context(), id)
		return err
	})
	if err != nil {
		t.Errorf("the accounting store does not see the instrument of the transaction: %v", err)
	}
}

// An export and a restore give the accounting store the market data of their transaction. The database has one
// connection, so a read outside the transaction waits until the timeout.
func TestBackupBindsMarketDataOfAccounting(t *testing.T) {
	s := newRestoreTarget(t)
	path := filepath.Join(t.TempDir(), "backup.zip")
	for _, tc := range []struct {
		name string
		run  func(context.Context, Stores) error
	}{
		{name: "export", run: func(ctx context.Context, stores Stores) error { return ExportToFile(ctx, stores, path) }},
		{name: "restore", run: func(ctx context.Context, stores Stores) error { return Import(ctx, stores, oldBackup, nil) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
			defer cancel()
			stores, adapted := s.stores(), 0
			stores.AccountingMarketData = func(store *marketdata.Store) accounting.MarketData {
				adapted++
				market := testMarketData(store)
				readCtx, cancelRead := context.WithTimeout(ctx, time.Second)
				defer cancelRead()
				if _, _, err := market.PriceAt(readCtx, "AAPL", getDate("2024-02-01")); err != nil {
					t.Errorf("the market data does not read in the transaction: %v", err)
				}
				return market
			}
			if err := tc.run(ctx, stores); err != nil {
				t.Fatal(err)
			}
			if adapted != 1 {
				t.Errorf("the accounting store got its market data %d times, want once", adapted)
			}
		})
	}

	// The restore takes the currency of a buy, sell or grant from an instrument that it created in the same transaction
	trades, err := s.accounting.ListTrades(t.Context(), accounting.ListTradesOpts{})
	if err != nil {
		t.Fatal(err)
	}
	checked := 0
	for _, trade := range trades {
		if trade.TradeType != accounting.BuyTrade && trade.TradeType != accounting.SellTrade && trade.TradeType != accounting.GrantTrade {
			continue // etna stores no currency for these
		}
		checked++
		instrument, err := s.marketdata.GetInstrument(t.Context(), trade.InstrumentID)
		if err != nil {
			t.Fatal(err)
		}
		if trade.Currency != instrument.Currency.String() {
			t.Errorf("trade %d has the currency %q, want %v", trade.ID, trade.Currency, instrument.Currency)
		}
	}
	if checked == 0 {
		t.Error("the restore created no trade with a currency")
	}
}

func TestExportNeedsStores(t *testing.T) {
	complete := newScheduleTestStores(t, "file:exportNeedsStores?mode=memory&cache=shared").stores()
	tcs := []struct {
		name   string
		remove func(s *Stores)
	}{
		{name: "database", remove: func(s *Stores) { s.DB = nil }},
		{name: "accounting", remove: func(s *Stores) { s.Accounting = nil }},
		{name: "market data", remove: func(s *Stores) { s.MarketData = nil }},
		{name: "market data adapter", remove: func(s *Stores) { s.AccountingMarketData = nil }},
		{name: "csv import", remove: func(s *Stores) { s.CSVImport = nil }},
	}
	for _, tc := range tcs {
		t.Run(tc.name, func(t *testing.T) {
			stores := complete
			tc.remove(&stores)
			dir := t.TempDir()
			if err := ExportToFile(t.Context(), stores, filepath.Join(dir, "backup.zip")); err == nil {
				t.Error("expected an error, got nil")
			}
			if got := dirEntries(t, dir); len(got) != 0 {
				t.Errorf("the failed backup left files behind: %v", got)
			}
		})
	}

	// The other stores are optional
	stores := complete
	stores.Files, stores.ToolsData, stores.Schedules = nil, nil, nil
	if err := ExportToFile(t.Context(), stores, filepath.Join(t.TempDir(), "backup.zip")); err != nil {
		t.Errorf("unexpected error without the optional stores: %v", err)
	}
}

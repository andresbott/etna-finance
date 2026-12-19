package backup

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/text/currency"
	"gorm.io/gorm"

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

// The accounting store reads the instruments through the market data store, so it needs the bound one.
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

func TestExportNeedsStores(t *testing.T) {
	complete := newScheduleTestStores(t, "file:exportNeedsStores?mode=memory&cache=shared").stores()
	tcs := []struct {
		name   string
		remove func(s *Stores)
	}{
		{name: "database", remove: func(s *Stores) { s.DB = nil }},
		{name: "accounting", remove: func(s *Stores) { s.Accounting = nil }},
		{name: "market data", remove: func(s *Stores) { s.MarketData = nil }},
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

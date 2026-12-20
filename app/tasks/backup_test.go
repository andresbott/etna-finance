package tasks

import (
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/go-bumbu/tempo"
	"github.com/go-bumbu/testdbs"
	"golang.org/x/text/currency"
	"gorm.io/gorm"

	"github.com/andresbott/etna/app/adapter"
	"github.com/andresbott/etna/internal/accounting"
	"github.com/andresbott/etna/internal/backup"
	"github.com/andresbott/etna/internal/csvimport"
	"github.com/andresbott/etna/internal/filestore"
	"github.com/andresbott/etna/internal/marketdata"
	"github.com/andresbott/etna/internal/taskrunner"
	"github.com/andresbott/etna/internal/toolsdata"
)

func TestBackupFileName(t *testing.T) {
	ts := time.Date(2026, 6, 6, 14, 23, 45, 0, time.UTC)
	got := backupFileName(ts)
	want := "etna-finance-backup-2026-06-06_14-23-45.zip"
	if got != want {
		t.Errorf("backupFileName() = %q, want %q", got, want)
	}
}

// runBackupTask runs the backup task in a task runner and returns its final status and its log lines.
func runBackupTask(t *testing.T, destination string, stores backup.Stores) (string, []string) {
	t.Helper()
	sink := tempo.NewMemTaskLogSink()
	runner, err := taskrunner.NewRunner(taskrunner.Cfg{LogSink: sink})
	if err != nil {
		t.Fatal(err)
	}
	runner.RegisterTask(NewBackupTaskFn(stores, destination, slog.New(slog.DiscardHandler)), BackupTaskName, 0)
	runner.Start()
	t.Cleanup(func() { _ = runner.Shutdown(t.Context()) })

	id, err := runner.AddRun(BackupTaskName)
	if err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(10 * time.Second)
	for {
		execs := runner.Executions()
		if len(execs) == 1 && !execs[0].EndedAt.IsZero() {
			var lines []string
			for _, entry := range sink.Logs(id) {
				lines = append(lines, entry.Level+" "+entry.Message)
			}
			return execs[0].Status, lines
		}
		if time.Now().After(deadline) {
			t.Fatalf("the backup task did not end: %+v", execs)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func emptyAttachment(t *testing.T, _ *gorm.DB, attachment string) {
	t.Helper()
	if err := os.Truncate(attachment, 0); err != nil {
		t.Fatal(err)
	}
}

// sellDeletedShares adds a sell whose buy is deleted.
func sellDeletedShares(t *testing.T, conn *gorm.DB) {
	t.Helper()
	ctx := t.Context()
	md, err := marketdata.NewStore(conn)
	if err != nil {
		t.Fatal(err)
	}
	store, err := accounting.NewStore(conn, adapter.MarketData(md))
	if err != nil {
		t.Fatal(err)
	}
	must := func(id uint, err error) uint {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	provider := must(store.CreateAccountProvider(ctx, accounting.AccountProvider{Name: "broker"}))
	cash := must(store.CreateAccount(ctx, accounting.Account{AccountProviderID: provider, Name: "cash", Currency: currency.USD, Type: accounting.CashAccountType}))
	stocks := must(store.CreateAccount(ctx, accounting.Account{AccountProviderID: provider, Name: "stocks", Currency: currency.USD, Type: accounting.InvestmentAccountType}))
	instrument := must(md.CreateInstrument(ctx, marketdata.Instrument{Symbol: "AAA", Name: "AAA", Currency: currency.USD}))
	buy := must(store.CreateTransaction(ctx, accounting.StockBuy{
		Description: "my buy", Date: time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC), InvestmentAccountID: stocks, CashAccountID: cash,
		InstrumentID: instrument, Quantity: 10, TotalAmount: 100, StockAmount: 100,
	}))
	must(store.CreateTransaction(ctx, accounting.StockSell{
		Description: "my sell", Date: time.Date(2024, 2, 1, 0, 0, 0, 0, time.UTC), InvestmentAccountID: stocks, CashAccountID: cash,
		InstrumentID: instrument, Quantity: 10, TotalAmount: 120,
	}))
	if err := store.DeleteTransaction(ctx, buy); err != nil {
		t.Fatal(err)
	}
}

func TestBackupTask(t *testing.T) {
	tcs := []struct {
		name       string
		damage     func(t *testing.T, conn *gorm.DB, attachment string)
		wantStatus string
		wantZip    bool
		wantLog    []string // start of the log lines of the backup itself; ATTACHMENT stands for the file path
	}{
		{
			name:       "complete",
			damage:     func(*testing.T, *gorm.DB, string) {},
			wantStatus: "complete",
			wantZip:    true,
			wantLog:    []string{"INFO backup completed: "},
		},
		{
			name: "lost attachment",
			damage: func(t *testing.T, _ *gorm.DB, attachment string) {
				t.Helper()
				if err := os.Remove(attachment); err != nil {
					t.Fatal(err)
				}
			},
			wantStatus: "failed",
			wantZip:    true,
			wantLog: []string{
				"ERROR the backup is incomplete: ",
				`ERROR attachment 1 "plan.pdf" of case study 1 (buy_vs_rent, "house"): open ATTACHMENT: `,
				"ERROR " + backup.MissingAttachmentHint,
			},
		},
		{
			name:       "emptied attachment",
			damage:     emptyAttachment,
			wantStatus: "failed",
			wantZip:    true,
			wantLog: []string{
				"ERROR the backup is incomplete: ",
				`ERROR attachment 1 "plan.pdf" of case study 1 (buy_vs_rent, "house"): the file has 0 bytes instead of `,
				"ERROR " + backup.MissingAttachmentHint,
			},
		},
		{
			name: "missing shares",
			damage: func(t *testing.T, conn *gorm.DB, _ string) {
				t.Helper()
				sellDeletedShares(t, conn)
			},
			wantStatus: "failed",
			wantZip:    true,
			wantLog: []string{
				"ERROR the backup cannot be restored: ",
				`ERROR transaction 2 (stocksell, 2024-02-01, "my sell") needs 10 shares, but there are only 0`,
				"ERROR " + backup.MissingSharesHint,
			},
		},
		{
			name: "missing shares and an emptied attachment",
			damage: func(t *testing.T, conn *gorm.DB, attachment string) {
				t.Helper()
				sellDeletedShares(t, conn)
				emptyAttachment(t, conn, attachment)
			},
			wantStatus: "failed",
			wantZip:    true,
			wantLog: []string{
				"ERROR the backup cannot be restored: ",
				"ERROR transaction 2 ",
				"ERROR " + backup.MissingSharesHint,
				"ERROR the backup is incomplete: ",
				`ERROR attachment 1 "plan.pdf" `,
				"ERROR " + backup.MissingAttachmentHint,
			},
		},
		{
			name: "database error",
			damage: func(t *testing.T, conn *gorm.DB, _ string) {
				t.Helper()
				if err := conn.Exec("DROP TABLE db_transactions").Error; err != nil {
					t.Fatal(err)
				}
			},
			wantStatus: "failed",
			wantLog:    []string{"ERROR backup failed: "},
		},
	}
	for _, db := range testdbs.DBs() {
		for _, tc := range tcs {
			t.Run(db.DbType()+"/"+tc.name, func(t *testing.T) {
				ctx := t.Context()
				conn := db.ConnDbName("TestBackupTask" + strings.ReplaceAll(tc.name, " ", ""))
				md, err := marketdata.NewStore(conn)
				if err != nil {
					t.Fatal(err)
				}
				store, err := accounting.NewStore(conn, adapter.MarketData(md))
				if err != nil {
					t.Fatal(err)
				}
				csv, err := csvimport.NewStore(conn)
				if err != nil {
					t.Fatal(err)
				}
				td, err := toolsdata.NewStore(conn)
				if err != nil {
					t.Fatal(err)
				}
				files, err := filestore.New(conn, t.TempDir(), 1024)
				if err != nil {
					t.Fatal(err)
				}
				study, err := td.Create(ctx, toolsdata.CaseStudy{ToolType: "buy_vs_rent", Name: "house"})
				if err != nil {
					t.Fatal(err)
				}
				attID, err := files.SaveRaw(ctx, time.Now(), []byte("%PDF-1.4"), "plan.pdf", "application/pdf")
				if err != nil {
					t.Fatal(err)
				}
				if err := td.SetAttachmentID(ctx, study.ToolType, study.ID, &attID); err != nil {
					t.Fatal(err)
				}
				attachment, err := files.GetFilePath(ctx, attID)
				if err != nil {
					t.Fatal(err)
				}
				tc.damage(t, conn, attachment)

				destination := t.TempDir()
				status, lines := runBackupTask(t, destination, backup.Stores{
					DB: conn, Accounting: store, MarketData: md, AccountingMarketData: adapter.MarketData, CSVImport: csv, Files: files, ToolsData: td,
				})
				if status != tc.wantStatus {
					t.Errorf("got status %q, want %q", status, tc.wantStatus)
				}
				zips, err := filepath.Glob(filepath.Join(destination, "*.zip"))
				if err != nil {
					t.Fatal(err)
				}
				if got := len(zips) == 1; got != tc.wantZip {
					t.Errorf("got zip files %v, want one: %v", zips, tc.wantZip)
				}
				// The first two lines say that the task and the backup started, the last one is of the runner
				if len(lines) != len(tc.wantLog)+3 {
					t.Fatalf("got log lines %q, want %q between the start and the end", lines, tc.wantLog)
				}
				for i, want := range tc.wantLog {
					want = strings.ReplaceAll(want, "ATTACHMENT", attachment)
					if !strings.HasPrefix(lines[i+2], want) {
						t.Errorf("got log line %q, want prefix %q", lines[i+2], want)
					}
				}
			})
		}
	}
}

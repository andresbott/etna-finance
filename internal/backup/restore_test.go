package backup

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/glebarez/sqlite"
	"github.com/google/go-cmp/cmp"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"github.com/andresbott/etna/internal/accounting"
	"github.com/andresbott/etna/internal/filestore"
	"github.com/andresbott/etna/internal/marketdata"
	"github.com/andresbott/etna/internal/papertrading"
	"github.com/andresbott/etna/internal/taskrunner"
)

// newRestoreTarget returns stores with data in every table, in a database file as in a running etna. The
// database has one connection: a query outside the transaction of the restore waits until the timeout of the
// context, and a transaction that stays open makes the next one fail.
func newRestoreTarget(t *testing.T) scheduleTestStores {
	t.Helper()
	s := newScheduleTestStores(t, "file:"+filepath.Join(t.TempDir(), "etna.db")+"?_pragma=journal_mode(WAL)")
	sqlDB, err := s.db.DB()
	if err != nil {
		t.Fatal(err)
	}
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = sqlDB.Close() })

	sampleData(t, s.accounting, s.marketdata, s.csvimport, s.filestore, s.toolsdata)
	if _, err := s.schedules.Create(t.Context(), taskrunner.Schedule{TaskName: "old", CronExpression: "0 1 * * *"}); err != nil {
		t.Fatal(err)
	}
	s.addScenario(t, "old scenario", paperTrade(1, papertrading.Buy, "2024-01-10", 1))
	// A deleted attachment keeps its row, but not its file
	if err := s.filestore.Delete(t.Context(), s.addAttachment(t, "deleted.jpg")); err != nil {
		t.Fatal(err)
	}
	s.addAttachment(t, "unused.jpg")
	return s
}

// tables returns all rows of all tables, and the schema.
func (s scheduleTestStores) tables(t *testing.T) map[string][]string {
	t.Helper()
	var names []string
	if err := s.db.Raw("SELECT name FROM sqlite_master WHERE type = 'table'").Scan(&names).Error; err != nil {
		t.Fatal(err)
	}
	all := map[string][]string{}
	for _, name := range names {
		var rows []map[string]any
		if err := s.db.Raw("SELECT * FROM `" + name + "`").Scan(&rows).Error; err != nil {
			t.Fatal(err)
		}
		lines := make([]string, len(rows))
		for i, row := range rows {
			lines[i] = fmt.Sprint(row) // the keys of a map are sorted
		}
		slices.Sort(lines)
		all[name] = lines
	}
	var schema []string
	if err := s.db.Raw("SELECT name || ' ' || coalesce(sql, '') FROM sqlite_master ORDER BY 1").Scan(&schema).Error; err != nil {
		t.Fatal(err)
	}
	all["schema"] = schema
	return all
}

// files returns the content of all attachment files by their path in the file store.
func (s scheduleTestStores) files(t *testing.T) map[string]string {
	t.Helper()
	all := map[string]string{}
	err := filepath.WalkDir(s.fileDir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		content, err := os.ReadFile(path) //nolint:gosec // path in a test directory
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(s.fileDir, path)
		all[rel] = string(content)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return all
}

type snapshot struct {
	Tables map[string][]string
	Files  map[string]string
}

func (s scheduleTestStores) snapshot(t *testing.T) snapshot {
	t.Helper()
	return snapshot{Tables: s.tables(t), Files: s.files(t)}
}

// checkUnchanged compares all rows and files with the ones before a restore, and checks that the restore
// left neither a transaction nor the gate open.
func (s scheduleTestStores) checkUnchanged(t *testing.T, before snapshot) {
	t.Helper()
	s.checkNothingOpen(t)
	if diff := cmp.Diff(before, s.snapshot(t)); diff != "" {
		t.Errorf("the failed restore changed the data (-before +after):\n%s", diff)
	}
}

func (s scheduleTestStores) checkNothingOpen(t *testing.T) {
	t.Helper()
	if len(gate) != 0 {
		t.Error("the restore left the gate closed")
	}
	// The pool has one connection, so this runs on the one of the restore. SQLite has no nested BEGIN.
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	if err := s.db.WithContext(ctx).Transaction(func(*gorm.DB) error { return nil }); err != nil {
		t.Errorf("the restore left a transaction open: %v", err)
	}
	// Another connection gets the write lock at once
	var path string
	if err := s.db.Raw("SELECT file FROM pragma_database_list WHERE name = 'main'").Scan(&path).Error; err != nil {
		t.Fatal(err)
	}
	other, err := gorm.Open(sqlite.Open("file:"+path+"?_pragma=busy_timeout(0)&_txlock=immediate"), &gorm.Config{Logger: logger.Discard})
	if err != nil {
		t.Fatal(err)
	}
	if err := other.Transaction(func(*gorm.DB) error { return nil }); err != nil {
		t.Errorf("the restore left the database locked: %v", err)
	}
	otherDB, err := other.DB()
	if err != nil {
		t.Fatal(err)
	}
	if err := otherDB.Close(); err != nil {
		t.Fatal(err)
	}
}

// restoreFile runs Import with a timeout, so that a blocked query fails the test.
func (s scheduleTestStores) restoreFile(t *testing.T, path string) error {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	return Import(ctx, s.stores(), path, nil)
}

// withEntry returns a copy of a zip with one more entry.
func withEntry(t *testing.T, content []byte, entry zipEntry) []byte {
	t.Helper()
	path := writeTestZip(t, content)
	return zipBytes(t, append(readZipEntries(t, path), entry))
}

func writeTestZip(t *testing.T, content []byte) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "backup.zip")
	if err := os.WriteFile(path, content, 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// The comparison of a failed restore proves nothing for an empty table.
func TestRestoreTargetFillsAllTables(t *testing.T) {
	for name, rows := range newRestoreTarget(t).tables(t) {
		if len(rows) == 0 {
			t.Errorf("table %s has no rows", name)
		}
	}
}

func TestImportDamagedBackup(t *testing.T) {
	raw, err := os.ReadFile(oldBackup)
	if err != nil {
		t.Fatal(err)
	}
	tcs := append(damagedBackups(t),
		damagedBackup{name: "zip cut off", content: raw[:len(raw)/2], wantText: "failed to open zip"},
		damagedBackup{name: "empty zip file", wantText: "failed to open zip"},
		damagedBackup{
			name: "attachment of a type that is not allowed",
			content: editJSON(t, oldBackup, attachmentsFile, func(list []attachmentV1) []attachmentV1 {
				list[1].MimeType = "text/html"
				return list
			}),
			wantText: filestore.ErrMimeNotAllowed.Error(),
		},
		damagedBackup{
			name: "attachment list with a wrong path",
			// With all entries, so that the file of the attachment is no unknown entry that can be a damaged splits.json
			content: withEntry(t, withEntry(t, withEntry(t, withEntry(t, editJSON(t, oldBackup, attachmentsFile, func(list []attachmentV1) []attachmentV1 {
				list[1].ZipPath = "attachments/9.pdf"
				return list
			}), zipEntry{name: splitsFile, content: []byte("[]")}), zipEntry{name: paperTradingFile, content: []byte("[]")}), zipEntry{name: epsHistoryFile, content: []byte("[]")}), zipEntry{name: settingsFile, content: []byte("null")}),
			wantText: "attachments/9.pdf: " + errNotInZip.Error(),
		},
		// Errors that only the import finds, after the wipe
		damagedBackup{
			name: "two case studies with the same name",
			content: editJSON(t, oldBackup, caseStudiesFile, func(list []caseStudyV1) []caseStudyV1 {
				return append(list, list[0])
			}),
			wantText: "failed to create case study: ",
		},
		damagedBackup{
			name: "unknown currency",
			content: editJSON(t, oldBackup, instrumentsFile, func(list []instrumentV1) []instrumentV1 {
				list[0].Currency = "??"
				return list
			}),
			wantText: "failed to parse currency",
		},
		damagedBackup{
			name: "account with an unknown currency",
			content: editJSON(t, oldBackup, accountsFile, func(list []accountV1) []accountV1 {
				list[0].Currency = "??"
				return list
			}),
			wantText: "failed to parse currency",
		},
		damagedBackup{
			name: "two instruments with the same symbol",
			content: editJSON(t, oldBackup, instrumentsFile, func(list []instrumentV1) []instrumentV1 {
				return append(list, list[0])
			}),
			wantText: "failed to create instrument: ",
		},
		damagedBackup{
			name: "vest of more shares than granted",
			content: editJSON(t, oldBackup, transactionsFile, func(list []TransactionV1) []TransactionV1 {
				for i := range list {
					if list[i].Type == txTypeStockVest {
						list[i].Quantity = 1e6
					}
				}
				return list
			}),
			wantText: "not enough lots",
		},
		damagedBackup{
			name: "category pattern with an invalid regex",
			content: editJSON(t, oldBackup, categoryRulesFile, func(list []categoryPatternsV1) []categoryPatternsV1 {
				list[0].Patterns[0] = categoryPatternV1{Pattern: "[", IsRegex: true}
				return list
			}),
			wantText: "failed to restore category patterns: ",
		},
		damagedBackup{
			name: "case study without a name",
			content: editJSON(t, oldBackup, caseStudiesFile, func(list []caseStudyV1) []caseStudyV1 {
				list[0].Name = ""
				return list
			}),
			wantText: "failed to create case study: ",
		},
		damagedBackup{
			name: "instrument without a symbol",
			content: editJSON(t, oldBackup, instrumentsFile, func(list []instrumentV1) []instrumentV1 {
				list[0].Symbol = ""
				return list
			}),
			wantText: "failed to create instrument: ",
		},
		damagedBackup{
			name: "instrument type that is no text",
			content: editJSON(t, oldBackup, instrumentsFile, func(list []map[string]any) []map[string]any {
				list[0]["type"] = 5
				return list
			}),
			wantText: "failed to decode " + instrumentsFile,
		},
		damagedBackup{
			name: "unknown account type",
			content: editJSON(t, oldBackup, accountsFile, func(list []accountV1) []accountV1 {
				list[0].Type = "Gold"
				return list
			}),
			wantText: "unable to parse account type",
		},
		damagedBackup{
			name: "transaction of an unknown account",
			content: editJSON(t, oldBackup, transactionsFile, func(list []TransactionV1) []TransactionV1 {
				list[1].AccountID = 99
				return list
			}),
			wantText: "failed to create transaction 11",
		},
	)

	s := newRestoreTarget(t)
	before := s.snapshot(t)
	for _, tc := range tcs {
		t.Run(tc.name, func(t *testing.T) {
			err := s.restoreFile(t, writeTestZip(t, tc.content))
			if err == nil {
				t.Fatal("expected an error, got nil")
			}
			if !strings.Contains(err.Error(), tc.wantText) {
				t.Errorf("got error %q, want it to contain %q", err, tc.wantText)
			}
			if !errors.Is(err, ErrInvalidBackup) {
				t.Errorf("got error %q, want it to be ErrInvalidBackup", err)
			}
			s.checkUnchanged(t, before)
		})
	}
}

// The limit of an attachment is the one of the file store, not the one of a JSON entry.
func TestImportAttachmentLimit(t *testing.T) {
	tcs := []struct {
		name         string
		storeLimit   int64
		declaredSize uint64 // 0 keeps the attachment of 64 bytes
		wantLimit    int64  // 0 when the backup restores
	}{
		{name: "the file store accepts less than the backup has", storeLimit: 30},
		{name: "the fixed limit counts when the file store has a smaller one", storeLimit: 30, declaredSize: maxAttachmentSize + 1, wantLimit: maxAttachmentSize},
		{name: "the file store has the larger limit", storeLimit: 2 * maxAttachmentSize, declaredSize: 2*maxAttachmentSize + 1, wantLimit: 2 * maxAttachmentSize},
	}
	for _, tc := range tcs {
		t.Run(tc.name, func(t *testing.T) {
			s := newRestoreTarget(t)
			var err error
			s.filestore, err = filestore.New(s.db, s.fileDir, tc.storeLimit)
			if err != nil {
				t.Fatal(err)
			}
			path := oldBackup
			if tc.declaredSize != 0 {
				data, err := readFromZip(oldBackup)
				if err != nil {
					t.Fatal(err)
				}
				path = writeTestZip(t, editZip(t, oldBackup, data.Attachments[0].ZipPath, func(e *zipEntry) bool {
					e.declaredSize = tc.declaredSize
					return true
				}))
			}
			before := s.snapshot(t)
			err = s.restoreFile(t, path)
			if tc.wantLimit != 0 {
				if !errors.Is(err, errEntryTooLarge) || !errors.Is(err, ErrInvalidBackup) {
					t.Fatalf("got error %v, want %v", err, errEntryTooLarge)
				}
				if want := fmt.Sprintf("the limit is %d bytes", tc.wantLimit); !strings.Contains(err.Error(), want) {
					t.Errorf("got error %v, want %q", err, want)
				}
				s.checkUnchanged(t, before)
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			// A new file is still refused
			if _, err := s.filestore.SaveRaw(t.Context(), time.Now(), testJpeg, "new.jpg", "image/jpeg"); !errors.Is(err, filestore.ErrTooLarge) {
				t.Errorf("got error %v for a new file, want %v", err, filestore.ErrTooLarge)
			}
		})
	}
}

// Every table that the restore empties or fills fails once. ABORT undoes the failed statement only, as most
// errors do. ROLLBACK ends the whole transaction inside SQLite, as a full disk can do: any statement after it
// would be committed at once.
func TestImportDatabaseError(t *testing.T) {
	s := newRestoreTarget(t)
	before := s.snapshot(t)
	restored := newRestoreTarget(t)
	if err := restored.restoreFile(t, oldBackup); err != nil {
		t.Fatal(err)
	}
	after := restored.tables(t)

	type failure struct{ op, table string }
	var failures []failure
	for _, table := range slices.Sorted(maps.Keys(before.Tables)) {
		if table == "schema" || strings.HasPrefix(table, "sqlite_") {
			continue
		}
		if table == "app_settings" { // the old backup has no settings, see TestRestoreSettingsDatabaseError
			continue
		}
		if len(after[table]) > 0 {
			failures = append(failures, failure{"INSERT", table})
		}
		if !strings.HasPrefix(table, "closure_tree_") { // keeps the rows of the old categories
			failures = append(failures, failure{"DELETE", table})
		}
	}
	if len(failures) < 35 {
		t.Errorf("got only %d points of failure: %v", len(failures), failures)
	}

	for _, f := range failures {
		for _, action := range []string{"ABORT", "ROLLBACK"} {
			t.Run(f.op+" "+f.table+" "+action, func(t *testing.T) {
				s.mustExec(t, fmt.Sprintf("CREATE TRIGGER test_fail BEFORE %s ON `%s` BEGIN SELECT RAISE(%s, 'forced failure'); END", f.op, f.table, action))
				err := s.restoreFile(t, oldBackup)
				s.mustExec(t, "DROP TRIGGER test_fail")
				if err == nil || !strings.Contains(err.Error(), "forced failure") {
					t.Errorf("got error %v, want the forced failure", err)
				}
				if errors.Is(err, ErrInvalidBackup) {
					t.Errorf("the error %q blames the backup", err)
				}
				s.checkUnchanged(t, before)
			})
		}
	}
}

// SQLite keeps the transaction open when the commit fails because of a deferred constraint.
func TestImportCommitError(t *testing.T) {
	s := newRestoreTarget(t)
	s.mustExec(t, "CREATE TABLE test_parent (id INTEGER PRIMARY KEY)")
	s.mustExec(t, "CREATE TABLE test_child (id INTEGER REFERENCES test_parent (id) DEFERRABLE INITIALLY DEFERRED)")
	s.mustExec(t, "CREATE TRIGGER test_orphan AFTER INSERT ON task_schedules BEGIN INSERT INTO test_child VALUES (1); END")
	s.mustExec(t, "PRAGMA foreign_keys = ON")
	// The wipe deletes parents before their children, so defer the other constraints until the commit too
	err := s.db.Callback().Delete().Before("gorm:delete").Register("test:defer", func(tx *gorm.DB) {
		if err := tx.Session(&gorm.Session{NewDB: true}).Exec("PRAGMA defer_foreign_keys = ON").Error; err != nil {
			t.Error(err)
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	before := s.snapshot(t)

	err = s.restoreFile(t, oldBackup)
	if err == nil || !strings.Contains(err.Error(), "FOREIGN KEY constraint failed") {
		t.Errorf("got error %v, want a failed commit", err)
	}
	s.checkUnchanged(t, before)
}

// hookTable calls fn before the first insert of the restore into a table.
func (s scheduleTestStores) hookTable(t *testing.T, table string, fn func()) {
	t.Helper()
	done := false
	err := s.db.Callback().Create().Before("gorm:create").Register("test:hook", func(tx *gorm.DB) {
		if !done && tx.Statement.Table == table {
			done = true
			fn()
		}
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestImportCancelled(t *testing.T) {
	s := newRestoreTarget(t)
	before := s.snapshot(t)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	s.hookTable(t, "db_transactions", cancel)
	if err := Import(ctx, s.stores(), oldBackup, nil); !errors.Is(err, context.Canceled) {
		t.Errorf("got error %v, want %v", err, context.Canceled)
	}
	s.checkUnchanged(t, before)
}

func TestImportPanic(t *testing.T) {
	s := newRestoreTarget(t)
	before := s.snapshot(t)
	s.hookTable(t, "db_transactions", func() { panic("forced panic") })
	func() {
		defer func() {
			if r := recover(); r != "forced panic" {
				t.Errorf("got panic %v, want the forced one", r)
			}
		}()
		_ = s.restoreFile(t, oldBackup)
	}()
	s.checkUnchanged(t, before)
}

// namedEntries returns the items of all entries of a backup but the meta info and the settings, one line per item. Names
// replace the IDs, and the content replaces an attachment, so that two backups of the same data are equal. It leaves
// out how the stock transactions got their shares, because older backups do not tell.
func namedEntries(t *testing.T, path string) map[string][]string {
	t.Helper()
	items := map[string][]map[string]any{}
	contents := map[string]string{}
	for _, e := range readZipEntries(t, path) {
		contents[e.name] = string(e.content)
		if e.name == metaInfoFile || e.name == settingsFile || strings.HasPrefix(e.name, attachmentsDir) {
			continue
		}
		var list []map[string]any
		if err := json.Unmarshal(e.content, &list); err != nil {
			t.Fatal(err)
		}
		items[e.name] = list
	}
	names := func(entries ...string) map[any]any {
		byID := map[any]any{}
		for _, entry := range entries {
			for _, item := range items[entry] {
				byID[item["id"]] = item["name"]
			}
		}
		return byID
	}
	accounts, categories := names(accountsFile), names(incomeCategoriesFile, expenseCategoriesFile)
	attachments := map[any]any{}
	for _, item := range items[attachmentsFile] {
		zipPath, ok := item["zipPath"].(string)
		if !ok {
			t.Fatalf("attachment %v has the zip path %v, want a text", item["id"], item["zipPath"])
		}
		attachments[item["id"]] = fmt.Sprintf("%v %q", item["originalName"], contents[zipPath])
	}
	refs := map[string]map[any]any{
		"providerId": names(accountProviderFile), "importProfileId": names(importProfilesFile),
		"accountId": accounts, "originAccountId": accounts, "targetAccountId": accounts,
		"investmentAccountId": accounts, "cashAccountId": accounts, "sourceAccountId": accounts,
		"categoryId": categories, "ParentId": categories,
		"instrumentId": names(instrumentsFile), "attachmentId": attachments,
	}

	lines := map[string][]string{}
	for entry, list := range items {
		for _, item := range list {
			for key, byID := range refs {
				if id, ok := item[key]; ok {
					item[key] = byID[id]
				}
			}
			if item["attachmentId"] == nil { // also a reference to an attachment that the list lacks
				delete(item, "attachmentId")
			}
			if patterns, ok := item["patterns"].([]any); ok {
				for _, p := range patterns {
					pattern, ok := p.(map[string]any)
					if !ok {
						t.Fatalf("%s has the pattern %v, want an object", entry, p)
					}
					delete(pattern, "id")
				}
				// An older backup has rule groups with a name and a priority
				delete(item, "name")
				delete(item, "position")
			}
			delete(item, "id")
			delete(item, "zipPath")
			delete(item, "stockOrder")
			delete(item, "lots")
			lines[entry] = append(lines[entry], fmt.Sprint(item))
		}
		slices.Sort(lines[entry])
	}
	return lines
}

// splitLines returns all splits, deleted ones included, with the symbol instead of the instrument ID.
func (s scheduleTestStores) splitLines(t *testing.T) []string {
	t.Helper()
	instruments, err := s.marketdata.ListInstruments(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	symbols := map[uint]string{}
	for _, i := range instruments {
		symbols[i.ID] = i.Symbol
	}
	splits, err := s.marketdata.ListAllSplits(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	lines := make([]string, len(splits))
	for i, sp := range splits {
		lines[i] = fmt.Sprintf("%s %s: %g -> %g, %s, deleted %t", symbols[sp.InstrumentID], sp.Date.Format(time.DateOnly), sp.From, sp.To, sp.Source, sp.Deleted)
	}
	slices.Sort(lines)
	return lines
}

// The splits restore before the transactions, so that the stock transactions after a split take the right lots.
func TestBackupRoundTrip_Splits(t *testing.T) {
	b := newBook(t)
	ctx := t.Context()
	b.id(b.s.marketdata.CreateSplit(ctx, marketdata.Split{InstrumentID: b.instrument, Date: getDate("2021-06-01"), From: 1, To: 10}))
	if _, err := b.s.marketdata.UpsertImportedSplits(ctx, b.instrument, []marketdata.Split{{Date: getDate("2022-06-01"), From: 1, To: 2}}); err != nil {
		t.Fatal(err)
	}
	all, err := b.s.marketdata.ListAllSplits(ctx)
	b.ok(err)
	for _, sp := range all {
		if sp.Source == marketdata.SplitImported {
			b.ok(b.s.marketdata.DeleteSplit(ctx, sp.ID))
		}
	}

	b.buy("buy", "2020-08-24", 2, 600)
	b.grant("grant", "2020-09-01", 1)
	sell := b.sell("sell", "2021-09-01", 10, 400)
	b.move("2021-10-01", 5)
	b.add(accounting.StockVest{
		Description: "vest", Date: getDate("2021-12-01"), SourceAccountID: b.rsu, TargetAccountID: b.inv, InstrumentID: b.instrument,
		VestingPrice: 7, CategoryID: b.category, LotSelections: []accounting.LotSelection{{LotID: b.openLots(b.rsu)[0].LotID, Quantity: 4}},
	})
	b.add(accounting.StockForfeit{
		Description: "forfeit", Date: getDate("2022-01-01"), AccountID: b.rsu, InstrumentID: b.instrument,
		LotSelections: []accounting.LotSelection{{LotID: b.openLots(b.rsu)[0].LotID, Quantity: 6}},
	})
	b.sell("sell 2", "2022-02-01", 3, 150)

	// The sell after the split takes one share of the buy, which cost 300
	tx, err := b.s.accounting.GetTransaction(ctx, sell)
	b.ok(err)
	if got, ok := tx.(accounting.StockSell); !ok || got.CostBasis != 300 || got.RealizedGainLoss != 100 {
		t.Fatalf("got the sell %+v, want the cost 300 and the gain 100", tx)
	}
	wantSplits := []string{
		"AAA 2021-06-01: 1 -> 10, manual, deleted false",
		"AAA 2022-06-01: 1 -> 2, import, deleted true",
	}
	if diff := cmp.Diff(wantSplits, b.s.splitLines(t)); diff != "" {
		t.Fatalf("unexpected splits in the source (-want +got):\n%s", diff)
	}

	target := checkRestores(t, b.s)
	if diff := cmp.Diff(wantSplits, target.splitLines(t)); diff != "" {
		t.Errorf("the restore changed the splits (-want +got):\n%s", diff)
	}
}

// After a reverse split the lots of a transaction have fewer shares than they had in lot units.
func TestBackupRoundTrip_ReverseSplit(t *testing.T) {
	b := newBook(t)
	b.id(b.s.marketdata.CreateSplit(t.Context(), marketdata.Split{InstrumentID: b.instrument, Date: getDate("2021-06-01"), From: 10, To: 1}))
	b.buy("buy", "2020-08-24", 30, 300)
	b.buy("buy 2", "2020-09-01", 10, 200)
	b.sell("sell", "2021-09-01", 2, 50)
	b.move("2021-10-01", 1.5)
	b.sellOf(b.instrument, "sell 2", "2021-11-01", 0.5, 20, accounting.LotSelection{LotID: b.openLots(b.inv)[0].LotID, Quantity: 0.5})

	target := checkRestores(t, b.s)
	if got := target.splitLines(t); len(got) != 1 {
		t.Errorf("got the splits %v, want one", got)
	}
}

// A split of a deleted instrument gets the placeholder of its transactions. One without transactions is left out.
func TestBackupRoundTrip_SplitsOfDeletedInstrument(t *testing.T) {
	b := newBook(t)
	other := b.newInstrument("BBB")
	b.id(b.s.marketdata.CreateSplit(t.Context(), marketdata.Split{InstrumentID: b.instrument, Date: getDate("2021-06-01"), From: 1, To: 10}))
	b.id(b.s.marketdata.CreateSplit(t.Context(), marketdata.Split{InstrumentID: other, Date: getDate("2021-06-01"), From: 1, To: 2}))
	b.buy("buy", "2020-08-24", 1, 300)
	b.sell("sell", "2021-09-01", 5, 200)
	b.deleteInstrument(b.instrument)
	b.deleteInstrument(other)

	target := checkRestores(t, b.s)
	splits, err := target.marketdata.ListAllSplits(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	positions, err := target.accounting.ListAllPositions(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if len(splits) != 1 || splits[0].To != 10 || len(positions) != 1 || splits[0].InstrumentID != positions[0].InstrumentID {
		t.Errorf("got the splits %+v and the positions %+v, want the split 1 to 10 of the instrument of the position", splits, positions)
	}
}

// A backup of an older etna restores completely over other data, and the old files are gone.
func TestImportOldBackup(t *testing.T) {
	s := newRestoreTarget(t)
	if err := s.restoreFile(t, oldBackup); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	s.checkNothingOpen(t)

	want := namedEntries(t, oldBackup)
	if len(want) != 13 || len(want[transactionsFile]) != 12 {
		t.Fatalf("the test backup is incomplete: %v", want)
	}
	again := filepath.Join(t.TempDir(), "again.zip")
	if err := ExportToFile(t.Context(), s.stores(), again); err != nil {
		t.Fatal(err)
	}
	if diff := cmp.Diff(want, namedEntries(t, again)); diff != "" {
		t.Errorf("the restored data differs from the backup (-backup +restored):\n%s", diff)
	}

	var wantFiles []string
	for _, e := range readZipEntries(t, oldBackup) {
		if strings.HasPrefix(e.name, attachmentsDir) {
			wantFiles = append(wantFiles, string(e.content))
		}
	}
	slices.Sort(wantFiles)
	if diff := cmp.Diff(wantFiles, slices.Sorted(maps.Values(s.files(t)))); diff != "" {
		t.Errorf("unexpected attachment files (-want +got):\n%s", diff)
	}

	// The stores still work after the restore
	s.addIncomes(t, "after the restore")
}

// The import skips a transaction that has lost its account, as the export does.
func TestImportSkipsTransactionWithoutAccount(t *testing.T) {
	s := newRestoreTarget(t)
	lost := []string{"salary", "power bill", "change"}
	content := editJSON(t, oldBackup, transactionsFile, func(txs []TransactionV1) []TransactionV1 {
		for i := range txs {
			if slices.Contains(lost, txs[i].Description) {
				txs[i].AccountID, txs[i].TargetAccountID = 0, 0
			}
		}
		return txs
	})
	if err := s.restoreFile(t, writeTestZip(t, content)); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	txs, _, err := s.accounting.ListTransactions(t.Context(), accounting.ListOpts{EndDate: dataFuture()})
	if err != nil {
		t.Fatal(err)
	}
	if len(txs) != 12-len(lost) {
		t.Errorf("got %d transactions, want %d", len(txs), 12-len(lost))
	}
}

func TestV1ToBasicTxUnknownType(t *testing.T) {
	if tx, err := v1ToBasicTx(TransactionV1{ID: 7, Type: "loan"}, importMaps{}, nil); err == nil || tx != nil {
		t.Errorf("got transaction %v and error %v, want only an error", tx, err)
	}
}

func TestImportNeedsStores(t *testing.T) {
	s := newRestoreTarget(t)
	before := s.snapshot(t)
	stores := s.stores()
	stores.DB = nil
	if err := Import(t.Context(), stores, oldBackup, nil); err == nil {
		t.Error("expected an error without a database, got nil")
	}
	s.checkUnchanged(t, before)
	stores = s.stores()
	stores.AccountingMarketData = nil
	if err := Import(t.Context(), stores, oldBackup, nil); err == nil {
		t.Error("expected an error without a market data adapter, got nil")
	}
	s.checkUnchanged(t, before)

	// The other stores are optional
	stores = s.stores()
	stores.Files, stores.ToolsData, stores.Schedules = nil, nil, nil
	if err := Import(t.Context(), stores, oldBackup, nil); err != nil {
		t.Errorf("unexpected error without the optional stores: %v", err)
	}
}

// The data is restored when the removal of the old files starts, so a failure there is only logged.
func TestImportLogsOldFileThatStays(t *testing.T) {
	s := newRestoreTarget(t)
	stuck := slices.Sorted(maps.Keys(s.files(t)))[0]
	path := filepath.Join(s.fileDir, stuck)
	// A directory with content cannot be removed like a file
	if err := errors.Join(os.Remove(path), os.Mkdir(path, 0o700), os.WriteFile(filepath.Join(path, "x"), nil, 0o600)); err != nil {
		t.Fatal(err)
	}

	var logs bytes.Buffer
	if err := Import(t.Context(), s.stores(), oldBackup, slog.New(slog.NewTextHandler(&logs, nil))); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got := logs.String(); strings.Count(got, "level=WARN") != 1 || !strings.Contains(got, filepath.Base(stuck)) {
		t.Errorf("got log %q, want one warning that names %s", got, stuck)
	}
	// The other old files are gone: 2 new ones and the one in the directory stay
	if files := s.files(t); len(files) != 3 {
		t.Errorf("got files %v, want 3", slices.Collect(maps.Keys(files)))
	}
}

// The row of a deleted attachment can have the name of a new file.
func TestRemoveOldFilesKeepsNewFiles(t *testing.T) {
	s := newScheduleTestStores(t, "file:removeOldFiles?mode=memory&cache=shared")
	var paths []string
	for _, name := range []string{"old.jpg", "new.jpg"} {
		file, err := s.filestore.WriteFile(getDate("2024-01-01"), testJpeg, name, "image/jpeg")
		if err != nil {
			t.Fatal(err)
		}
		paths = append(paths, file.StoragePath)
	}
	if err := removeOldFiles(s.filestore, slices.Clone(paths), paths[1:]); err != nil {
		t.Fatal(err)
	}
	if got := slices.Collect(maps.Keys(s.files(t))); len(got) != 1 || got[0] != paths[1] {
		t.Errorf("got files %v, want only %s", got, paths[1])
	}
}

// Another request can commit right before the first write of the restore. When the restore reads before
// that, SQLite refuses the write, because the data that the restore has read is outdated.
func TestImportDuringOtherWrite(t *testing.T) {
	dsn := "file:" + filepath.Join(t.TempDir(), "etna.db") + "?_pragma=journal_mode(WAL)"
	s, other := newScheduleTestStores(t, dsn), newScheduleTestStores(t, dsn)
	written := false
	err := s.db.Callback().Delete().Before("gorm:delete").Register("test:other_write", func(*gorm.DB) {
		if !written {
			written = true
			if _, err := other.accounting.CreateAccountProvider(t.Context(), accounting.AccountProvider{Name: "other"}); err != nil {
				t.Errorf("concurrent write: %v", err)
			}
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.restoreFile(t, oldBackup); err != nil {
		t.Errorf("unexpected error: %v", err)
	}
	if !written {
		t.Error("the test wrote nothing during the restore")
	}
}

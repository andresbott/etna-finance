package backup

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
)

// oldBackup was made by the code of commit 2ff4025, before the restore checked a backup. It has data in all
// stores, transactions of all types, and two attachments. The export could not read the file of a third one
// (of the transaction "rent"), so the attachment list lacks it.
const oldBackup = "testdata/backup-2ff4025.zip"

type zipEntry struct {
	name    string
	content []byte
	// declaredSize is the unpacked size that the header claims, if it is not the one of the content
	declaredSize uint64
}

func readZipEntries(t *testing.T, path string) []zipEntry {
	t.Helper()
	r, err := zip.OpenReader(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = r.Close() }()
	entries := make([]zipEntry, len(r.File))
	for i, f := range r.File {
		content, err := readZipEntry(f)
		if err != nil {
			t.Fatal(err)
		}
		entries[i] = zipEntry{name: f.Name, content: content}
	}
	return entries
}

func zipBytes(t *testing.T, entries []zipEntry) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, e := range entries {
		create := func() error {
			if e.declaredSize == 0 {
				w, err := zw.Create(e.name)
				if err != nil {
					return err
				}
				_, err = w.Write(e.content)
				return err
			}
			w, err := zw.CreateRaw(&zip.FileHeader{
				Name: e.name, Method: zip.Store,
				CompressedSize64: uint64(len(e.content)), UncompressedSize64: e.declaredSize,
			})
			if err != nil {
				return err
			}
			_, err = w.Write(e.content)
			return err
		}
		if err := create(); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// editZip returns a copy of a backup with one changed entry. An edit that returns false removes the entry.
func editZip(t *testing.T, source, name string, edit func(e *zipEntry) bool) []byte {
	t.Helper()
	var entries []zipEntry
	found := false
	for _, e := range readZipEntries(t, source) {
		if e.name == name {
			found = true
			if !edit(&e) {
				continue
			}
		}
		entries = append(entries, e)
	}
	if !found {
		t.Fatalf("%s has no entry %s", source, name)
	}
	return zipBytes(t, entries)
}

// editJSON returns a copy of a backup with one changed list.
func editJSON[T any](t *testing.T, source, name string, edit func(list []T) []T) []byte {
	t.Helper()
	return editZip(t, source, name, func(e *zipEntry) bool {
		var list []T
		if err := json.Unmarshal(e.content, &list); err != nil {
			t.Fatal(err)
		}
		content, err := json.Marshal(edit(list))
		if err != nil {
			t.Fatal(err)
		}
		e.content = content
		return true
	})
}

// flipByte returns a copy of a backup with one wrong byte in the middle of the packed content of an entry.
func flipByte(t *testing.T, source, name string) []byte {
	t.Helper()
	raw, err := os.ReadFile(source) //nolint:gosec // path of a test file
	if err != nil {
		t.Fatal(err)
	}
	r, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range r.File {
		if f.Name != name {
			continue
		}
		offset, err := f.DataOffset()
		if err != nil {
			t.Fatal(err)
		}
		raw[offset+int64(f.CompressedSize64/2)] ^= 0xFF //nolint:gosec // small test file
		return raw
	}
	t.Fatalf("%s has no entry %s", source, name)
	return nil
}

// damagedBackup is a zip file that must not restore.
type damagedBackup struct {
	name     string
	content  []byte
	wantText string
	// files is true when the damage is in the attachment files, which loadBackup does not read
	files bool
}

// damagedBackups damages every entry of the old backup in several ways, one at a time.
func damagedBackups(t *testing.T) []damagedBackup {
	t.Helper()
	var all []damagedBackup
	for _, e := range readZipEntries(t, oldBackup) {
		isFile := strings.HasPrefix(e.name, attachmentsDir)
		all = append(all, damagedBackup{name: e.name + " with a wrong byte", content: flipByte(t, oldBackup, e.name), wantText: e.name, files: isFile})
		if e.name != caseStudiesFile && e.name != schedulesFile {
			all = append(all, damagedBackup{
				name:     e.name + " missing",
				content:  editZip(t, oldBackup, e.name, func(*zipEntry) bool { return false }),
				wantText: e.name, files: isFile,
			})
		}
		all = append(all, damagedBackup{
			name: e.name + " too large",
			content: editZip(t, oldBackup, e.name, func(e *zipEntry) bool {
				e.declaredSize = maxJSONEntrySize + 1
				return true
			}),
			wantText: e.name + ": " + errEntryTooLarge.Error(), files: isFile,
		})
		if !isFile {
			all = append(all, damagedBackup{
				name: e.name + " cut off",
				content: editZip(t, oldBackup, e.name, func(e *zipEntry) bool {
					e.content = e.content[:len(e.content)/2]
					return true
				}),
				wantText: "failed to decode " + e.name,
			})
		}
	}
	for _, name := range []string{caseStudiesFile, schedulesFile} {
		all = append(all, damagedBackup{
			name: name + " with a damaged name",
			content: editZip(t, oldBackup, name, func(e *zipEntry) bool {
				e.name = "x" + e.name[1:]
				return true
			}),
			// The old backup has no splits, no paper trading scenarios, no EPS values and no settings
			wantText: name + ", " + splitsFile + ", " + paperTradingFile + ", " + epsHistoryFile + ", " + settingsFile + `: not found in zip, but the zip has the unknown entry "x` + name[1:] + `"`,
		})
	}

	// The only lot of the old backup is the one of the buy
	for _, lots := range []struct {
		name     string
		txType   string
		lots     []usedLotV1
		wantText string
	}{
		{"of a buy", txTypeStockBuy, []usedLotV1{{getDate("2024-01-16"), 185, 10}}, `transaction 5 are invalid: a transaction of the type "stockbuy" takes no shares`},
		{"with a wrong date", txTypeStockSell, []usedLotV1{{getDate("2024-01-15"), 185, 4}}, "transaction 6 are invalid: no transaction created a lot on 2024-01-15 for 185 per share"},
		{"with a wrong cost", txTypeStockSell, []usedLotV1{{getDate("2024-01-16"), 18.5, 4}}, "transaction 6 are invalid: no transaction created a lot on 2024-01-16 for 18.5 per share"},
		{"with too many shares", txTypeStockTransfer, []usedLotV1{{getDate("2024-01-16"), 185, 1}, {getDate("2024-01-16"), 185, 2}}, "transaction 7 are invalid: they have 3 shares, but the transaction takes only 2"},
		{"with no shares", txTypeStockSell, []usedLotV1{{getDate("2024-01-16"), 185, 4}, {getDate("2024-01-16"), 185, 0}}, "transaction 6 are invalid: a lot has the quantity 0"},
		{"with negative shares", txTypeStockSell, []usedLotV1{{getDate("2024-01-16"), 185, 5}, {getDate("2024-01-16"), 185, -1}}, "transaction 6 are invalid: a lot has the quantity -1"},
	} {
		all = append(all, damagedBackup{
			name: "lots " + lots.name,
			content: editJSON(t, oldBackup, transactionsFile, func(txs []TransactionV1) []TransactionV1 {
				for i := range txs {
					if txs[i].Type == lots.txType {
						txs[i].Lots = lots.lots
					}
				}
				return txs
			}),
			wantText: lots.wantText,
		})
	}

	return append(all,
		damagedBackup{
			name: "unknown schema version",
			content: editZip(t, oldBackup, metaInfoFile, func(e *zipEntry) bool {
				e.content = []byte(`{"version":"2.0.0"}`)
				return true
			}),
			wantText: "unsupported backup schema: 2.0.0",
		},
		damagedBackup{
			name: "unknown transaction type",
			content: editJSON(t, oldBackup, transactionsFile, func(txs []TransactionV1) []TransactionV1 {
				txs[3].Type = "loan"
				return txs
			}),
			wantText: `transaction 9 has the unknown type "loan"`,
		},
		damagedBackup{
			name: "category without an ID",
			content: editJSON(t, oldBackup, incomeCategoriesFile, func(categories []categoryV1) []categoryV1 {
				categories[0].ID = 0
				return categories
			}),
			wantText: `category "salary" has the invalid or duplicate ID 0`,
		},
		damagedBackup{
			name: "category that is its own ancestor",
			content: editJSON(t, oldBackup, expenseCategoriesFile, func(categories []categoryV1) []categoryV1 {
				loop := categories[0]
				loop.ParentID = loop.ID
				return append(categories, loop)
			}),
			wantText: `category "home" has the invalid or duplicate ID 3`,
		},
	)
}

func loadBytes(t *testing.T, content []byte) (backupData, error) {
	t.Helper()
	r, err := zip.NewReader(bytes.NewReader(content), int64(len(content)))
	if err != nil {
		t.Fatal(err)
	}
	return loadBackup(r.File)
}

func TestLoadBackup(t *testing.T) {
	r, err := zip.OpenReader(oldBackup)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = r.Close() }()
	got, err := loadBackup(r.File)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	want, err := readFromZip(oldBackup)
	if err != nil {
		t.Fatal(err)
	}
	var schedules []scheduleV1
	for _, e := range readZipEntries(t, oldBackup) {
		if e.name == schedulesFile {
			if err := json.Unmarshal(e.content, &schedules); err != nil {
				t.Fatal(err)
			}
		}
	}
	if diff := cmp.Diff(backupData{
		providers: want.Providers, accounts: want.Accounts,
		incomeCategories: want.IncomeCategories, expenseCategories: want.ExpenseCategories,
		transactions: want.Transactions, instruments: want.Instruments,
		priceHistory: want.PriceHistory, fxRates: want.FXRates,
		importProfiles: want.ImportProfiles, categoryRules: want.CategoryRules,
		caseStudies: want.CaseStudies, schedules: schedules, attachments: want.Attachments,
	}, got, cmp.AllowUnexported(backupData{})); diff != "" {
		t.Errorf("unexpected data (-want +got):\n%s", diff)
	}
	if len(got.transactions) != 12 || len(got.schedules) != 2 || len(got.attachments) != 2 {
		t.Errorf("the test backup is incomplete: %+v", got)
	}
}

func TestLoadBackupDamaged(t *testing.T) {
	for _, tc := range damagedBackups(t) {
		t.Run(tc.name, func(t *testing.T) {
			_, err := loadBytes(t, tc.content)
			if tc.files {
				if err != nil {
					t.Errorf("loadBackup does not read the attachment files, but got the error %v", err)
				}
				return
			}
			if err == nil {
				t.Fatal("expected an error, got nil")
			}
			if !strings.Contains(err.Error(), tc.wantText) {
				t.Errorf("got error %q, want it to contain %q", err, tc.wantText)
			}
		})
	}
}

// An old backup has no case studies, schedules or attachments. An unknown entry can be the damaged name of
// such an entry, so it is only allowed when no entry is absent, as in a backup of a newer etna.
func TestLoadBackupOptionalEntries(t *testing.T) {
	withoutRefs := func() []zipEntry {
		txs := editJSON(t, oldBackup, transactionsFile, func(txs []TransactionV1) []TransactionV1 {
			for i := range txs {
				txs[i].AttachmentID = nil
			}
			return txs
		})
		path := filepath.Join(t.TempDir(), "backup.zip")
		if err := os.WriteFile(path, txs, 0o600); err != nil {
			t.Fatal(err)
		}
		// The old backup has no splits, scenarios, EPS values and settings, so add empty ones: then each case lacks only the
		// entries it removes
		return append(readZipEntries(t, path), zipEntry{name: splitsFile, content: []byte("[]")},
			zipEntry{name: paperTradingFile, content: []byte("[]")}, zipEntry{name: epsHistoryFile, content: []byte("[]")},
			zipEntry{name: settingsFile, content: []byte("null")})
	}()
	tcs := []struct {
		name     string
		remove   []string
		add      string // the name of an additional entry
		wantText string // empty for no error
	}{
		{name: "no schedules", remove: []string{schedulesFile}},
		{name: "no case studies", remove: []string{caseStudiesFile}},
		{name: "no splits", remove: []string{splitsFile}},
		{name: "no scenarios", remove: []string{paperTradingFile}},
		{name: "no EPS values", remove: []string{epsHistoryFile}},
		{name: "no settings", remove: []string{settingsFile}},
		{name: "no optional entry", remove: []string{schedulesFile, caseStudiesFile, attachmentsFile, splitsFile, paperTradingFile, epsHistoryFile, settingsFile, "attachments/1.jpg", "attachments/3.pdf"}},
		{
			name:     "no EPS values, but an unknown entry",
			remove:   []string{epsHistoryFile},
			add:      "eps.json",
			wantText: `eps_history.json: not found in zip, but the zip has the unknown entry "eps.json"`,
		},
		{
			name:     "no splits, but an unknown entry",
			remove:   []string{splitsFile},
			add:      "eps.json",
			wantText: `splits.json: not found in zip, but the zip has the unknown entry "eps.json"`,
		},
		{name: "unknown entry, but no entry is absent", add: "eps.json"},
		{name: "no schedules, but a folder", remove: []string{schedulesFile}, add: attachmentsDir},
		{
			name:     "no schedules, but an unknown entry",
			remove:   []string{schedulesFile},
			add:      "eps.json",
			wantText: `task_schedules.json: not found in zip, but the zip has the unknown entry "eps.json"`,
		},
		{
			name:     "no attachment list, but the files of attachments",
			remove:   []string{attachmentsFile, caseStudiesFile},
			wantText: `case_studies.json, attachments.json: not found in zip, but the zip has the unknown entry "attachments/1.jpg"`,
		},
		{
			name:     "no attachment list, but a case study with an attachment",
			remove:   []string{attachmentsFile},
			wantText: "case study 1 has an attachment, but attachments.json is not found in zip",
		},
	}
	for _, tc := range tcs {
		t.Run(tc.name, func(t *testing.T) {
			var entries []zipEntry
			for _, e := range withoutRefs {
				if !slices.Contains(tc.remove, e.name) {
					entries = append(entries, e)
				}
			}
			if tc.add != "" {
				entries = append(entries, zipEntry{name: tc.add})
			}
			data, err := loadBytes(t, zipBytes(t, entries))
			if tc.wantText != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantText) {
					t.Errorf("got error %v, want it to contain %q", err, tc.wantText)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if len(data.transactions) != 12 {
				t.Errorf("got %d transactions, want 12", len(data.transactions))
			}
		})
	}
}

func TestLoadBackupSplits(t *testing.T) {
	valid := splitV1{InstrumentID: 1, Date: "2021-06-01", From: 1, To: 10, Source: "manual"}
	change := func(edit func(sp *splitV1)) []splitV1 {
		sp := valid
		edit(&sp)
		return []splitV1{sp}
	}
	tcs := []struct {
		name     string
		splits   []splitV1
		wantText string // empty for no error
	}{
		{name: "valid", splits: []splitV1{valid, {InstrumentID: 1, Date: "2022-01-03", From: 2, To: 1, Source: "import", Deleted: true}}},
		{name: "date that is no day", splits: change(func(sp *splitV1) { sp.Date = "2021-06-01T00:00:00Z" }), wantText: `split 1 of instrument 1 has the invalid date "2021-06-01T00:00:00Z"`},
		{name: "from of 0", splits: change(func(sp *splitV1) { sp.From = 0 }), wantText: "split 1 of instrument 1 on 2021-06-01 has the invalid ratio 0 to 10"},
		{name: "negative to", splits: change(func(sp *splitV1) { sp.To = -10 }), wantText: "has the invalid ratio 1 to -10"},
		{name: "from equal to to", splits: change(func(sp *splitV1) { sp.To = 1 }), wantText: "has the invalid ratio 1 to 1"},
		{name: "empty source", splits: change(func(sp *splitV1) { sp.Source = "" }), wantText: `split 1 of instrument 1 on 2021-06-01 has the unknown source ""`},
		{name: "unknown source", splits: change(func(sp *splitV1) { sp.Source = "guess" }), wantText: `has the unknown source "guess"`},
		{name: "two splits on a day", splits: []splitV1{valid, valid}, wantText: "instrument 1 has two splits on 2021-06-01"},
		{
			// The old backup grants 100 shares of instrument 1, vests 60 of them and forfeits 10 on 2024-01-21. After
			// the split, 4 of them are left for the forfeit.
			name:     "split that leaves too few shares",
			splits:   []splitV1{{InstrumentID: 1, Date: "2024-01-21", From: 10, To: 1, Source: "manual"}},
			wantText: "not enough lots",
		},
	}
	for _, tc := range tcs {
		t.Run(tc.name, func(t *testing.T) {
			content, err := json.Marshal(tc.splits)
			if err != nil {
				t.Fatal(err)
			}
			entries := append(readZipEntries(t, oldBackup), zipEntry{name: splitsFile, content: content})
			data, err := loadBytes(t, zipBytes(t, entries))
			if tc.wantText != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantText) {
					t.Errorf("got error %v, want it to contain %q", err, tc.wantText)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if diff := cmp.Diff(tc.splits, data.splits); diff != "" {
				t.Errorf("unexpected splits (-want +got):\n%s", diff)
			}
		})
	}
}

// A backup with one wrong bit in the name of an entry is either refused, or it loads without a loss.
func TestLoadBackupDamagedNames(t *testing.T) {
	raw, err := os.ReadFile(oldBackup)
	if err != nil {
		t.Fatal(err)
	}
	want, err := loadBytes(t, raw)
	if err != nil {
		t.Fatal(err)
	}

	for _, e := range readZipEntries(t, oldBackup) {
		// The zip reader takes the names from the directory at the end, not from the headers before the content
		start, refused := bytes.LastIndex(raw, []byte(e.name)), 0
		for bit := range len(e.name) * 8 {
			damaged := bytes.Clone(raw)
			damaged[start+bit/8] ^= 1 << (bit % 8)
			r, err := zip.NewReader(bytes.NewReader(damaged), int64(len(damaged)))
			if err != nil {
				t.Fatal(err)
			}
			got, err := loadBackup(r.File)
			if err != nil {
				refused++
				continue
			}
			if !reflect.DeepEqual(got, want) {
				t.Errorf("%s: bit %d of byte %d is wrong, and the backup loads with other data", e.name, bit%8, bit/8)
			}
		}
		// loadBackup does not read the attachment files, so only the restore notices their wrong names
		if isFile := strings.HasPrefix(e.name, attachmentsDir); !isFile && refused != len(e.name)*8 {
			t.Errorf("%s: %d damaged names are refused, want %d", e.name, refused, len(e.name)*8)
		}
	}
}

func TestReadEntry(t *testing.T) {
	tcs := []struct {
		name    string
		entry   zipEntry
		limit   int64
		wantErr error // nil for no error
	}{
		{name: "at the limit", entry: zipEntry{name: "a", content: []byte("12345")}, limit: 5},
		{name: "over the limit", entry: zipEntry{name: "a", content: []byte("12345")}, limit: 4, wantErr: errEntryTooLarge},
		{name: "size that does not fit into an int64", entry: zipEntry{name: "a", content: []byte("1"), declaredSize: 1 << 63}, limit: 4, wantErr: errEntryTooLarge},
		{name: "more content than the header says", entry: zipEntry{name: "a", content: []byte("12345"), declaredSize: 2}, limit: 4, wantErr: zip.ErrFormat},
		{name: "absent", entry: zipEntry{name: "b"}, limit: 5, wantErr: errNotInZip},
	}
	for _, tc := range tcs {
		t.Run(tc.name, func(t *testing.T) {
			raw := zipBytes(t, []zipEntry{tc.entry})
			r, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
			if err != nil {
				t.Fatal(err)
			}
			got, err := readEntry(r.File, "a", tc.limit)
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("got error %v, want %v", err, tc.wantErr)
			}
			if tc.wantErr == nil && !bytes.Equal(got, tc.entry.content) {
				t.Errorf("got %q, want %q", got, tc.entry.content)
			}
			if tc.wantErr != nil && got != nil {
				t.Errorf("got content %q together with an error", got)
			}
		})
	}
}

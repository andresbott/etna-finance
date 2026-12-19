package backup

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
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
				loop.ParentId = loop.ID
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

// An old backup has no case studies, schedules or attachments.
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
		return readZipEntries(t, path)
	}()
	tcs := []struct {
		name     string
		remove   []string
		wantText string // empty for no error
	}{
		{name: "no schedules", remove: []string{schedulesFile}},
		{name: "no case studies", remove: []string{caseStudiesFile}},
		{name: "no optional entry", remove: []string{schedulesFile, caseStudiesFile, attachmentsFile}},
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

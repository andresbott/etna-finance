package backup

import (
	"bytes"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	"golang.org/x/text/currency"

	"github.com/andresbott/etna/internal/accounting"
	"github.com/andresbott/etna/internal/toolsdata"
)

var testJpeg = append([]byte{0xFF, 0xD8, 0xFF, 0xE0}, make([]byte, 50)...)

// mustExec runs a raw SQL statement to damage the data in a way that the stores do not allow.
func (s scheduleTestStores) mustExec(t *testing.T, sql string, args ...any) {
	t.Helper()
	if err := s.db.Exec(sql, args...).Error; err != nil {
		t.Fatal(err)
	}
}

// addAttachment stores a file and returns its ID.
func (s scheduleTestStores) addAttachment(t *testing.T, name string) uint {
	t.Helper()
	id, err := s.filestore.SaveRaw(t.Context(), getDate("2024-01-01"), testJpeg, name, "image/jpeg")
	if err != nil {
		t.Fatal(err)
	}
	return id
}

// addIncomes creates an account and one income per description, and returns the IDs of the incomes.
func (s scheduleTestStores) addIncomes(t *testing.T, descriptions ...string) []uint {
	t.Helper()
	ctx := t.Context()
	provider, err := s.accounting.CreateAccountProvider(ctx, accounting.AccountProvider{Name: "bank"})
	if err != nil {
		t.Fatal(err)
	}
	account, err := s.accounting.CreateAccount(ctx, accounting.Account{
		AccountProviderID: provider, Name: "cash", Currency: currency.EUR, Type: accounting.CashAccountType,
	})
	if err != nil {
		t.Fatal(err)
	}
	ids := make([]uint, len(descriptions))
	for i, d := range descriptions {
		ids[i], err = s.accounting.CreateTransaction(ctx, accounting.Income{
			Description: d, Amount: 10, AccountID: account, Date: getDate("2024-02-03"),
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	return ids
}

func TestExportMissingAttachment(t *testing.T) {
	tcs := []struct {
		name string
		// damage gets the ID and the path of the attachment
		damage   func(t *testing.T, s scheduleTestStores, id uint, path string)
		wantName string
		wantText string // part of the error message besides the entry; "PATH" stands for the file path
	}{
		{
			name: "file deleted",
			damage: func(t *testing.T, _ scheduleTestStores, _ uint, path string) {
				t.Helper()
				if err := os.Remove(path); err != nil {
					t.Fatal(err)
				}
			},
			wantName: "lost.jpg",
			wantText: "PATH",
		},
		{
			name: "file not readable",
			damage: func(t *testing.T, _ scheduleTestStores, _ uint, path string) {
				t.Helper()
				if err := errors.Join(os.Remove(path), os.Mkdir(path, 0o700)); err != nil {
					t.Fatal(err)
				}
			},
			wantName: "lost.jpg",
			wantText: "PATH",
		},
		{
			name: "path outside the attachments directory",
			damage: func(t *testing.T, s scheduleTestStores, id uint, _ string) {
				t.Helper()
				s.mustExec(t, "UPDATE db_attachments SET storage_path = '../../x.jpg' WHERE id = ?", id)
			},
			wantName: "lost.jpg",
			wantText: "path traversal detected",
		},
		{
			name: "no record",
			damage: func(t *testing.T, s scheduleTestStores, id uint, _ string) {
				t.Helper()
				s.mustExec(t, "DELETE FROM db_attachments WHERE id = ?", id)
			},
			wantText: "attachment not found",
		},
	}
	for _, tc := range tcs {
		t.Run(tc.name, func(t *testing.T) {
			ctx := t.Context()
			dsn := strings.ReplaceAll(tc.name, " ", "_")
			src := newScheduleTestStores(t, "file:missingSrc_"+dsn+"?mode=memory&cache=shared")

			lost, path := src.addMissingAttachmentData(t)
			tc.damage(t, src, lost, path)

			dir := t.TempDir()
			target := filepath.Join(dir, "backup.zip")
			err := ExportToFile(ctx, src.stores(), target)
			var incomplete *IncompleteError
			if !errors.As(err, &incomplete) {
				t.Fatalf("got error %v, want an IncompleteError", err)
			}
			if incomplete.ZipFile != target {
				t.Errorf("got zip file %q, want %q", incomplete.ZipFile, target)
			}
			if len(incomplete.Missing) != 2 {
				t.Fatalf("got %d missing attachments, want one for each of the 2 incomes: %v", len(incomplete.Missing), incomplete.Missing)
			}
			for _, m := range incomplete.Missing {
				if m.ID != lost || m.OriginalName != tc.wantName {
					t.Errorf("got missing attachment %d %q, want %d %q", m.ID, m.OriginalName, lost, tc.wantName)
				}
			}
			for _, want := range []string{
				target, `(2024-02-03, "salary")`, `(2024-02-03, "bonus")`,
				strings.ReplaceAll(tc.wantText, "PATH", path), MissingAttachmentHint,
			} {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("the error does not contain %q: %v", want, err)
				}
			}

			if got := dirEntries(t, dir); len(got) != 1 || got[0] != "backup.zip" {
				t.Errorf("got files %v, want only backup.zip", got)
			}
			dst := newScheduleTestStores(t, "file:missingDst_"+dsn+"?mode=memory&cache=shared")
			checkIncompleteRestore(t, dst, target)
		})
	}
}

// A file of another size is reported, but the backup keeps it: the user may have replaced it on purpose.
func TestExportAttachmentWithWrongSize(t *testing.T) {
	tcs := []struct {
		name    string
		content []byte
	}{
		{name: "empty", content: []byte{}},
		{name: "shorter", content: testJpeg[:20]},
		{name: "longer", content: append(bytes.Clone(testJpeg), "more"...)},
	}
	for _, tc := range tcs {
		t.Run(tc.name, func(t *testing.T) {
			ctx := t.Context()
			src := newScheduleTestStores(t, "file:wrongSizeSrc_"+tc.name+"?mode=memory&cache=shared")
			id, path := src.addMissingAttachmentData(t)
			if err := os.WriteFile(path, tc.content, 0o600); err != nil {
				t.Fatal(err)
			}

			target := filepath.Join(t.TempDir(), "backup.zip")
			err := ExportToFile(ctx, src.stores(), target)
			var incomplete *IncompleteError
			if !errors.As(err, &incomplete) {
				t.Fatalf("got error %v, want an IncompleteError", err)
			}
			if len(incomplete.Missing) != 2 {
				t.Errorf("got %d reported attachments, want one for each of the 2 incomes: %v", len(incomplete.Missing), incomplete.Missing)
			}
			reason := fmt.Sprintf(`(2024-02-03, "bonus"): the file has %d bytes instead of %d`, len(tc.content), len(testJpeg))
			if !strings.Contains(err.Error(), reason) {
				t.Errorf("the error does not contain %q: %v", reason, err)
			}

			dst := newScheduleTestStores(t, "file:wrongSizeDst_"+tc.name+"?mode=memory&cache=shared")
			var logs bytes.Buffer
			if err := Import(ctx, dst.stores(), target, slog.New(slog.NewTextHandler(&logs, nil))); err != nil {
				t.Fatalf("the backup does not restore: %v", err)
			}
			wantLog := fmt.Sprintf("id=%d name=lost.jpg bytes=%d expected_bytes=%d", id, len(tc.content), len(testJpeg))
			if got := logs.String(); strings.Count(got, "level=WARN") != 1 || !strings.Contains(got, wantLog) {
				t.Errorf("got log %q, want one warning with %q", got, wantLog)
			}

			wantFiles := []string{string(tc.content), string(testJpeg)}
			slices.Sort(wantFiles)
			if diff := cmp.Diff(wantFiles, slices.Sorted(maps.Values(dst.files(t)))); diff != "" {
				t.Errorf("unexpected attachment files (-want +got):\n%s", diff)
			}
			txs, _, err := dst.accounting.ListTransactions(ctx, accounting.ListOpts{EndDate: dataFuture()})
			if err != nil {
				t.Fatal(err)
			}
			for _, tx := range txs {
				if income, ok := tx.(accounting.Income); !ok || income.AttachmentID == nil {
					t.Errorf("got %+v, want an income with its attachment", tx)
				}
			}
			// The restore stores the size of the file, so the next backup is complete
			if err := ExportToFile(ctx, dst.stores(), filepath.Join(t.TempDir(), "next.zip")); err != nil {
				t.Errorf("unexpected error of the next backup: %v", err)
			}
		})
	}
}

// addMissingAttachmentData adds two incomes that share an attachment, and a case study with another one.
// It returns the ID and the path of the shared attachment.
func (s scheduleTestStores) addMissingAttachmentData(t *testing.T) (uint, string) {
	t.Helper()
	ctx := t.Context()
	incomes := s.addIncomes(t, "salary", "bonus")
	shared := s.addAttachment(t, "lost.jpg")
	good := s.addAttachment(t, "good.jpg")
	for _, id := range incomes {
		if err := s.accounting.SetAttachmentID(ctx, id, &shared); err != nil {
			t.Fatal(err)
		}
	}
	study, err := s.toolsdata.Create(ctx, toolsdata.CaseStudy{ToolType: "buy_vs_rent", Name: "house"})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.toolsdata.SetAttachmentID(ctx, study.ToolType, study.ID, &good); err != nil {
		t.Fatal(err)
	}
	path, err := s.filestore.GetFilePath(ctx, shared)
	if err != nil {
		t.Fatal(err)
	}
	return shared, path
}

// checkIncompleteRestore restores a backup of the data of addMissingAttachmentData without the shared
// attachment, and expects everything else back.
func checkIncompleteRestore(t *testing.T, dst scheduleTestStores, zipFile string) {
	t.Helper()
	ctx := t.Context()
	if err := Import(ctx, dst.stores(), zipFile, nil); err != nil {
		t.Fatalf("the incomplete backup does not restore: %v", err)
	}
	txs, _, err := dst.accounting.ListTransactions(ctx, accounting.ListOpts{EndDate: dataFuture()})
	if err != nil {
		t.Fatal(err)
	}
	if len(txs) != 2 {
		t.Errorf("got %d transactions after the restore, want 2", len(txs))
	}
	for _, tx := range txs {
		if income, ok := tx.(accounting.Income); !ok || income.AttachmentID != nil {
			t.Errorf("got %+v, want an income without an attachment", tx)
		}
	}
	studies, err := dst.toolsdata.ListAll(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(studies) != 1 || studies[0].AttachmentID == nil {
		t.Errorf("the case study lost its attachment: %+v", studies)
	}
}

// A case study with a missing attachment is named too, and so is any attachment when there is no file store.
func TestExportMissingAttachmentOfCaseStudy(t *testing.T) {
	ctx := t.Context()
	src := newScheduleTestStores(t, "file:missingCaseStudy?mode=memory&cache=shared")
	study, err := src.toolsdata.Create(ctx, toolsdata.CaseStudy{ToolType: "buy_vs_rent", Name: "house"})
	if err != nil {
		t.Fatal(err)
	}
	id := src.addAttachment(t, "plan.jpg")
	if err := src.toolsdata.SetAttachmentID(ctx, study.ToolType, study.ID, &id); err != nil {
		t.Fatal(err)
	}
	src.filestore = nil

	err = ExportToFile(ctx, src.stores(), filepath.Join(t.TempDir(), "backup.zip"))
	var incomplete *IncompleteError
	if !errors.As(err, &incomplete) {
		t.Fatalf("got error %v, want an IncompleteError", err)
	}
	if want := `case study 1 (buy_vs_rent, "house"): attachments are not configured`; !strings.Contains(err.Error(), want) {
		t.Errorf("the error does not contain %q: %v", want, err)
	}
}

func TestExportErrorLeavesNoFile(t *testing.T) {
	tcs := []struct {
		name     string
		damage   func(t *testing.T, s scheduleTestStores, incomes []uint)
		wantText string
	}{
		{
			name: "unknown transaction type",
			damage: func(t *testing.T, s scheduleTestStores, incomes []uint) {
				t.Helper()
				s.mustExec(t, "UPDATE db_transactions SET type = ? WHERE id = ?", accounting.LoanTransaction, incomes[1])
			},
			wantText: "transaction 2 has the unknown type 8",
		},
		{
			name: "database error while reading transactions",
			damage: func(t *testing.T, s scheduleTestStores, _ []uint) {
				t.Helper()
				s.mustExec(t, "DROP TABLE db_trades")
			},
			wantText: "failed to list transactions",
		},
		{
			name: "database error while reading an attachment",
			damage: func(t *testing.T, s scheduleTestStores, _ []uint) {
				t.Helper()
				s.mustExec(t, "DROP TABLE db_attachments")
			},
			wantText: "failed to write attachment 1: querying attachment",
		},
	}
	for _, tc := range tcs {
		t.Run(tc.name, func(t *testing.T) {
			ctx := t.Context()
			src := newScheduleTestStores(t, "file:exportErr_"+strings.ReplaceAll(tc.name, " ", "_")+"?mode=memory&cache=shared")
			incomes := src.addIncomes(t, "salary", "bonus")
			id := src.addAttachment(t, "a.jpg")
			if err := src.accounting.SetAttachmentID(ctx, incomes[0], &id); err != nil {
				t.Fatal(err)
			}
			tc.damage(t, src, incomes)

			dir := t.TempDir()
			err := ExportToFile(ctx, src.stores(), filepath.Join(dir, "backup.zip"))
			if err == nil {
				t.Fatal("expected an error, got nil")
			}
			var incomplete *IncompleteError
			if errors.As(err, &incomplete) {
				t.Errorf("got an IncompleteError, want an error without a zip: %v", err)
			}
			if !strings.Contains(err.Error(), tc.wantText) {
				t.Errorf("the error does not contain %q: %v", tc.wantText, err)
			}
			if got := dirEntries(t, dir); len(got) != 0 {
				t.Errorf("the failed backup left files behind: %v", got)
			}
		})
	}
}

// A transaction without its account cannot be restored, so the export leaves it out on purpose.
func TestExportSkipsTransactionWithoutAccount(t *testing.T) {
	src := newScheduleTestStores(t, "file:exportNoAccount?mode=memory&cache=shared")
	incomes := src.addIncomes(t, "orphan", "salary")
	src.mustExec(t, "UPDATE db_entries SET account_id = 0 WHERE transaction_id = ?", incomes[0])

	target := filepath.Join(t.TempDir(), "backup.zip")
	if err := ExportToFile(t.Context(), src.stores(), target); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	got, err := readFromZip(target)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Transactions) != 1 || got.Transactions[0].Description != "salary" {
		t.Errorf("got transactions %+v, want only the salary", got.Transactions)
	}
}

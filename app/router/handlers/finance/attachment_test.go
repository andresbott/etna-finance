package finance

import (
	"bytes"
	"errors"
	"io"
	"io/fs"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"golang.org/x/text/currency"
	"gorm.io/gorm"

	"github.com/andresbott/etna/internal/accounting"
	"github.com/andresbott/etna/internal/filestore"
)

const pdfContent = "%PDF-1.4 first"

// uploadHandler returns a handler with one transaction, which accepts files of at most 100 bytes, and their folder.
func uploadHandler(t *testing.T) (*Handler, *gorm.DB, string) {
	t.Helper()
	h, db := newTestHandler(t)
	dir := filepath.Join(t.TempDir(), "attachments")
	files, err := filestore.New(db, dir, 100)
	if err != nil {
		t.Fatal(err)
	}
	h.FileStore = files
	if _, err := h.Store.CreateAccountProvider(t.Context(), accounting.AccountProvider{Name: "p"}); err != nil {
		t.Fatal(err)
	}
	account := accounting.Account{Name: "a", Currency: currency.USD, Type: accounting.CashAccountType, AccountProviderID: 1}
	if _, err := h.Store.CreateAccount(t.Context(), account); err != nil {
		t.Fatal(err)
	}
	income := accounting.Income{Description: "i", Amount: 1, AccountID: 1, Date: getTime("2025-03-01 00:00:00")}
	if _, err := h.Store.CreateTransaction(t.Context(), income); err != nil {
		t.Fatal(err)
	}
	return h, db, dir
}

// uploadRequest returns a request with a form that has one file.
func uploadRequest(t *testing.T, field, name, content string) *http.Request {
	t.Helper()
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	file, err := form.CreateFormFile(field, name)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.WriteString(file, content); err != nil {
		t.Fatal(err)
	}
	if err := form.Close(); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/", &body)
	req.Header.Set("Content-Type", form.FormDataContentType())
	return req
}

// storedFiles returns the content of every file in the folder of the attachments, by its folder.
func storedFiles(t *testing.T, dir string) map[string][]string {
	t.Helper()
	out := map[string][]string{}
	err := filepath.WalkDir(dir, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		content, err := os.ReadFile(path) //nolint:gosec // G304: the path is below the temp folder of the test
		if err != nil {
			return err
		}
		month, err := filepath.Rel(dir, filepath.Dir(path))
		out[month] = append(out[month], string(content))
		return err
	})
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	return out
}

// checkFiles checks that the handler serves the content, and that the folder has no other file. An empty content means
// that there is no file.
func checkFiles(t *testing.T, h *Handler, dir, content, missing string) {
	t.Helper()
	files := storedFiles(t, dir)
	if content == "" {
		if len(files) != 0 {
			t.Errorf("got files %q, want none", files)
		}
		checkAnswer(t, h.GetAttachment(1), httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", nil), http.StatusNotFound, missing)
		return
	}
	if len(files) != 1 || len(files["2025/03"]) != 1 || files["2025/03"][0] != content {
		t.Errorf("got files %q, want only %q in 2025/03, the month of the transaction", files, content)
	}
	rec := httptest.NewRecorder()
	h.GetAttachment(1).ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", nil))
	if rec.Code != http.StatusOK || rec.Body.String() != content || rec.Header().Get("Content-Type") != "application/pdf" {
		t.Errorf("got %d %s %q, want the PDF %q", rec.Code, rec.Header().Get("Content-Type"), rec.Body.String(), content)
	}
}

// recordChanges returns the list of changes of the attachments in the database, which grows with every change.
func recordChanges(t *testing.T, db *gorm.DB) *[]string {
	t.Helper()
	var changes []string
	record := func(change string) func(*gorm.DB) {
		return func(tx *gorm.DB) {
			if tx.Statement.Table == "db_attachments" {
				changes = append(changes, change)
			}
		}
	}
	if err := errors.Join(
		db.Callback().Create().After("gorm:create").Register("test:record", record("save")),
		db.Callback().Delete().After("gorm:delete").Register("test:record", record("delete")),
	); err != nil {
		t.Fatal(err)
	}
	return &changes
}

func TestUploadAttachment(t *testing.T) {
	h, db, dir := uploadHandler(t)
	changes := recordChanges(t, db)
	checkAnswer(t, h.UploadAttachment(1), uploadRequest(t, "file", "a.pdf", pdfContent), http.StatusOK,
		`{"id":1,"originalName":"a.pdf","mimeType":"application/pdf","fileSize":14}`)
	checkFiles(t, h, dir, pdfContent, "")

	const second = pdfContent + " and second"
	checkAnswer(t, h.UploadAttachment(1), uploadRequest(t, "file", "b.pdf", second), http.StatusOK,
		`{"id":2,"originalName":"b.pdf","mimeType":"application/pdf","fileSize":25}`)
	checkFiles(t, h, dir, second, "")
	// the old file goes first, see TestUploadAttachment_Refused
	if want := []string{"save", "delete", "save"}; !slices.Equal(*changes, want) {
		t.Errorf("got changes %v, want %v", *changes, want)
	}
}

// The handler deletes the old file before it saves the new one, so a file that the store refuses costs the old one.
// TODO: this is a known bug. Keep the old file when it is fixed.
func TestUploadAttachment_Refused(t *testing.T) {
	for _, tc := range []struct {
		name                 string
		field, content, want string
		saves                bool // the request reaches the file store
	}{
		{name: "no form", want: "unable to parse multipart form: request Content-Type isn't multipart/form-data"},
		{name: "request too large", field: "file", content: strings.Repeat("x", 32<<20), want: "unable to parse multipart form: http: request body too large"},
		{name: "wrong field", field: "other", content: pdfContent, want: "unable to read file from form: http: no such file"},
		{name: "wrong type", field: "file", content: "text", want: "file type not allowed", saves: true},
		{name: "file too large", field: "file", content: pdfContent + strings.Repeat("x", 100), want: "file too large", saves: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			request := func() *http.Request {
				if tc.field == "" {
					return httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/", strings.NewReader("x"))
				}
				return uploadRequest(t, tc.field, "b.pdf", tc.content)
			}
			h, _, dir := uploadHandler(t)
			checkAnswer(t, h.UploadAttachment(1), request(), http.StatusBadRequest, tc.want)
			checkFiles(t, h, dir, "", "no attachment")

			h.UploadAttachment(1).ServeHTTP(httptest.NewRecorder(), uploadRequest(t, "file", "a.pdf", pdfContent))
			checkFiles(t, h, dir, pdfContent, "")
			checkAnswer(t, h.UploadAttachment(1), request(), http.StatusBadRequest, tc.want)
			if tc.saves {
				checkFiles(t, h, dir, "", "attachment file not found")
			} else {
				checkFiles(t, h, dir, pdfContent, "")
			}
		})
	}
}

func TestUploadAttachment_Errors(t *testing.T) {
	noForm := func() *http.Request { return httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/", nil) }
	h, db, dir := uploadHandler(t)
	checkAnswer(t, h.UploadAttachment(99), noForm(), http.StatusNotFound, "transaction not found")

	if err := os.WriteFile(dir, nil, 0o600); err != nil { // a file in the place of the folder
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	h.UploadAttachment(1).ServeHTTP(rec, uploadRequest(t, "file", "a.pdf", pdfContent))
	if rec.Code != http.StatusInternalServerError || !strings.HasPrefix(rec.Body.String(), "unable to save file: ") {
		t.Errorf("got %d %q, want 500 with the error of the store", rec.Code, rec.Body)
	}

	closeDB(t, db)
	rec = httptest.NewRecorder()
	h.UploadAttachment(1).ServeHTTP(rec, noForm())
	if rec.Code != http.StatusInternalServerError || !strings.HasPrefix(rec.Body.String(), "unable to get transaction: ") {
		t.Errorf("got %d %q, want 500 with the error of the database", rec.Code, rec.Body)
	}

	h.FileStore = nil
	checkAnswer(t, h.UploadAttachment(99), noForm(), http.StatusServiceUnavailable, "attachments not configured")
}

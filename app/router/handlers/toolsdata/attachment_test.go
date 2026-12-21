package toolsdata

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

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"github.com/andresbott/etna/internal/filestore"
	"github.com/andresbott/etna/internal/toolsdata"
)

const (
	testTool   = "portfolio-simulator"
	pdfContent = "%PDF-1.4 first"
)

// uploadHandler returns a handler with one case, which accepts files of at most 100 bytes, its database, and the folder of
// the files.
func uploadHandler(t *testing.T) (*Handler, *gorm.DB, string) {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "test.db")), &gorm.Config{Logger: logger.Discard})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })
	store, err := toolsdata.NewStore(db)
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(t.TempDir(), "attachments")
	files, err := filestore.New(db, dir, 100)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.Create(t.Context(), toolsdata.CaseStudy{ToolType: testTool, Name: "c"}); err != nil {
		t.Fatal(err)
	}
	return &Handler{Store: store, FileStore: files}, db, dir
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

func checkAnswer(t *testing.T, handler http.Handler, req *http.Request, wantStatus int, wantBody, wantType string) {
	t.Helper()
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != wantStatus {
		t.Errorf("got status %d, want %d", rec.Code, wantStatus)
	}
	if got := strings.TrimSuffix(rec.Body.String(), "\n"); got != wantBody {
		t.Errorf("got body  %s\nwant body %s", got, wantBody)
	}
	if got := rec.Header().Get("Content-Type"); got != wantType {
		t.Errorf("got content type %q, want %q", got, wantType)
	}
}

const (
	jsonType = "application/json"
	textType = "text/plain; charset=utf-8" // of an error
)

// checkFiles checks that the handler serves the content, and that the folder has no other file. An empty content means
// that there is no file.
func checkFiles(t *testing.T, h *Handler, dir, content, missing string) {
	t.Helper()
	var got, want []string
	err := filepath.WalkDir(dir, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		file, err := os.ReadFile(path) //nolint:gosec // G304: the path is below the temp folder of the test
		got = append(got, string(file))
		return err
	})
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}

	status, body, contentType := http.StatusNotFound, missing, textType
	if content != "" {
		want = []string{content}
		status, body, contentType = http.StatusOK, content, "application/pdf"
	}
	if !slices.Equal(got, want) {
		t.Errorf("got files %q, want %q", got, want)
	}
	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", nil)
	checkAnswer(t, h.GetAttachment(testTool, 1), req, status, body, contentType)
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
	checkAnswer(t, h.UploadAttachment(testTool, 1), uploadRequest(t, "file", "a.pdf", pdfContent), http.StatusOK,
		`{"id":1,"originalName":"a.pdf","mimeType":"application/pdf","fileSize":14}`, jsonType)
	checkFiles(t, h, dir, pdfContent, "")

	const second = pdfContent + " and second"
	checkAnswer(t, h.UploadAttachment(testTool, 1), uploadRequest(t, "file", "b.pdf", second), http.StatusOK,
		`{"id":2,"originalName":"b.pdf","mimeType":"application/pdf","fileSize":25}`, jsonType)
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
			checkAnswer(t, h.UploadAttachment(testTool, 1), request(), http.StatusBadRequest, tc.want, textType)
			checkFiles(t, h, dir, "", "no attachment")

			h.UploadAttachment(testTool, 1).ServeHTTP(httptest.NewRecorder(), uploadRequest(t, "file", "a.pdf", pdfContent))
			checkFiles(t, h, dir, pdfContent, "")
			checkAnswer(t, h.UploadAttachment(testTool, 1), request(), http.StatusBadRequest, tc.want, textType)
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
	checkAnswer(t, h.UploadAttachment(testTool, 99), noForm(), http.StatusNotFound, "case study not found", textType)
	checkAnswer(t, h.UploadAttachment("other", 1), noForm(), http.StatusNotFound, "case study not found", textType)

	if err := os.WriteFile(dir, nil, 0o600); err != nil { // a file in the place of the folder
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	h.UploadAttachment(testTool, 1).ServeHTTP(rec, uploadRequest(t, "file", "a.pdf", pdfContent))
	if rec.Code != http.StatusInternalServerError || !strings.HasPrefix(rec.Body.String(), "unable to save file: ") {
		t.Errorf("got %d %q, want 500 with the error of the store", rec.Code, rec.Body)
	}

	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	if err := sqlDB.Close(); err != nil {
		t.Fatal(err)
	}
	checkAnswer(t, h.UploadAttachment(testTool, 1), noForm(), http.StatusInternalServerError, "unable to get case study: sql: database is closed", textType)

	h.FileStore = nil
	checkAnswer(t, h.UploadAttachment(testTool, 99), noForm(), http.StatusServiceUnavailable, "attachments not configured", textType)
}

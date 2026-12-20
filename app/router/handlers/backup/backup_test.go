package backup

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/glebarez/sqlite"
	"github.com/google/go-cmp/cmp"
	"github.com/google/go-cmp/cmp/cmpopts"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"github.com/andresbott/etna/app/adapter"
	"github.com/andresbott/etna/internal/accounting"
	"github.com/andresbott/etna/internal/backup"
	"github.com/andresbott/etna/internal/csvimport"
	"github.com/andresbott/etna/internal/filestore"
	"github.com/andresbott/etna/internal/marketdata"
	"github.com/andresbott/etna/internal/toolsdata"
)

func TestHandler_List(t *testing.T) {
	// Prepare temporary directories and files
	tempDir := t.TempDir()
	zipFile1 := filepath.Join(tempDir, "file1.zip")
	zipFile2 := filepath.Join(tempDir, "file2.ZIP")    // test case-insensitive
	txtFile := filepath.Join(tempDir, "file3.txt")     // should be ignored
	tmpFile := filepath.Join(tempDir, "file4.zip.tmp") // a backup that is not complete

	// Create fake files
	_ = os.WriteFile(zipFile1, []byte("dummy1"), 0o600)
	_ = os.WriteFile(zipFile2, []byte("dummy2"), 0o600)
	_ = os.WriteFile(txtFile, []byte("dummy3"), 0o600)
	_ = os.WriteFile(tmpFile, []byte("dummy4"), 0o600)

	// Make file1 newer than file2 so the date sort yields [file1, file2].
	now := time.Now()
	_ = os.Chtimes(zipFile1, now, now)
	_ = os.Chtimes(zipFile2, now.Add(-time.Minute), now.Add(-time.Minute))

	// Invalid directory for error case
	invalidDir := "/path/does/not/exist"

	tcs := []struct {
		name        string
		destination string
		expectCode  int
		expectErr   string
		want        listResponse
	}{
		{
			name:        "directory with zip files",
			destination: tempDir,
			expectCode:  http.StatusOK,
			want: listResponse{
				Files: []listPayload{
					{ID: hashFilename("file1.zip"), Filename: "file1.zip", Size: 6},
					{ID: hashFilename("file2.ZIP"), Filename: "file2.ZIP", Size: 6},
				},
			},
		},
		{
			name:        "empty directory",
			destination: t.TempDir(),
			expectCode:  http.StatusOK,
			want:        listResponse{Files: []listPayload{}},
		},
		{
			name:        "invalid directory",
			destination: invalidDir,
			expectCode:  http.StatusInternalServerError,
			expectErr:   "failed to read directory: ",
		},
	}

	for _, tc := range tcs {
		t.Run(tc.name, func(t *testing.T) {
			h := &Handler{Destination: tc.destination}

			recorder := httptest.NewRecorder()
			req, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, "/files", nil)
			handler := h.List()
			handler.ServeHTTP(recorder, req)

			if tc.expectErr != "" {
				if status := recorder.Code; status != tc.expectCode {
					t.Errorf("wrong status code: got %v want %v", status, tc.expectCode)
				}
				respText, err := io.ReadAll(recorder.Body)
				if err != nil {
					t.Fatal(err)
				}
				if !strings.Contains(string(respText), tc.expectErr) {
					t.Errorf("unexpected error message: got \"%s\", want substring \"%s\"", string(respText), tc.expectErr)
				}
			} else {
				if status := recorder.Code; status != tc.expectCode {
					t.Errorf("wrong status code: got %v want %v", status, tc.expectCode)
				}

				got := listResponse{}
				if err := json.NewDecoder(recorder.Body).Decode(&got); err != nil {
					t.Fatal(err)
				}

				// Modified is the filesystem mod time (dynamic); assert the rest of the shape.
				if diff := cmp.Diff(got, tc.want, cmpopts.IgnoreFields(listPayload{}, "Modified")); diff != "" {
					t.Errorf("unexpected response (-want +got):\n%s", diff)
				}
			}
		})
	}
}

func TestHandler_List_SortedByDate(t *testing.T) {
	tempDir := t.TempDir()
	older := filepath.Join(tempDir, "aaa.zip") // alphabetically first but older
	newer := filepath.Join(tempDir, "zzz.zip") // alphabetically last but newer
	_ = os.WriteFile(older, []byte("x"), 0o600)
	_ = os.WriteFile(newer, []byte("y"), 0o600)

	now := time.Now()
	_ = os.Chtimes(older, now.Add(-time.Hour), now.Add(-time.Hour))
	_ = os.Chtimes(newer, now, now)

	h := &Handler{Destination: tempDir}
	rec := httptest.NewRecorder()
	req, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, "/files", nil)
	h.List().ServeHTTP(rec, req)

	var got listResponse
	if err := json.NewDecoder(rec.Body).Decode(&got); err != nil {
		t.Fatal(err)
	}
	if len(got.Files) != 2 {
		t.Fatalf("expected 2 files, got %d", len(got.Files))
	}
	if got.Files[0].Filename != "zzz.zip" || got.Files[1].Filename != "aaa.zip" {
		t.Errorf("expected newest-first [zzz.zip, aaa.zip], got [%s, %s]",
			got.Files[0].Filename, got.Files[1].Filename)
	}
	// Modified must be propagated into the payload, newest first.
	if got.Files[0].Modified.IsZero() || got.Files[1].Modified.IsZero() {
		t.Fatalf("Modified not populated: [%v, %v]", got.Files[0].Modified, got.Files[1].Modified)
	}
	if !got.Files[0].Modified.After(got.Files[1].Modified) {
		t.Errorf("expected Files[0].Modified after Files[1].Modified, got [%v, %v]",
			got.Files[0].Modified, got.Files[1].Modified)
	}
}

func TestHandler_Delete(t *testing.T) {
	// Prepare temporary directory and files
	tempDir := t.TempDir()
	zipFile := filepath.Join(tempDir, "file1.zip")
	nonZipFile := filepath.Join(tempDir, "file2.txt")

	_ = os.WriteFile(zipFile, []byte("dummy"), 0o600)
	_ = os.WriteFile(nonZipFile, []byte("dummy"), 0o600)

	validID := hashFilename("file1.zip")
	invalidID := "nonexistent"

	// Non-existent directory for error case
	invalidDir := "/path/does/not/exist"

	tcs := []struct {
		name        string
		destination string
		id          string
		expectCode  int
		expectErr   string
	}{
		{
			name:        "successful deletion",
			destination: tempDir,
			id:          validID,
			expectCode:  http.StatusOK,
		},
		{
			name:        "file not found",
			destination: tempDir,
			id:          invalidID,
			expectCode:  http.StatusNotFound,
			expectErr:   "file with id nonexistent not found",
		},
		{
			name:        "invalid directory",
			destination: invalidDir,
			id:          validID,
			expectCode:  http.StatusInternalServerError,
			expectErr:   "failed to read directory",
		},
	}

	for _, tc := range tcs {
		t.Run(tc.name, func(t *testing.T) {
			h := &Handler{Destination: tc.destination}

			recorder := httptest.NewRecorder()
			req, _ := http.NewRequestWithContext(t.Context(), http.MethodDelete, "/files/"+tc.id, nil)
			handler := h.Delete(tc.id)
			handler.ServeHTTP(recorder, req)

			if status := recorder.Code; status != tc.expectCode {
				t.Errorf("wrong status code: got %v want %v", status, tc.expectCode)
			}

			if tc.expectErr != "" {
				body, err := io.ReadAll(recorder.Body)
				if err != nil {
					t.Fatal(err)
				}
				if !strings.Contains(string(body), tc.expectErr) {
					t.Errorf("unexpected error message: got %q want substring %q", string(body), tc.expectErr)
				}
			} else if tc.name == "successful deletion" {
				// Ensure the file was actually deleted on successful deletion
				if _, err := os.Stat(zipFile); !os.IsNotExist(err) {
					t.Errorf("expected file to be deleted, but it still exists")
				}
			}
		})
	}
}

func TestHandler_Download(t *testing.T) {
	tcs := []struct {
		name       string
		filename   string
		expectCode int
		expectErr  string
	}{
		{
			name:       "successful download",
			filename:   "backup.zip",
			expectCode: http.StatusOK,
		},
		{
			name:       "file not found",
			filename:   "nonexistent",
			expectCode: http.StatusNotFound,
			expectErr:  "file not found",
		},
	}

	for _, tc := range tcs {
		t.Run(tc.name, func(t *testing.T) {
			tempDir := t.TempDir()

			fileName := "backup.zip"
			filePath := filepath.Join(tempDir, fileName)
			if err := os.WriteFile(filePath, []byte("test content"), 0o600); err != nil {
				t.Fatalf("failed to create test file: %v", err)
			}
			fileID := hashFilename(tc.filename)

			h := &Handler{Destination: tempDir}

			recorder := httptest.NewRecorder()
			req, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, "/download/"+fileID, nil)

			handler := h.Download(fileID)
			handler.ServeHTTP(recorder, req)

			if recorder.Code != tc.expectCode {
				t.Fatalf("unexpected status code: got %v, want %v", recorder.Code, tc.expectCode)
			}

			if tc.expectErr != "" {
				body, _ := io.ReadAll(recorder.Body)
				if !strings.Contains(string(body), tc.expectErr) {
					t.Errorf("unexpected error message: got %q, want substring %q", string(body), tc.expectErr)
				}
			} else {
				// Successful download: check headers and content
				contentDisposition := recorder.Header().Get("Content-Disposition")
				if !strings.Contains(contentDisposition, "attachment") {
					t.Errorf("missing or incorrect Content-Disposition header: %s", contentDisposition)
				}

				contentType := recorder.Header().Get("Content-Type")
				if contentType != "application/zip" {
					t.Errorf("expected Content-Type application/zip, got %s", contentType)
				}

				body, _ := io.ReadAll(recorder.Body)
				if string(body) != "test content" {
					t.Errorf("unexpected file content: %s", string(body))
				}
			}
		})
	}
}

func TestHandler_RestoreUpload(t *testing.T) {
	tcs := []struct {
		name       string
		setupStore func() *accounting.Store
		setupFile  func(t *testing.T) (filename string, content []byte)
		expectCode int
		expectErr  string
	}{
		{
			name: "successful restore",
			setupStore: func() *accounting.Store {
				db, err := gorm.Open(sqlite.Open("file::memory:?cache=shared"), &gorm.Config{
					Logger: logger.Discard,
				})
				if err != nil {
					t.Fatalf("unable to connect to sqlite: %v", err)
				}
				store, err := accounting.NewStore(db, nil)
				if err != nil {
					t.Fatalf("unable to create store: %v", err)
				}
				return store
			},
			setupFile: func(t *testing.T) (string, []byte) {
				t.Helper()
				return "backup-v1.zip", generateTestBackup(t)
			},
			expectCode: http.StatusOK,
		},
		{
			name: "non-zip file rejected",
			setupStore: func() *accounting.Store {
				db, err := gorm.Open(sqlite.Open("file::memory:?cache=shared"), &gorm.Config{
					Logger: logger.Discard,
				})
				if err != nil {
					t.Fatalf("unable to connect to sqlite: %v", err)
				}
				store, err := accounting.NewStore(db, nil)
				if err != nil {
					t.Fatalf("unable to create store: %v", err)
				}
				return store
			},
			setupFile: func(_ *testing.T) (string, []byte) {
				return "backup.txt", []byte("not a zip file")
			},
			expectCode: http.StatusBadRequest,
			expectErr:  "only .zip files are allowed",
		},
		{
			name: "invalid backup file",
			setupStore: func() *accounting.Store {
				db, err := gorm.Open(sqlite.Open("file::memory:?cache=shared"), &gorm.Config{
					Logger: logger.Discard,
				})
				if err != nil {
					t.Fatalf("unable to connect to sqlite: %v", err)
				}
				store, err := accounting.NewStore(db, nil)
				if err != nil {
					t.Fatalf("unable to create store: %v", err)
				}
				return store
			},
			setupFile: func(_ *testing.T) (string, []byte) {
				return "invalid.zip", []byte("not a valid zip")
			},
			expectCode: http.StatusBadRequest,
			expectErr:  "failed to restore backup: invalid backup file: failed to open zip",
		},
	}

	for _, tc := range tcs {
		t.Run(tc.name, func(t *testing.T) {
			tempDir := t.TempDir()
			h := &Handler{
				Destination:    tempDir,
				DB:             newTestDB(t),
				Store:          tc.setupStore(),
				MdStore:        newTestMdStore(t),
				CsvStore:       newTestCsvStore(t),
				ToolsDataStore: newTestToolsDataStore(t),
			}

			filename, content := tc.setupFile(t)

			// Create multipart form
			body := &strings.Builder{}
			writer := createMultipartForm(t, body, filename, content)
			contentType := writer.FormDataContentType()

			recorder := httptest.NewRecorder()
			req := httptest.NewRequestWithContext(t.Context(), "POST", "/restore", strings.NewReader(body.String()))
			req.Header.Set("Content-Type", contentType)

			handler := h.RestoreUpload()
			handler.ServeHTTP(recorder, req)

			if recorder.Code != tc.expectCode {
				t.Errorf("wrong status code: got %v want %v", recorder.Code, tc.expectCode)
				respBody, _ := io.ReadAll(recorder.Body)
				t.Logf("response body: %s", string(respBody))
			}

			if tc.expectErr != "" {
				body, err := io.ReadAll(recorder.Body)
				if err != nil {
					t.Fatal(err)
				}
				if !strings.Contains(string(body), tc.expectErr) {
					t.Errorf("unexpected error message: got %q want substring %q", string(body), tc.expectErr)
				}
			} else {
				// On success, verify that a restore file was created
				files, err := os.ReadDir(tempDir)
				if err != nil {
					t.Fatal(err)
				}

				found := false
				for _, f := range files {
					if strings.HasPrefix(f.Name(), "restore-") && strings.HasSuffix(f.Name(), ".zip") {
						found = true
						break
					}
				}
				if !found {
					t.Errorf("uploaded restore file not found in destination")
				}
			}
		})
	}
}

func TestHandler_RestoreFromExisting(t *testing.T) {
	tcs := []struct {
		name       string
		setupStore func() *accounting.Store
		setupFile  func(t *testing.T, dir string) (filename, id string)
		expectCode int
		expectErr  string
	}{
		{
			name: "successful restore from existing",
			setupStore: func() *accounting.Store {
				db, err := gorm.Open(sqlite.Open("file::memory:?cache=shared"), &gorm.Config{
					Logger: logger.Discard,
				})
				if err != nil {
					t.Fatalf("unable to connect to sqlite: %v", err)
				}
				store, err := accounting.NewStore(db, nil)
				if err != nil {
					t.Fatalf("unable to create store: %v", err)
				}
				return store
			},
			setupFile: func(t *testing.T, dir string) (string, string) {
				t.Helper()
				content := generateTestBackup(t)
				filename := "backup-existing.zip"
				filePath := filepath.Join(dir, filename)
				if err := os.WriteFile(filePath, content, 0o600); err != nil {
					t.Fatalf("failed to create test file: %v", err)
				}
				return filename, hashFilename(filename)
			},
			expectCode: http.StatusOK,
		},
		{
			name: "backup file not found",
			setupStore: func() *accounting.Store {
				db, err := gorm.Open(sqlite.Open("file::memory:?cache=shared"), &gorm.Config{
					Logger: logger.Discard,
				})
				if err != nil {
					t.Fatalf("unable to connect to sqlite: %v", err)
				}
				store, err := accounting.NewStore(db, nil)
				if err != nil {
					t.Fatalf("unable to create store: %v", err)
				}
				return store
			},
			setupFile: func(_ *testing.T, _ string) (string, string) {
				return "", "nonexistent-id"
			},
			expectCode: http.StatusNotFound,
			expectErr:  "backup file with id nonexistent-id not found",
		},
		{
			name: "invalid backup content",
			setupStore: func() *accounting.Store {
				db, err := gorm.Open(sqlite.Open("file::memory:?cache=shared"), &gorm.Config{
					Logger: logger.Discard,
				})
				if err != nil {
					t.Fatalf("unable to connect to sqlite: %v", err)
				}
				store, err := accounting.NewStore(db, nil)
				if err != nil {
					t.Fatalf("unable to create store: %v", err)
				}
				return store
			},
			setupFile: func(t *testing.T, dir string) (string, string) {
				t.Helper()
				filename := "corrupt-backup.zip"
				filePath := filepath.Join(dir, filename)
				if err := os.WriteFile(filePath, []byte("not a valid zip"), 0o600); err != nil {
					t.Fatalf("failed to create test file: %v", err)
				}
				return filename, hashFilename(filename)
			},
			expectCode: http.StatusBadRequest,
			expectErr:  "failed to restore backup: invalid backup file: failed to open zip",
		},
	}

	for _, tc := range tcs {
		t.Run(tc.name, func(t *testing.T) {
			tempDir := t.TempDir()
			h := &Handler{
				Destination:    tempDir,
				DB:             newTestDB(t),
				Store:          tc.setupStore(),
				MdStore:        newTestMdStore(t),
				CsvStore:       newTestCsvStore(t),
				ToolsDataStore: newTestToolsDataStore(t),
			}

			_, id := tc.setupFile(t, tempDir)

			recorder := httptest.NewRecorder()
			req := httptest.NewRequestWithContext(t.Context(), "POST", "/restore/"+id, nil)

			handler := h.RestoreFromExisting(id)
			handler.ServeHTTP(recorder, req)

			if recorder.Code != tc.expectCode {
				t.Errorf("wrong status code: got %v want %v", recorder.Code, tc.expectCode)
				respBody, _ := io.ReadAll(recorder.Body)
				t.Logf("response body: %s", string(respBody))
			}

			if tc.expectErr != "" {
				body, err := io.ReadAll(recorder.Body)
				if err != nil {
					t.Fatal(err)
				}
				if !strings.Contains(string(body), tc.expectErr) {
					t.Errorf("unexpected error message: got %q want substring %q", string(body), tc.expectErr)
				}
			}
		})
	}
}

// restoreHandlers calls both restore handlers with a backup of a database that has only the account provider
// "backup". The database of the handler has only the provider "current".
func restoreHandlers(t *testing.T, test func(t *testing.T, h *Handler, serve func(ctx context.Context) *httptest.ResponseRecorder)) {
	t.Helper()
	newHandler := func(t *testing.T, provider string) *Handler {
		t.Helper()
		// A file as in a running etna: a cancelled context can drop the connection of an in-memory database
		db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "etna.db")), &gorm.Config{Logger: logger.Discard})
		if err != nil {
			t.Fatal(err)
		}
		sqlDB, err := db.DB()
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = sqlDB.Close() })
		h := &Handler{Destination: t.TempDir(), DB: db}
		if h.MdStore, err = marketdata.NewStore(db); err != nil {
			t.Fatal(err)
		}
		if h.Store, err = accounting.NewStore(db, adapter.MarketData(h.MdStore)); err != nil {
			t.Fatal(err)
		}
		if h.CsvStore, err = csvimport.NewStore(db); err != nil {
			t.Fatal(err)
		}
		if _, err := h.Store.CreateAccountProvider(t.Context(), accounting.AccountProvider{Name: provider}); err != nil {
			t.Fatal(err)
		}
		return h
	}
	backupFile := filepath.Join(t.TempDir(), "source.zip")
	if err := backup.ExportToFile(t.Context(), newHandler(t, "backup").stores(), backupFile); err != nil {
		t.Fatal(err)
	}
	content, err := os.ReadFile(filepath.Clean(backupFile))
	if err != nil {
		t.Fatal(err)
	}

	t.Run("upload", func(t *testing.T) {
		h := newHandler(t, "current")
		test(t, h, func(ctx context.Context) *httptest.ResponseRecorder {
			var body bytes.Buffer
			contentType := createMultipartForm(t, &body, "backup.zip", content).FormDataContentType()
			req := httptest.NewRequestWithContext(ctx, http.MethodPost, "/restore", &body)
			req.Header.Set("Content-Type", contentType)
			recorder := httptest.NewRecorder()
			h.RestoreUpload().ServeHTTP(recorder, req)
			return recorder
		})
	})
	t.Run("existing", func(t *testing.T) {
		h := newHandler(t, "current")
		h.Destination = filepath.Dir(backupFile)
		test(t, h, func(ctx context.Context) *httptest.ResponseRecorder {
			recorder := httptest.NewRecorder()
			h.RestoreFromExisting(hashFilename(filepath.Base(backupFile))).ServeHTTP(recorder, httptest.NewRequestWithContext(ctx, http.MethodPost, "/restore", nil))
			return recorder
		})
	})
}

func checkProvider(t *testing.T, h *Handler, want string) {
	t.Helper()
	providers, err := h.Store.ListAccountsProvider(t.Context(), false)
	if err != nil {
		t.Fatal(err)
	}
	if len(providers) != 1 || providers[0].Name != want {
		t.Errorf("got account providers %+v, want only %q", providers, want)
	}
}

// A client that disconnects in the middle of the restore does not stop it.
func TestHandler_RestoreGoesOnWithoutClient(t *testing.T) {
	restoreHandlers(t, func(t *testing.T, h *Handler, serve func(ctx context.Context) *httptest.ResponseRecorder) { //nolint:thelper // a test body: with t.Helper every failure would name the line in restoreHandlers
		var logs bytes.Buffer
		h.Logger = slog.New(slog.NewTextHandler(&logs, nil))
		ctx, disconnect := context.WithCancel(t.Context())
		defer disconnect()
		// The first insert comes after the wipe
		if err := h.DB.Callback().Create().Before("gorm:create").Register("test:disconnect", func(*gorm.DB) { disconnect() }); err != nil {
			t.Fatal(err)
		}

		if recorder := serve(ctx); recorder.Code != http.StatusOK {
			t.Errorf("got status %d, want %d: %s", recorder.Code, http.StatusOK, recorder.Body)
		}
		if ctx.Err() == nil {
			t.Fatal("the client did not disconnect during the restore")
		}
		checkProvider(t, h, "backup")
		if got := logs.String(); !strings.Contains(got, "level=INFO") || !strings.Contains(got, "restore completed") {
			t.Errorf("got log %q, want the result of the restore", got)
		}
	})
}

// A database error is not the fault of the client, and the old data stays.
func TestHandler_RestoreDatabaseError(t *testing.T) {
	restoreHandlers(t, func(t *testing.T, h *Handler, serve func(ctx context.Context) *httptest.ResponseRecorder) { //nolint:thelper // a test body: with t.Helper every failure would name the line in restoreHandlers
		var logs bytes.Buffer
		h.Logger = slog.New(slog.NewTextHandler(&logs, nil))
		if err := h.DB.Exec("CREATE TRIGGER test_fail BEFORE INSERT ON db_account_providers BEGIN SELECT RAISE(ABORT, 'forced failure'); END").Error; err != nil {
			t.Fatal(err)
		}
		recorder := serve(t.Context())
		if recorder.Code != http.StatusInternalServerError {
			t.Errorf("got status %d, want %d", recorder.Code, http.StatusInternalServerError)
		}
		if got := recorder.Body.String(); !strings.Contains(got, "failed to create account provider") || strings.Contains(got, backup.ErrInvalidBackup.Error()) {
			t.Errorf("got message %q, want the database error", got)
		}
		checkProvider(t, h, "current")
		if got := logs.String(); !strings.Contains(got, "level=ERROR") || !strings.Contains(got, "forced failure") {
			t.Errorf("got log %q, want the error of the restore", got)
		}
	})
}

// A restore that cannot remove an old attachment file succeeds and says so in the log of the app.
func TestHandler_RestoreLogsOldFileThatStays(t *testing.T) {
	db := newTestDB(t)
	files, err := filestore.New(db, t.TempDir(), 1024)
	if err != nil {
		t.Fatal(err)
	}
	id, err := files.SaveRaw(t.Context(), time.Now(), []byte("%PDF-1.4"), "old.pdf", "application/pdf")
	if err != nil {
		t.Fatal(err)
	}
	path, err := files.GetFilePath(t.Context(), id)
	if err != nil {
		t.Fatal(err)
	}
	// A directory with content cannot be removed like a file
	if err := errors.Join(os.Remove(path), os.Mkdir(path, 0o700), os.WriteFile(filepath.Join(path, "x"), nil, 0o600)); err != nil {
		t.Fatal(err)
	}

	var logs bytes.Buffer
	h := &Handler{
		Destination: t.TempDir(), DB: db, Store: newTestAccountingStore(t), MdStore: newTestMdStore(t),
		CsvStore: newTestCsvStore(t), ToolsDataStore: newTestToolsDataStore(t), FileStore: files,
		Logger: slog.New(slog.NewTextHandler(&logs, nil)),
	}
	const name = "backup.zip"
	if err := os.WriteFile(filepath.Join(h.Destination, name), generateTestBackup(t), 0o600); err != nil {
		t.Fatal(err)
	}
	recorder := httptest.NewRecorder()
	h.RestoreFromExisting(hashFilename(name)).ServeHTTP(recorder, httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/restore", nil))
	if recorder.Code != http.StatusOK {
		t.Errorf("got status %d, want %d: %s", recorder.Code, http.StatusOK, recorder.Body)
	}
	if got := logs.String(); !strings.Contains(got, "level=WARN") || !strings.Contains(got, filepath.Base(path)) {
		t.Errorf("got log %q, want a warning that names %s", got, filepath.Base(path))
	}
}

func TestGenerateRandomFilename(t *testing.T) {
	// Test that function generates valid filenames
	for range 10 {
		filename, err := generateRandomFilename()
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}

		if !strings.HasPrefix(filename, "restore-") {
			t.Errorf("filename should start with 'restore-', got %s", filename)
		}

		if !strings.HasSuffix(filename, ".zip") {
			t.Errorf("filename should end with '.zip', got %s", filename)
		}

		// Check format: restore-YYYY-MM-DD_HH-MM-SS-XXXXXXXXXXXXXXXX.zip
		parts := strings.Split(filename, "-")
		if len(parts) < 6 {
			t.Errorf("filename should have correct format, got %s", filename)
		}
	}

	// Test uniqueness
	names := make(map[string]bool)
	for range 100 {
		filename, err := generateRandomFilename()
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if names[filename] {
			t.Errorf("generated duplicate filename: %s", filename)
		}
		names[filename] = true
	}
}

// generateTestBackup creates a valid backup zip using empty stores and returns its content.
func generateTestBackup(t *testing.T) []byte {
	t.Helper()
	stores := backup.Stores{
		DB:                   newTestDB(t),
		Accounting:           newTestAccountingStore(t),
		MarketData:           newTestMdStore(t),
		AccountingMarketData: adapter.MarketData,
		CSVImport:            newTestCsvStore(t),
		ToolsData:            newTestToolsDataStore(t),
	}

	tmpDir := t.TempDir()
	backupFile := filepath.Join(tmpDir, "test-backup.zip")
	if err := backup.ExportToFile(context.Background(), stores, backupFile); err != nil {
		t.Fatalf("failed to generate test backup: %v", err)
	}
	content, err := os.ReadFile(filepath.Clean(backupFile))
	if err != nil {
		t.Fatalf("failed to read generated backup: %v", err)
	}
	return content
}

// newTestDB opens the in-memory database that all test stores share.
func newTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open("file::memory:?cache=shared"), &gorm.Config{Logger: logger.Discard})
	if err != nil {
		t.Fatalf("unable to connect to sqlite: %v", err)
	}
	return db
}

// newTestAccountingStore creates an in-memory accounting.Store for testing.
func newTestAccountingStore(t *testing.T) *accounting.Store {
	t.Helper()
	db, err := gorm.Open(sqlite.Open("file::memory:?cache=shared"), &gorm.Config{
		Logger: logger.Discard,
	})
	if err != nil {
		t.Fatalf("unable to connect to sqlite: %v", err)
	}
	store, err := accounting.NewStore(db, nil)
	if err != nil {
		t.Fatalf("unable to create accounting store: %v", err)
	}
	return store
}

// newTestMdStore creates an in-memory marketdata.Store for testing.
func newTestMdStore(t *testing.T) *marketdata.Store {
	t.Helper()
	db, err := gorm.Open(sqlite.Open("file::memory:?cache=shared"), &gorm.Config{
		Logger: logger.Discard,
	})
	if err != nil {
		t.Fatalf("unable to connect to sqlite for marketdata: %v", err)
	}
	store, err := marketdata.NewStore(db)
	if err != nil {
		t.Fatalf("unable to create marketdata store: %v", err)
	}
	return store
}

// newTestCsvStore creates an in-memory csvimport.Store for testing.
func newTestCsvStore(t *testing.T) *csvimport.Store {
	t.Helper()
	db, err := gorm.Open(sqlite.Open("file::memory:?cache=shared"), &gorm.Config{
		Logger: logger.Discard,
	})
	if err != nil {
		t.Fatalf("unable to connect to sqlite for csvimport: %v", err)
	}
	store, err := csvimport.NewStore(db)
	if err != nil {
		t.Fatalf("unable to create csvimport store: %v", err)
	}
	return store
}

// newTestToolsDataStore creates an in-memory toolsdata.Store for testing.
func newTestToolsDataStore(t *testing.T) *toolsdata.Store {
	t.Helper()
	db, err := gorm.Open(sqlite.Open("file::memory:?cache=shared"), &gorm.Config{
		Logger: logger.Discard,
	})
	if err != nil {
		t.Fatalf("unable to connect to sqlite for toolsdata: %v", err)
	}
	store, err := toolsdata.NewStore(db)
	if err != nil {
		t.Fatalf("unable to create toolsdata store: %v", err)
	}
	return store
}

// Helper function to create multipart form data.
func createMultipartForm(t *testing.T, body io.Writer, filename string, content []byte) *multipart.Writer {
	t.Helper()
	writer := multipart.NewWriter(body)
	part, err := writer.CreateFormFile("file", filename)
	if err != nil {
		t.Fatalf("failed to create form file: %v", err)
	}

	if _, err := part.Write(content); err != nil {
		t.Fatalf("failed to write file content: %v", err)
	}

	if err := writer.Close(); err != nil {
		t.Fatalf("failed to close writer: %v", err)
	}

	return writer
}

// The web UI reads these names, so a rename of a Go field must not change them.
func TestListPayloadJSONNames(t *testing.T) {
	got, err := json.Marshal(listPayload{ID: "abc", Filename: "a.zip", Size: 3})
	if err != nil {
		t.Fatal(err)
	}
	if want := `{"id":"abc","filename":"a.zip","size":3,"modified":"0001-01-01T00:00:00Z"}`; string(got) != want {
		t.Errorf("got %s, want %s", got, want)
	}
}

// A full disk breaks the copy, and a folder without write permission keeps the part of the file. The client gets one
// answer that tells both.
func TestHandler_RestoreUploadAnswersOnce(t *testing.T) {
	const fullDisk = "/dev/full"
	if _, err := os.Stat(fullDisk); err != nil || os.Geteuid() == 0 {
		t.Skip("needs " + fullDisk + ", and a user that cannot write into a read-only folder")
	}
	dir, err := os.OpenRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = dir.Close() }()
	var body bytes.Buffer
	contentType := createMultipartForm(t, &body, "backup.zip", []byte("content")).FormDataContentType()

	// With a fixed clock and fixed random bytes, the handler picks the same file name as the test: 8 bytes each
	realRandom := rand.Reader
	defer func() { rand.Reader = realRandom }()
	rand.Reader = bytes.NewReader(make([]byte, 16))

	synctest.Test(t, func(t *testing.T) {
		name, err := generateRandomFilename()
		if err != nil {
			t.Fatal(err)
		}
		if err := dir.Symlink(fullDisk, name); err != nil {
			t.Fatal(err)
		}
		if err := dir.Chmod(".", 0o500); err != nil {
			t.Fatal(err)
		}
		defer func() { _ = dir.Chmod(".", 0o700) }()

		h := &Handler{Destination: dir.Name()}
		req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/restore", &body)
		req.Header.Set("Content-Type", contentType)
		recorder := httptest.NewRecorder()
		h.RestoreUpload().ServeHTTP(recorder, req)

		if recorder.Code != http.StatusInternalServerError {
			t.Errorf("got status %d, want %d", recorder.Code, http.StatusInternalServerError)
		}
		got := recorder.Body.String()
		if strings.Count(got, "failed to save file") != 1 || !strings.Contains(got, "failed to cleanup afterwards") {
			t.Errorf("got answer %q, want one text with both errors", got)
		}
	})
}

// failingReader returns an error after the first bytes. onRead runs before, so a test can change the files on disk.
type failingReader struct{ onRead func() }

func (r failingReader) Read([]byte) (int, error) {
	r.onRead()
	return 0, errors.New("upload broke")
}

func TestSaveUpload(t *testing.T) {
	t.Run("saves the file", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "up.zip")
		if err := saveUpload(path, strings.NewReader("content")); err != nil {
			t.Fatal(err)
		}
		if got, err := os.ReadFile(filepath.Clean(path)); err != nil || string(got) != "content" {
			t.Errorf("got %q, %v", got, err)
		}
	})
	t.Run("removes the part of a broken upload", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "up.zip")
		err := saveUpload(path, failingReader{onRead: func() {}})
		if err == nil || err.Error() != "failed to save file: upload broke" {
			t.Errorf("got error %v", err)
		}
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Errorf("the file is still there: %v", err)
		}
	})
	t.Run("tells both errors when the part cannot be removed", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "up.zip")
		err := saveUpload(path, failingReader{onRead: func() { _ = os.Remove(path) }})
		if err == nil || !strings.Contains(err.Error(), "upload broke") || !errors.Is(err, os.ErrNotExist) {
			t.Errorf("got error %v, want both errors", err)
		}
	})
}

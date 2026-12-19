package filestore

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/go-bumbu/testdbs"
)

func TestRestoreFile(t *testing.T) {
	for _, db := range testdbs.DBs() {
		t.Run(db.DbType(), func(t *testing.T) {
			baseDir := t.TempDir()
			store, err := New(db.ConnDbName("TestRestoreFile"), baseDir, 10)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := store.WriteFile(testDate, testJpeg, "a.jpg", "image/jpeg"); !errors.Is(err, ErrTooLarge) {
				t.Errorf("got error %v for a new file over the limit, want %v", err, ErrTooLarge)
			}
			file, err := store.RestoreFile(testDate, testJpeg, "a.jpg", "image/jpeg")
			if err != nil {
				t.Fatal(err)
			}
			content, err := os.ReadFile(filepath.Join(baseDir, file.StoragePath)) //nolint:gosec // path in a test directory
			if err != nil || string(content) != string(testJpeg) || file.FileSize != int64(len(testJpeg)) {
				t.Errorf("got %d bytes, size %d and error %v, want the %d bytes of the file", len(content), file.FileSize, err, len(testJpeg))
			}
			if _, err := store.RestoreFile(testDate, testJpeg, "a.txt", "text/plain"); !errors.Is(err, ErrMimeNotAllowed) {
				t.Errorf("got error %v, want %v", err, ErrMimeNotAllowed)
			}
		})
	}
}

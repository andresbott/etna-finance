package filestore

import (
	"bytes"
	"crypto/rand"
	"errors"
	"io"
	"io/fs"
	"testing"

	"github.com/go-bumbu/testdbs"
)

// setRandom makes crypto/rand read from r for the rest of the test.
func setRandom(t *testing.T, r io.Reader) {
	t.Helper()
	original := rand.Reader
	rand.Reader = r
	t.Cleanup(func() { rand.Reader = original })
}

type zeroReader struct{}

func (zeroReader) Read(p []byte) (int, error) {
	clear(p)
	return len(p), nil
}

func TestWriteFileNameClash(t *testing.T) {
	for _, db := range testdbs.DBs() {
		t.Run(db.DbType(), func(t *testing.T) {
			baseDir := t.TempDir()
			store, err := New(db.ConnDbName("TestWriteFileNameClash"), baseDir, 10*1024*1024)
			if err != nil {
				t.Fatal(err)
			}
			// The second file draws the name of the first one twice, then a free one
			setRandom(t, bytes.NewReader([]byte{1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 2, 2, 2, 2}))
			first, err := store.WriteFile(testDate, testJpeg, "a.jpg", "image/jpeg")
			if err != nil {
				t.Fatal(err)
			}
			second, err := store.WriteFile(testDate, testJpeg, "b.jpg", "image/jpeg")
			if err != nil {
				t.Fatalf("WriteFile did not try another name: %v", err)
			}
			if first.StoragePath == second.StoragePath {
				t.Errorf("both files got the path %s", first.StoragePath)
			}
			if files := filesIn(t, baseDir); len(files) != 2 {
				t.Errorf("expected 2 files, got %v", files)
			}
		})
	}
}

func TestWriteFileGivesUpOnNameClash(t *testing.T) {
	for _, db := range testdbs.DBs() {
		t.Run(db.DbType(), func(t *testing.T) {
			baseDir := t.TempDir()
			store, err := New(db.ConnDbName("TestWriteFileGivesUp"), baseDir, 10*1024*1024)
			if err != nil {
				t.Fatal(err)
			}
			setRandom(t, zeroReader{}) // every name is the same
			if _, err := store.WriteFile(testDate, testJpeg, "a.jpg", "image/jpeg"); err != nil {
				t.Fatal(err)
			}
			if _, err := store.WriteFile(testDate, testJpeg, "b.jpg", "image/jpeg"); !errors.Is(err, fs.ErrExist) {
				t.Errorf("got error %v, want %v", err, fs.ErrExist)
			}
			if files := filesIn(t, baseDir); len(files) != 1 {
				t.Errorf("expected 1 file, got %v", files)
			}
		})
	}
}

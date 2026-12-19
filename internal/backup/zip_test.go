package backup

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
)

// dirEntries returns the names in a directory, sorted.
func dirEntries(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		names = append(names, e.Name())
	}
	return names
}

func TestWriteZipFile(t *testing.T) {
	dir := t.TempDir()
	dest := filepath.Join(dir, "backup.zip")
	err := writeZipFile(dest, func(zw *zipWriter) error {
		if got := dirEntries(t, dir); len(got) != 1 || got[0] != "backup.zip.tmp" {
			t.Errorf("while writing, got files %v, want only backup.zip.tmp", got)
		}
		return zw.writeJsonFile(metaInfoFile, metaInfoV1{Version: SchemaV1})
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got := dirEntries(t, dir); len(got) != 1 || got[0] != "backup.zip" {
		t.Errorf("got files %v, want only backup.zip", got)
	}
	payload, err := readFromZip(dest)
	if err != nil {
		t.Fatal(err)
	}
	if payload.Meta.Version != SchemaV1 {
		t.Errorf("got version %q, want %q", payload.Meta.Version, SchemaV1)
	}
}

func TestWriteZipFileErrors(t *testing.T) {
	errFill := errors.New("fill failed")
	writeMetaInfo := func(zw *zipWriter) error {
		return zw.writeJsonFile(metaInfoFile, metaInfoV1{Version: SchemaV1})
	}
	tcs := []struct {
		name    string
		destDir bool // a directory has the name of the zip file, so the rename fails
		fill    func(zw *zipWriter) error
		wantErr error // nil accepts any error
	}{
		{
			name:    "fill returns an error",
			fill:    func(*zipWriter) error { return errFill },
			wantErr: errFill,
		},
		{
			name: "close fails",
			fill: func(zw *zipWriter) error {
				return errors.Join(writeMetaInfo(zw), zw.file.Close())
			},
			wantErr: os.ErrClosed,
		},
		{
			name:    "rename fails",
			destDir: true,
			fill:    writeMetaInfo,
		},
	}
	for _, tc := range tcs {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			dest := filepath.Join(dir, "backup.zip")
			want := 0
			if tc.destDir {
				want = 1
				if err := os.Mkdir(dest, 0o700); err != nil {
					t.Fatal(err)
				}
			}
			err := writeZipFile(dest, tc.fill)
			if err == nil {
				t.Fatal("expected an error, got nil")
			}
			if tc.wantErr != nil && !errors.Is(err, tc.wantErr) {
				t.Errorf("got error %v, want %v", err, tc.wantErr)
			}
			if got := dirEntries(t, dir); len(got) != want {
				t.Errorf("the failed write left files behind: %v", got)
			}
		})
	}
}

// Two backups with the same name must not write into the same temporary file.
func TestWriteZipFileKeepsTmpOfAnotherWriter(t *testing.T) {
	dir := t.TempDir()
	dest := filepath.Join(dir, "backup.zip")
	err := writeZipFile(dest, func(zw *zipWriter) error {
		second := writeZipFile(dest, func(*zipWriter) error { return nil })
		if !errors.Is(second, fs.ErrExist) {
			t.Errorf("second writer: got error %v, want %v", second, fs.ErrExist)
		}
		return zw.writeJsonFile(metaInfoFile, metaInfoV1{Version: SchemaV1})
	})
	if err != nil {
		t.Fatalf("first writer: %v", err)
	}
	if _, err := readFromZip(dest); err != nil {
		t.Errorf("the zip is damaged: %v", err)
	}
}

// Close reports a failure of the zip writer and still closes the file.
func TestZipWriterClose(t *testing.T) {
	zw, err := createZipFile(filepath.Join(t.TempDir(), "a.zip"))
	if err != nil {
		t.Fatal(err)
	}
	if err := zw.writer.Close(); err != nil { // a second close of the zip writer fails
		t.Fatal(err)
	}
	if err := zw.Close(); err == nil {
		t.Error("expected an error, got nil")
	}
	if err := zw.file.Close(); !errors.Is(err, os.ErrClosed) {
		t.Errorf("the file was left open: %v", err)
	}
}

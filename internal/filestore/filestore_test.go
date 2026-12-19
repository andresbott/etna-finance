package filestore

import (
	"bytes"
	"context"
	"errors"
	"io/fs"
	"mime/multipart"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/go-bumbu/testdbs"
	"gorm.io/gorm"
)

func TestMain(m *testing.M) {
	testdbs.InitDBS()
	code := m.Run()
	_ = testdbs.Clean()
	os.Exit(code)
}

// fakeFileHeader creates a multipart.FileHeader backed by the given content.
func fakeFileHeader(t *testing.T, filename string, content []byte) (multipart.File, *multipart.FileHeader) {
	t.Helper()
	var buf bytes.Buffer
	writer := multipart.NewWriter(&buf)
	part, err := writer.CreateFormFile("file", filename)
	if err != nil {
		t.Fatal(err)
	}
	_, err = part.Write(content)
	if err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}

	reader := multipart.NewReader(&buf, writer.Boundary())
	form, err := reader.ReadForm(int64(len(content)) + 1024)
	if err != nil {
		t.Fatal(err)
	}
	fh := form.File["file"][0]
	f, err := fh.Open()
	if err != nil {
		t.Fatal(err)
	}
	return f, fh
}

func TestSaveAndGet(t *testing.T) {
	for _, db := range testdbs.DBs() {
		t.Run(db.DbType(), func(t *testing.T) {
			baseDir := t.TempDir()
			store, err := New(db.ConnDbName("TestSaveAndGet"), baseDir, 10*1024*1024)
			if err != nil {
				t.Fatal(err)
			}

			// Create a small JPEG-like file (starts with JPEG magic bytes).
			content := append([]byte{0xFF, 0xD8, 0xFF, 0xE0}, bytes.Repeat([]byte{0x00}, 100)...)
			f, fh := fakeFileHeader(t, "photo.jpg", content)
			defer func() { _ = f.Close() }()

			ctx := context.Background()
			date := time.Date(2025, 3, 15, 0, 0, 0, 0, time.UTC)

			id, err := store.Save(ctx, date, f, fh)
			if err != nil {
				t.Fatalf("Save failed: %v", err)
			}
			if id == 0 {
				t.Fatal("expected non-zero ID")
			}

			// Get metadata
			att, err := store.Get(ctx, id)
			if err != nil {
				t.Fatalf("Get failed: %v", err)
			}
			if att.OriginalName != "photo.jpg" {
				t.Errorf("expected OriginalName 'photo.jpg', got %q", att.OriginalName)
			}
			if att.MimeType != "image/jpeg" {
				t.Errorf("expected MimeType 'image/jpeg', got %q", att.MimeType)
			}
			if att.FileSize != int64(len(content)) {
				t.Errorf("expected FileSize %d, got %d", len(content), att.FileSize)
			}

			// GetFilePath
			fp, err := store.GetFilePath(ctx, id)
			if err != nil {
				t.Fatalf("GetFilePath failed: %v", err)
			}
			if !filepath.IsAbs(fp) {
				t.Errorf("expected absolute path, got %q", fp)
			}
			// Verify file exists and content matches
			diskContent := readTestFile(t, fp)
			if !bytes.Equal(diskContent, content) {
				t.Error("disk content does not match original")
			}
		})
	}
}

func TestSavePNG(t *testing.T) {
	for _, db := range testdbs.DBs() {
		t.Run(db.DbType(), func(t *testing.T) {
			baseDir := t.TempDir()
			store, err := New(db.ConnDbName("TestSavePNG"), baseDir, 10*1024*1024)
			if err != nil {
				t.Fatal(err)
			}

			// PNG magic bytes
			content := append([]byte{0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A}, bytes.Repeat([]byte{0x00}, 100)...)
			f, fh := fakeFileHeader(t, "image.png", content)
			defer func() { _ = f.Close() }()

			ctx := context.Background()
			date := time.Date(2025, 6, 1, 0, 0, 0, 0, time.UTC)

			id, err := store.Save(ctx, date, f, fh)
			if err != nil {
				t.Fatalf("Save failed: %v", err)
			}

			att, err := store.Get(ctx, id)
			if err != nil {
				t.Fatalf("Get failed: %v", err)
			}
			if att.MimeType != "image/png" {
				t.Errorf("expected MimeType 'image/png', got %q", att.MimeType)
			}
			_ = id
		})
	}
}

func TestSavePDF(t *testing.T) {
	for _, db := range testdbs.DBs() {
		t.Run(db.DbType(), func(t *testing.T) {
			baseDir := t.TempDir()
			store, err := New(db.ConnDbName("TestSavePDF"), baseDir, 10*1024*1024)
			if err != nil {
				t.Fatal(err)
			}

			// PDF magic bytes
			content := append([]byte("%PDF-1.4"), bytes.Repeat([]byte{0x00}, 100)...)
			f, fh := fakeFileHeader(t, "doc.pdf", content)
			defer func() { _ = f.Close() }()

			ctx := context.Background()
			date := time.Date(2025, 1, 10, 0, 0, 0, 0, time.UTC)

			id, err := store.Save(ctx, date, f, fh)
			if err != nil {
				t.Fatalf("Save failed: %v", err)
			}

			att, err := store.Get(ctx, id)
			if err != nil {
				t.Fatalf("Get failed: %v", err)
			}
			if att.MimeType != "application/pdf" {
				t.Errorf("expected MimeType 'application/pdf', got %q", att.MimeType)
			}
			_ = id
		})
	}
}

func TestInvalidMimeType(t *testing.T) {
	for _, db := range testdbs.DBs() {
		t.Run(db.DbType(), func(t *testing.T) {
			baseDir := t.TempDir()
			store, err := New(db.ConnDbName("TestInvalidMime"), baseDir, 10*1024*1024)
			if err != nil {
				t.Fatal(err)
			}

			// Plain text content — not an allowed mime type
			content := []byte("hello world, this is a text file")
			f, fh := fakeFileHeader(t, "notes.txt", content)
			defer func() { _ = f.Close() }()

			ctx := context.Background()
			date := time.Date(2025, 3, 15, 0, 0, 0, 0, time.UTC)

			_, err = store.Save(ctx, date, f, fh)
			if err == nil {
				t.Fatal("expected error for invalid mime type, got nil")
			}
			if err != ErrMimeNotAllowed {
				t.Errorf("expected ErrMimeNotAllowed, got %v", err)
			}
		})
	}
}

func TestFileTooLarge(t *testing.T) {
	for _, db := range testdbs.DBs() {
		t.Run(db.DbType(), func(t *testing.T) {
			baseDir := t.TempDir()
			maxSize := int64(50) // very small limit
			store, err := New(db.ConnDbName("TestFileTooLarge"), baseDir, maxSize)
			if err != nil {
				t.Fatal(err)
			}

			// Create content larger than maxSize
			content := append([]byte{0xFF, 0xD8, 0xFF, 0xE0}, bytes.Repeat([]byte{0x00}, 100)...)
			f, fh := fakeFileHeader(t, "big.jpg", content)
			defer func() { _ = f.Close() }()

			ctx := context.Background()
			date := time.Date(2025, 3, 15, 0, 0, 0, 0, time.UTC)

			_, err = store.Save(ctx, date, f, fh)
			if err == nil {
				t.Fatal("expected error for file too large, got nil")
			}
			if err != ErrTooLarge {
				t.Errorf("expected ErrTooLarge, got %v", err)
			}
		})
	}
}

func TestDelete(t *testing.T) {
	for _, db := range testdbs.DBs() {
		t.Run(db.DbType(), func(t *testing.T) {
			baseDir := t.TempDir()
			store, err := New(db.ConnDbName("TestDelete"), baseDir, 10*1024*1024)
			if err != nil {
				t.Fatal(err)
			}

			content := append([]byte{0xFF, 0xD8, 0xFF, 0xE0}, bytes.Repeat([]byte{0x00}, 100)...)
			f, fh := fakeFileHeader(t, "todelete.jpg", content)
			defer func() { _ = f.Close() }()

			ctx := context.Background()
			date := time.Date(2025, 3, 15, 0, 0, 0, 0, time.UTC)

			id, err := store.Save(ctx, date, f, fh)
			if err != nil {
				t.Fatalf("Save failed: %v", err)
			}

			// Get filepath before delete
			fp, err := store.GetFilePath(ctx, id)
			if err != nil {
				t.Fatalf("GetFilePath failed: %v", err)
			}

			// Verify file exists
			if _, err := os.Stat(fp); os.IsNotExist(err) {
				t.Fatal("file should exist before delete")
			}

			// Delete
			err = store.Delete(ctx, id)
			if err != nil {
				t.Fatalf("Delete failed: %v", err)
			}

			// File should be removed from disk
			if _, err := os.Stat(fp); !os.IsNotExist(err) {
				t.Error("file should be removed from disk after delete")
			}

			// DB record should be soft-deleted (Get returns ErrNotFound)
			_, err = store.Get(ctx, id)
			if err != ErrNotFound {
				t.Errorf("expected ErrNotFound after delete, got %v", err)
			}
		})
	}
}

func TestGetNotFound(t *testing.T) {
	for _, db := range testdbs.DBs() {
		t.Run(db.DbType(), func(t *testing.T) {
			baseDir := t.TempDir()
			store, err := New(db.ConnDbName("TestGetNotFound"), baseDir, 10*1024*1024)
			if err != nil {
				t.Fatal(err)
			}

			ctx := context.Background()

			_, err = store.Get(ctx, 99999)
			if err != ErrNotFound {
				t.Errorf("expected ErrNotFound, got %v", err)
			}

			_, err = store.GetFilePath(ctx, 99999)
			if err != ErrNotFound {
				t.Errorf("expected ErrNotFound from GetFilePath, got %v", err)
			}
		})
	}
}

func TestSaveWebP(t *testing.T) {
	for _, db := range testdbs.DBs() {
		t.Run(db.DbType(), func(t *testing.T) {
			baseDir := t.TempDir()
			store, err := New(db.ConnDbName("TestSaveWebP"), baseDir, 10*1024*1024)
			if err != nil {
				t.Fatal(err)
			}

			// WebP magic bytes: RIFF....WEBP
			header := []byte("RIFF")
			header = append(header, 0x00, 0x00, 0x00, 0x00) // file size placeholder
			header = append(header, []byte("WEBP")...)
			content := append(header, bytes.Repeat([]byte{0x00}, 100)...)
			f, fh := fakeFileHeader(t, "image.webp", content)
			defer func() { _ = f.Close() }()

			ctx := context.Background()
			date := time.Date(2025, 4, 20, 0, 0, 0, 0, time.UTC)

			id, err := store.Save(ctx, date, f, fh)
			if err != nil {
				t.Fatalf("Save failed: %v", err)
			}

			att, err := store.Get(ctx, id)
			if err != nil {
				t.Fatalf("Get failed: %v", err)
			}
			if att.MimeType != "image/webp" {
				t.Errorf("expected MimeType 'image/webp', got %q", att.MimeType)
			}
			_ = id
		})
	}
}

// TestStoragePath verifies the storage path format YYYY/MM/DD_<hex>.<ext>.
func TestStoragePath(t *testing.T) {
	for _, db := range testdbs.DBs() {
		t.Run(db.DbType(), func(t *testing.T) {
			baseDir := t.TempDir()
			store, err := New(db.ConnDbName("TestStoragePath"), baseDir, 10*1024*1024)
			if err != nil {
				t.Fatal(err)
			}

			content := append([]byte{0xFF, 0xD8, 0xFF, 0xE0}, bytes.Repeat([]byte{0x00}, 100)...)
			f, fh := fakeFileHeader(t, "photo.jpg", content)
			defer func() { _ = f.Close() }()

			ctx := context.Background()
			date := time.Date(2025, 3, 15, 0, 0, 0, 0, time.UTC)

			id, err := store.Save(ctx, date, f, fh)
			if err != nil {
				t.Fatalf("Save failed: %v", err)
			}

			att, err := store.Get(ctx, id)
			if err != nil {
				t.Fatalf("Get failed: %v", err)
			}

			// StoragePath should start with 2025/03/
			if len(att.StoragePath) < 20 {
				t.Fatalf("StoragePath too short: %q", att.StoragePath)
			}
			if att.StoragePath[:8] != "2025/03/" {
				t.Errorf("expected StoragePath to start with '2025/03/', got %q", att.StoragePath)
			}

			// Verify the file on disk is at baseDir/storagePath
			expectedPath := filepath.Join(baseDir, att.StoragePath)
			diskContent := readTestFile(t, expectedPath)

			// Also read via GetFilePath and compare
			fp, err := store.GetFilePath(ctx, id)
			if err != nil {
				t.Fatalf("GetFilePath failed: %v", err)
			}
			fpContent := readTestFile(t, fp)
			if !bytes.Equal(diskContent, fpContent) {
				t.Error("content mismatch between storage path and GetFilePath")
			}
		})
	}
}

// TestPathTraversal ensures GetFilePath rejects storage paths with traversal.
func TestPathTraversal(t *testing.T) {
	for _, db := range testdbs.DBs() {
		t.Run(db.DbType(), func(t *testing.T) {
			baseDir := t.TempDir()
			conn := db.ConnDbName("TestPathTraversal")
			store, err := New(conn, baseDir, 10*1024*1024)
			if err != nil {
				t.Fatal(err)
			}

			ctx := context.Background()

			// Manually insert a record with a malicious storage path.
			malicious := dbAttachment{
				OriginalName: "evil.jpg",
				StoragePath:  "../../../etc/passwd",
				MimeType:     "image/jpeg",
				FileSize:     100,
			}
			if err := conn.Create(&malicious).Error; err != nil {
				t.Fatalf("failed to insert malicious record: %v", err)
			}

			_, err = store.GetFilePath(ctx, malicious.Id)
			if err == nil {
				t.Fatal("expected error for path traversal, got nil")
			}
		})
	}
}

// TestDeleteNotFound verifies deleting a non-existent record.
func TestDeleteNotFound(t *testing.T) {
	for _, db := range testdbs.DBs() {
		t.Run(db.DbType(), func(t *testing.T) {
			baseDir := t.TempDir()
			store, err := New(db.ConnDbName("TestDeleteNotFound"), baseDir, 10*1024*1024)
			if err != nil {
				t.Fatal(err)
			}

			ctx := context.Background()
			err = store.Delete(ctx, 99999)
			if err != ErrNotFound {
				t.Errorf("expected ErrNotFound, got %v", err)
			}
		})
	}
}

// Verify that we use the content bytes (not the extension) for MIME detection.
func TestMimeDetectionByContent(t *testing.T) {
	for _, db := range testdbs.DBs() {
		t.Run(db.DbType(), func(t *testing.T) {
			baseDir := t.TempDir()
			store, err := New(db.ConnDbName("TestMimeByContent"), baseDir, 10*1024*1024)
			if err != nil {
				t.Fatal(err)
			}

			// File has .jpg extension but text content — should be rejected
			content := []byte("this is plain text, not a JPEG")
			f, fh := fakeFileHeader(t, "fake.jpg", content)
			defer func() { _ = f.Close() }()

			ctx := context.Background()
			date := time.Date(2025, 3, 15, 0, 0, 0, 0, time.UTC)

			_, err = store.Save(ctx, date, f, fh)
			if err != ErrMimeNotAllowed {
				t.Errorf("expected ErrMimeNotAllowed for text-content-with-jpg-extension, got %v", err)
			}
		})
	}
}

func TestSaveRaw(t *testing.T) {
	for _, db := range testdbs.DBs() {
		t.Run(db.DbType(), func(t *testing.T) {
			baseDir := t.TempDir()
			store, err := New(db.ConnDbName("TestSaveRaw"), baseDir, 10*1024*1024)
			if err != nil {
				t.Fatal(err)
			}

			// Create a small JPEG-like content (starts with JPEG magic bytes).
			content := append([]byte{0xFF, 0xD8, 0xFF, 0xE0}, bytes.Repeat([]byte{0x00}, 100)...)

			ctx := context.Background()
			date := time.Date(2025, 5, 20, 0, 0, 0, 0, time.UTC)

			id, err := store.SaveRaw(ctx, date, content, "receipt.jpg", "image/jpeg")
			if err != nil {
				t.Fatalf("SaveRaw failed: %v", err)
			}
			if id == 0 {
				t.Fatal("expected non-zero ID")
			}

			// Get metadata
			att, err := store.Get(ctx, id)
			if err != nil {
				t.Fatalf("Get failed: %v", err)
			}
			if att.OriginalName != "receipt.jpg" {
				t.Errorf("expected OriginalName 'receipt.jpg', got %q", att.OriginalName)
			}
			if att.MimeType != "image/jpeg" {
				t.Errorf("expected MimeType 'image/jpeg', got %q", att.MimeType)
			}
			if att.FileSize != int64(len(content)) {
				t.Errorf("expected FileSize %d, got %d", len(content), att.FileSize)
			}

			// Assert file content on disk matches
			fp, err := store.GetFilePath(ctx, id)
			if err != nil {
				t.Fatalf("GetFilePath failed: %v", err)
			}
			diskContent := readTestFile(t, fp)
			if !bytes.Equal(diskContent, content) {
				t.Error("disk content does not match original")
			}
		})
	}
}

func TestWipeData(t *testing.T) {
	for _, db := range testdbs.DBs() {
		t.Run(db.DbType(), func(t *testing.T) {
			baseDir := t.TempDir()
			store, err := New(db.ConnDbName("TestWipeData"), baseDir, 10*1024*1024)
			if err != nil {
				t.Fatal(err)
			}

			ctx := context.Background()
			date := time.Date(2025, 7, 10, 0, 0, 0, 0, time.UTC)

			// Save two files: a JPEG and a PNG
			jpegContent := append([]byte{0xFF, 0xD8, 0xFF, 0xE0}, bytes.Repeat([]byte{0x00}, 100)...)
			id1, err := store.SaveRaw(ctx, date, jpegContent, "photo.jpg", "image/jpeg")
			if err != nil {
				t.Fatalf("SaveRaw JPEG failed: %v", err)
			}

			pngContent := append([]byte{0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A}, bytes.Repeat([]byte{0x00}, 100)...)
			id2, err := store.SaveRaw(ctx, date, pngContent, "image.png", "image/png")
			if err != nil {
				t.Fatalf("SaveRaw PNG failed: %v", err)
			}

			// Get file paths before wipe
			fp1, err := store.GetFilePath(ctx, id1)
			if err != nil {
				t.Fatalf("GetFilePath id1 failed: %v", err)
			}
			fp2, err := store.GetFilePath(ctx, id2)
			if err != nil {
				t.Fatalf("GetFilePath id2 failed: %v", err)
			}

			// Verify files exist before wipe
			if _, err := os.Stat(fp1); os.IsNotExist(err) {
				t.Fatal("file1 should exist before wipe")
			}
			if _, err := os.Stat(fp2); os.IsNotExist(err) {
				t.Fatal("file2 should exist before wipe")
			}

			// Wipe all data
			err = store.WipeData(ctx)
			if err != nil {
				t.Fatalf("WipeData failed: %v", err)
			}

			// Assert Get returns ErrNotFound for both IDs
			_, err = store.Get(ctx, id1)
			if err != ErrNotFound {
				t.Errorf("expected ErrNotFound for id1 after wipe, got %v", err)
			}
			_, err = store.Get(ctx, id2)
			if err != ErrNotFound {
				t.Errorf("expected ErrNotFound for id2 after wipe, got %v", err)
			}

			// Assert files are removed from disk
			if _, err := os.Stat(fp1); !os.IsNotExist(err) {
				t.Error("file1 should be removed from disk after wipe")
			}
			if _, err := os.Stat(fp2); !os.IsNotExist(err) {
				t.Error("file2 should be removed from disk after wipe")
			}
		})
	}
}

func TestTotalSize(t *testing.T) {
	for _, db := range testdbs.DBs() {
		t.Run(db.DbType(), func(t *testing.T) {
			baseDir := t.TempDir()
			store, err := New(db.ConnDbName("TestTotalSize"), baseDir, 10*1024*1024)
			if err != nil {
				t.Fatal(err)
			}

			ctx := context.Background()
			date := time.Date(2025, 8, 1, 0, 0, 0, 0, time.UTC)

			// Empty store sums to zero.
			total, err := store.TotalSize(ctx)
			if err != nil {
				t.Fatalf("TotalSize failed: %v", err)
			}
			if total != 0 {
				t.Errorf("expected 0 for empty store, got %d", total)
			}

			jpeg := append([]byte{0xFF, 0xD8, 0xFF, 0xE0}, bytes.Repeat([]byte{0x00}, 100)...)
			png := append([]byte{0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A}, bytes.Repeat([]byte{0x00}, 50)...)

			id1, err := store.SaveRaw(ctx, date, jpeg, "a.jpg", "image/jpeg")
			if err != nil {
				t.Fatalf("SaveRaw jpeg failed: %v", err)
			}
			if _, err := store.SaveRaw(ctx, date, png, "b.png", "image/png"); err != nil {
				t.Fatalf("SaveRaw png failed: %v", err)
			}

			total, err = store.TotalSize(ctx)
			if err != nil {
				t.Fatalf("TotalSize failed: %v", err)
			}
			want := int64(len(jpeg) + len(png))
			if total != want {
				t.Errorf("expected total %d, got %d", want, total)
			}

			// Soft-deleted records are excluded.
			if err := store.Delete(ctx, id1); err != nil {
				t.Fatalf("Delete failed: %v", err)
			}
			total, err = store.TotalSize(ctx)
			if err != nil {
				t.Fatalf("TotalSize failed: %v", err)
			}
			if total != int64(len(png)) {
				t.Errorf("expected total %d after delete, got %d", len(png), total)
			}
		})
	}
}

var (
	testJpeg = append([]byte{0xFF, 0xD8, 0xFF, 0xE0}, bytes.Repeat([]byte{0x00}, 100)...)
	testDate = time.Date(2025, 5, 20, 0, 0, 0, 0, time.UTC)
)

// filesIn returns the paths of all files below dir, relative to dir.
func filesIn(t *testing.T, dir string) []string {
	t.Helper()
	var files []string
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, err := filepath.Rel(dir, path)
		files = append(files, filepath.ToSlash(rel))
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return files
}

func countRows(t *testing.T, db *gorm.DB) int64 {
	t.Helper()
	var n int64
	if err := db.Unscoped().Model(&dbAttachment{}).Count(&n).Error; err != nil {
		t.Fatal(err)
	}
	return n
}

func TestWriteFileAndAddRecord(t *testing.T) {
	for _, db := range testdbs.DBs() {
		t.Run(db.DbType(), func(t *testing.T) {
			baseDir := t.TempDir()
			conn := db.ConnDbName("TestWriteFileAndAddRecord")
			store, err := New(conn, baseDir, 10*1024*1024)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := store.SaveRaw(t.Context(), testDate, testJpeg, "old.jpg", "image/jpeg"); err != nil {
				t.Fatal(err)
			}

			file, err := store.WriteFile(testDate, testJpeg, "new.jpg", "image/jpeg")
			if err != nil {
				t.Fatalf("WriteFile failed: %v", err)
			}
			if got := countRows(t, conn); got != 1 {
				t.Errorf("WriteFile changed the rows: got %d, want 1", got)
			}
			if got := readTestFile(t, filepath.Join(baseDir, file.StoragePath)); !bytes.Equal(got, testJpeg) {
				t.Error("disk content does not match original")
			}

			id, err := store.AddRecord(t.Context(), file)
			if err != nil {
				t.Fatalf("AddRecord failed: %v", err)
			}
			att, err := store.Get(t.Context(), id)
			if err != nil {
				t.Fatal(err)
			}
			want := Attachment{
				Id: id, OriginalName: "new.jpg", StoragePath: file.StoragePath,
				MimeType: "image/jpeg", FileSize: int64(len(testJpeg)),
			}
			if *att != want {
				t.Errorf("got attachment %+v, want %+v", *att, want)
			}
		})
	}
}

func TestWriteFileErrors(t *testing.T) {
	const maxSize = 200
	tcs := []struct {
		name    string
		size    int
		mime    string
		wantErr error
	}{
		{name: "content over the limit", size: maxSize + 1, mime: "image/jpeg", wantErr: ErrTooLarge},
		{name: "type not allowed", size: maxSize, mime: "text/plain", wantErr: ErrMimeNotAllowed},
	}
	for _, db := range testdbs.DBs() {
		t.Run(db.DbType(), func(t *testing.T) {
			baseDir := t.TempDir()
			store, err := New(db.ConnDbName("TestWriteFileErrors"), baseDir, maxSize)
			if err != nil {
				t.Fatal(err)
			}
			if got := store.MaxSize(); got != maxSize {
				t.Errorf("got MaxSize %d, want %d", got, maxSize)
			}
			for _, tc := range tcs {
				t.Run(tc.name, func(t *testing.T) {
					_, err := store.WriteFile(testDate, make([]byte, tc.size), "a", tc.mime)
					if !errors.Is(err, tc.wantErr) {
						t.Errorf("got error %v, want %v", err, tc.wantErr)
					}
					if files := filesIn(t, baseDir); len(files) != 0 {
						t.Errorf("expected no files, got %v", files)
					}
				})
			}
		})
	}
}

// A file where the year directory belongs makes the write fail.
func TestWriteFileDirectoryError(t *testing.T) {
	for _, db := range testdbs.DBs() {
		t.Run(db.DbType(), func(t *testing.T) {
			baseDir := t.TempDir()
			if err := os.WriteFile(filepath.Join(baseDir, "2025"), nil, 0o600); err != nil {
				t.Fatal(err)
			}
			store, err := New(db.ConnDbName("TestWriteFileDirectoryError"), baseDir, 10*1024*1024)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := store.WriteFile(testDate, testJpeg, "a.jpg", "image/jpeg"); err == nil {
				t.Error("expected an error, got nil")
			}
		})
	}
}

func TestWriteNewFileKeepsExistingFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "a.jpg")
	if err := writeNewFile(path, []byte("first")); err != nil {
		t.Fatal(err)
	}
	if err := writeNewFile(path, []byte("second")); !errors.Is(err, fs.ErrExist) {
		t.Errorf("got error %v, want %v", err, fs.ErrExist)
	}
	if got := readTestFile(t, path); string(got) != "first" {
		t.Errorf("the existing file was changed: %q", got)
	}
}

func TestSaveRawDatabaseErrorLeavesNoFile(t *testing.T) {
	for _, db := range testdbs.DBs() {
		t.Run(db.DbType(), func(t *testing.T) {
			baseDir := t.TempDir()
			store, err := New(db.ConnDbName("TestSaveRawDatabaseError"), baseDir, 10*1024*1024)
			if err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithCancel(t.Context())
			cancel() // the insert fails, the file is written before it

			if _, err := store.SaveRaw(ctx, testDate, testJpeg, "a.jpg", "image/jpeg"); !errors.Is(err, context.Canceled) {
				t.Errorf("got error %v, want %v", err, context.Canceled)
			}
			if files := filesIn(t, baseDir); len(files) != 0 {
				t.Errorf("expected no files, got %v", files)
			}
		})
	}
}

func TestWipeRowsKeepsFiles(t *testing.T) {
	for _, db := range testdbs.DBs() {
		t.Run(db.DbType(), func(t *testing.T) {
			ctx := t.Context()
			baseDir := t.TempDir()
			conn := db.ConnDbName("TestWipeRowsKeepsFiles")
			store, err := New(conn, baseDir, 10*1024*1024)
			if err != nil {
				t.Fatal(err)
			}
			kept, err := store.SaveRaw(ctx, testDate, testJpeg, "kept.jpg", "image/jpeg")
			if err != nil {
				t.Fatal(err)
			}
			keptAtt, err := store.Get(ctx, kept)
			if err != nil {
				t.Fatal(err)
			}
			deleted, err := store.SaveRaw(ctx, testDate, testJpeg, "deleted.jpg", "image/jpeg")
			if err != nil {
				t.Fatal(err)
			}
			deletedAtt, err := store.Get(ctx, deleted)
			if err != nil {
				t.Fatal(err)
			}
			if err := store.Delete(ctx, deleted); err != nil {
				t.Fatal(err)
			}

			paths, err := store.WipeRows(ctx)
			if err != nil {
				t.Fatalf("WipeRows failed: %v", err)
			}
			got := map[string]bool{}
			for _, p := range paths {
				got[p] = true
			}
			if len(paths) != 2 || !got[keptAtt.StoragePath] || !got[deletedAtt.StoragePath] {
				t.Errorf("got paths %v, want %q and %q", paths, keptAtt.StoragePath, deletedAtt.StoragePath)
			}
			if n := countRows(t, conn); n != 0 {
				t.Errorf("expected no rows, got %d", n)
			}
			if files := filesIn(t, baseDir); len(files) != 1 || files[0] != keptAtt.StoragePath {
				t.Errorf("got files %v, want %q", files, keptAtt.StoragePath)
			}
		})
	}
}

func TestRemoveFiles(t *testing.T) {
	for _, db := range testdbs.DBs() {
		t.Run(db.DbType(), func(t *testing.T) {
			parent := t.TempDir()
			baseDir := filepath.Join(parent, "attachments")
			store, err := New(db.ConnDbName("TestRemoveFiles"), baseDir, 10*1024*1024)
			if err != nil {
				t.Fatal(err)
			}
			outside := filepath.Join(parent, "x")
			if err := os.WriteFile(outside, []byte("x"), 0o600); err != nil {
				t.Fatal(err)
			}
			file, err := store.WriteFile(testDate, testJpeg, "a.jpg", "image/jpeg")
			if err != nil {
				t.Fatal(err)
			}

			if err := store.RemoveFiles([]string{"2025/05/missing.jpg"}); err != nil {
				t.Errorf("a missing file must not be an error, got %v", err)
			}
			// The bad path gives an error, and the files after it are still removed.
			if err := store.RemoveFiles([]string{"../x", file.StoragePath}); err == nil {
				t.Error("expected an error for a path outside the base directory")
			}
			if _, err := os.Stat(outside); err != nil {
				t.Errorf("the file outside the base directory must stay: %v", err)
			}
			if files := filesIn(t, baseDir); len(files) != 0 {
				t.Errorf("expected no files, got %v", files)
			}
		})
	}
}

func TestWithTx(t *testing.T) {
	for _, db := range testdbs.DBs() {
		t.Run(db.DbType(), func(t *testing.T) {
			// With one connection, a query outside the transaction blocks until the timeout.
			ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
			defer cancel()
			conn := db.ConnDbName("TestFilestoreWithTx")
			sqlDB, err := conn.DB()
			if err != nil {
				t.Fatal(err)
			}
			sqlDB.SetMaxOpenConns(1)
			store, err := New(conn, t.TempDir(), 10*1024*1024)
			if err != nil {
				t.Fatal(err)
			}
			oldID, err := store.SaveRaw(ctx, testDate, testJpeg, "old.jpg", "image/jpeg")
			if err != nil {
				t.Fatal(err)
			}

			var newID uint
			replace := func(tx *gorm.DB) error {
				bound := store.WithTx(tx)
				if _, err := bound.WipeRows(ctx); err != nil {
					return err
				}
				newID, err = bound.SaveRaw(ctx, testDate, testJpeg, "new.jpg", "image/jpeg")
				return err
			}

			errForced := errors.New("forced")
			err = conn.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
				if err := replace(tx); err != nil {
					return err
				}
				return errForced
			})
			if !errors.Is(err, errForced) {
				t.Fatalf("got error %v, want the forced one", err)
			}
			att, err := store.Get(ctx, oldID)
			if err != nil || att.OriginalName != "old.jpg" {
				t.Fatalf("after the rollback: got %+v, error %v, want old.jpg", att, err)
			}

			if err := conn.WithContext(ctx).Transaction(replace); err != nil {
				t.Fatal(err)
			}
			att, err = store.Get(ctx, newID)
			if err != nil || att.OriginalName != "new.jpg" {
				t.Fatalf("after the commit: got %+v, error %v, want new.jpg", att, err)
			}
			if n := countRows(t, conn); n != 1 {
				t.Errorf("got %d rows after the commit, want 1", n)
			}
		})
	}
}

// readTestFile reads a file at the given path. It is used in tests where the
// path is constructed from t.TempDir() and is therefore safe.
func readTestFile(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Clean(path))
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// Package filestore keeps uploaded files on disk and their details in the database.
package filestore

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"gorm.io/gorm"
)

var (
	ErrNotFound       = errors.New("attachment not found")
	ErrMimeNotAllowed = errors.New("mime type not allowed")
	ErrTooLarge       = errors.New("file too large")
	ErrPathTraversal  = errors.New("path traversal detected")
)

var allowedMimeTypes = map[string]bool{
	"image/jpeg":      true,
	"image/png":       true,
	"image/webp":      true,
	"application/pdf": true,
}

// mimeToExt maps allowed MIME types to file extensions.
var mimeToExt = map[string]string{
	"image/jpeg":      ".jpg",
	"image/png":       ".png",
	"image/webp":      ".webp",
	"application/pdf": ".pdf",
}

type dbAttachment struct {
	ID           uint   `gorm:"primaryKey"`
	OriginalName string `gorm:"size:255;not null"`
	StoragePath  string `gorm:"size:512;not null"`
	MimeType     string `gorm:"size:100;not null"`
	FileSize     int64  `gorm:"not null"`
	CreatedAt    time.Time
	UpdatedAt    time.Time
	DeletedAt    gorm.DeletedAt `gorm:"index"`
}

// Attachment is the public metadata struct returned to callers.
type Attachment struct {
	ID           uint
	OriginalName string
	StoragePath  string
	MimeType     string
	FileSize     int64
}

// StoredFile describes a file that WriteFile or RestoreFile wrote and that AddRecord can add to the database.
type StoredFile struct {
	OriginalName string
	StoragePath  string // relative to the base directory of the store
	MimeType     string
	FileSize     int64
}

// Store manages file attachments on disk and in the database.
type Store struct {
	db      *gorm.DB
	baseDir string
	maxSize int64
}

// New creates a new Store, running AutoMigrate for the attachment table.
func New(db *gorm.DB, baseDir string, maxSize int64) (*Store, error) {
	if db == nil {
		return nil, errors.New("db cannot be nil")
	}
	if baseDir == "" {
		return nil, errors.New("baseDir cannot be empty")
	}

	err := db.AutoMigrate(&dbAttachment{})
	if err != nil {
		return nil, fmt.Errorf("auto migrate: %w", err)
	}

	return &Store{
		db:      db,
		baseDir: baseDir,
		maxSize: maxSize,
	}, nil
}

// WithTx returns a copy of the store that runs its queries in tx. File changes are not part of the
// transaction: a rollback neither removes a written file nor brings back a removed one.
func (s *Store) WithTx(tx *gorm.DB) *Store {
	bound := *s
	bound.db = tx
	return &bound
}

// MaxSize returns the largest file size in bytes that the store accepts for a new file.
func (s *Store) MaxSize() int64 {
	return s.maxSize
}

// Save validates and stores a file, returning the attachment ID.
// The date parameter determines the storage directory structure (YYYY/MM/).
func (s *Store) Save(ctx context.Context, date time.Time, file multipart.File, header *multipart.FileHeader) (uint, error) {
	// Check file size from header
	if header.Size > s.maxSize {
		return 0, ErrTooLarge
	}

	// Read file content to detect MIME type and write to disk
	content, err := io.ReadAll(file)
	if err != nil {
		return 0, fmt.Errorf("reading file: %w", err)
	}

	// The size of the content and the detected type are checked in WriteFile
	return s.SaveRaw(ctx, date, content, header.Filename, detectMimeType(content))
}

// SaveRaw validates and stores raw bytes as an attachment, returning the attachment ID.
// Unlike Save, it accepts content bytes directly instead of a multipart form,
// making it suitable for backup restore where files come from a zip archive.
func (s *Store) SaveRaw(ctx context.Context, date time.Time, content []byte, originalName, mimeType string) (uint, error) {
	file, err := s.WriteFile(date, content, originalName, mimeType)
	if err != nil {
		return 0, err
	}
	id, err := s.AddRecord(ctx, file)
	if err != nil {
		// Clean up file on DB error
		return 0, errors.Join(err, s.RemoveFiles([]string{file.StoragePath}))
	}
	return id, nil
}

// WriteFile validates the content and writes it to a new file, without a database record. The file
// is synced to disk when WriteFile returns, and an error leaves no partial file behind. Use AddRecord
// to add the record, or RemoveFiles to drop the file again.
func (s *Store) WriteFile(date time.Time, content []byte, originalName, mimeType string) (StoredFile, error) {
	if int64(len(content)) > s.maxSize {
		return StoredFile{}, ErrTooLarge
	}
	return s.RestoreFile(date, content, originalName, mimeType)
}

// RestoreFile is WriteFile without the limit of the file size. It is for the files of a backup, which can be older
// than the limit.
func (s *Store) RestoreFile(date time.Time, content []byte, originalName, mimeType string) (StoredFile, error) {
	if !allowedMimeTypes[mimeType] {
		return StoredFile{}, ErrMimeNotAllowed
	}

	storagePath, err := s.createFile(date, mimeToExt[mimeType], content)
	if err != nil {
		return StoredFile{}, err
	}

	return StoredFile{
		OriginalName: originalName,
		StoragePath:  storagePath,
		MimeType:     mimeType,
		FileSize:     int64(len(content)),
	}, nil
}

// maxNameAttempts limits how many random names createFile tries.
const maxNameAttempts = 5

// createFile writes the content to a new file with a random name and returns its storage path:
// YYYY/MM/DD_<8-char-hex>.<ext>. It tries another name when a file of that name already exists. Such a
// clash is rare, but not impossible: a restore stores all files under the same day.
func (s *Store) createFile(date time.Time, ext string, content []byte) (string, error) {
	var writeErr error
	for range maxNameAttempts {
		randBytes := make([]byte, 4)
		if _, err := rand.Read(randBytes); err != nil {
			return "", fmt.Errorf("generating random name: %w", err)
		}
		storagePath := fmt.Sprintf("%04d/%02d/%02d_%s%s",
			date.Year(), date.Month(), date.Day(), hex.EncodeToString(randBytes), ext)

		absPath := filepath.Join(s.baseDir, storagePath)
		if err := os.MkdirAll(filepath.Dir(absPath), 0o750); err != nil {
			return "", fmt.Errorf("creating directory: %w", err)
		}
		writeErr = writeNewFile(absPath, content)
		if writeErr == nil {
			return storagePath, nil
		}
		if !errors.Is(writeErr, fs.ErrExist) {
			break
		}
	}
	return "", fmt.Errorf("writing file: %w", writeErr)
}

// writeNewFile writes and syncs a file that must not exist yet. It removes the file again on an error.
func writeNewFile(path string, content []byte) error {
	f, err := os.OpenFile(filepath.Clean(path), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	_, err = f.Write(content)
	if err == nil {
		err = f.Sync()
	}
	if err = errors.Join(err, f.Close()); err != nil {
		return errors.Join(err, os.Remove(path))
	}
	return nil
}

// AddRecord adds the database record of a file that WriteFile or RestoreFile wrote, returning the attachment ID.
// It does not remove the file on an error.
func (s *Store) AddRecord(ctx context.Context, file StoredFile) (uint, error) {
	record := dbAttachment{
		OriginalName: file.OriginalName,
		StoragePath:  file.StoragePath,
		MimeType:     file.MimeType,
		FileSize:     file.FileSize,
	}
	if err := s.db.WithContext(ctx).Create(&record).Error; err != nil {
		return 0, fmt.Errorf("inserting record: %w", err)
	}
	return record.ID, nil
}

// Get returns the attachment metadata for the given ID.
func (s *Store) Get(ctx context.Context, id uint) (*Attachment, error) {
	var record dbAttachment
	err := s.db.WithContext(ctx).First(&record, id).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrNotFound
		}
		return nil, fmt.Errorf("querying attachment: %w", err)
	}

	return &Attachment{
		ID:           record.ID,
		OriginalName: record.OriginalName,
		StoragePath:  record.StoragePath,
		MimeType:     record.MimeType,
		FileSize:     record.FileSize,
	}, nil
}

// GetFilePath returns the absolute file path for the given attachment ID.
// It prevents path traversal by verifying the resolved path is within baseDir.
func (s *Store) GetFilePath(ctx context.Context, id uint) (string, error) {
	att, err := s.Get(ctx, id)
	if err != nil {
		return "", err
	}

	return s.resolvePath(att.StoragePath)
}

// resolvePath returns the absolute path of a storage path, or ErrPathTraversal if it is outside baseDir.
func (s *Store) resolvePath(storagePath string) (string, error) {
	absPath, err := filepath.Abs(filepath.Join(s.baseDir, storagePath))
	if err != nil {
		return "", fmt.Errorf("resolving path: %w", err)
	}

	// Prevent path traversal
	absBase, err := filepath.Abs(s.baseDir)
	if err != nil {
		return "", fmt.Errorf("resolving base: %w", err)
	}
	if !strings.HasPrefix(absPath, absBase+string(filepath.Separator)) {
		return "", ErrPathTraversal
	}

	return absPath, nil
}

// TotalSize returns the sum of file sizes for all non-deleted attachments.
// Soft-deleted records are excluded by GORM's default scope, mirroring the
// files actually present on disk.
func (s *Store) TotalSize(ctx context.Context) (int64, error) {
	var total int64
	if err := s.db.WithContext(ctx).Model(&dbAttachment{}).
		Select("COALESCE(SUM(file_size), 0)").Scan(&total).Error; err != nil {
		return 0, fmt.Errorf("summing attachment sizes: %w", err)
	}
	return total, nil
}

// detectMimeType detects the MIME type from file content.
// It extends http.DetectContentType with WebP support (RIFF....WEBP signature).
func detectMimeType(content []byte) string {
	// Check for WebP: starts with "RIFF" and has "WEBP" at offset 8
	if len(content) >= 12 &&
		string(content[0:4]) == "RIFF" &&
		string(content[8:12]) == "WEBP" {
		return "image/webp"
	}
	return http.DetectContentType(content)
}

// WipeRows hard-deletes all attachment records, soft-deleted ones included, and returns their storage
// paths. The files stay on disk: pass the paths to RemoveFiles, after the commit when the store is
// bound to a transaction.
func (s *Store) WipeRows(ctx context.Context) ([]string, error) {
	var paths []string
	if err := s.db.WithContext(ctx).Unscoped().Model(&dbAttachment{}).Pluck("storage_path", &paths).Error; err != nil {
		return nil, fmt.Errorf("fetching all attachments: %w", err)
	}
	if err := s.db.WithContext(ctx).Unscoped().Where("1 = 1").Delete(&dbAttachment{}).Error; err != nil {
		return nil, fmt.Errorf("deleting all attachments: %w", err)
	}
	return paths, nil
}

// RemoveFiles removes the files of the given storage paths and touches no database record. A file
// that does not exist is no error. It tries every path and returns all errors joined.
func (s *Store) RemoveFiles(storagePaths []string) error {
	var errs []error
	for _, storagePath := range storagePaths {
		absPath, err := s.resolvePath(storagePath)
		if err == nil {
			err = os.Remove(absPath)
		}
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			errs = append(errs, fmt.Errorf("removing attachment file %q: %w", storagePath, err))
		}
	}
	return errors.Join(errs...)
}

// Delete removes the file from disk and soft-deletes the DB record.
func (s *Store) Delete(ctx context.Context, id uint) error {
	var record dbAttachment
	err := s.db.WithContext(ctx).First(&record, id).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return ErrNotFound
		}
		return fmt.Errorf("querying attachment: %w", err)
	}

	// Remove file from disk (ignore error if already missing)
	absPath := filepath.Join(s.baseDir, record.StoragePath)
	_ = os.Remove(absPath)

	// Soft-delete DB record
	if err := s.db.WithContext(ctx).Delete(&record).Error; err != nil {
		return fmt.Errorf("deleting record: %w", err)
	}

	return nil
}

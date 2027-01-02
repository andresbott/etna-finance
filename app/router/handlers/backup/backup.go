// Package backup holds the HTTP handlers to list, download, delete and restore backups.
package backup

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"gorm.io/gorm"

	"github.com/andresbott/etna/app/adapter"
	"github.com/andresbott/etna/internal/accounting"
	"github.com/andresbott/etna/internal/appsettings"
	"github.com/andresbott/etna/internal/backup"
	"github.com/andresbott/etna/internal/csvimport"
	"github.com/andresbott/etna/internal/filestore"
	"github.com/andresbott/etna/internal/marketdata"
	"github.com/andresbott/etna/internal/papertrading"
	"github.com/andresbott/etna/internal/taskrunner"
	"github.com/andresbott/etna/internal/toolsdata"
)

// Handler serves the backup files and restores them.
type Handler struct {
	Destination    string
	DB             *gorm.DB // the database of all stores
	Store          *accounting.Store
	MdStore        *marketdata.Store
	CsvStore       *csvimport.Store
	FileStore      *filestore.Store
	ToolsDataStore *toolsdata.Store
	ScheduleStore  *taskrunner.ScheduleStore
	PaperStore     *papertrading.Store
	SettingsStore  *appsettings.Store
	Logger         *slog.Logger // optional
}

func (h *Handler) stores() backup.Stores {
	return backup.Stores{
		DB:                   h.DB,
		Accounting:           h.Store,
		MarketData:           h.MdStore,
		AccountingMarketData: adapter.MarketData,
		CSVImport:            h.CsvStore,
		Files:                h.FileStore,
		ToolsData:            h.ToolsDataStore,
		Schedules:            h.ScheduleStore,
		PaperTrading:         h.PaperStore,
		Settings:             h.SettingsStore,
	}
}

type listPayload struct {
	ID       string    `json:"id"`
	Filename string    `json:"filename"`
	Size     int64     `json:"size"`
	Modified time.Time `json:"modified"`
}
type listResponse struct {
	Files []listPayload `json:"files"`
}

func (h *Handler) List() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		absPath, err := filepath.Abs(h.Destination)
		if err != nil {
			http.Error(w, fmt.Sprintf("failed to resolve destination: %v", err), http.StatusInternalServerError)
			return
		}

		files, err := os.ReadDir(absPath)
		if err != nil {
			http.Error(w, fmt.Sprintf("failed to read directory: %v", err), http.StatusInternalServerError)
			return
		}

		payloads := []listPayload{} // init empty for proper response
		for _, f := range files {
			if !f.IsDir() && strings.HasSuffix(strings.ToLower(f.Name()), ".zip") {
				finfo, err := f.Info()
				if err != nil {
					http.Error(w, fmt.Sprintf("failed to read file: %v", err), http.StatusInternalServerError)
					return
				}
				payloads = append(payloads, listPayload{
					ID:       hashFilename(f.Name()),
					Filename: f.Name(),
					Size:     finfo.Size(),
					Modified: finfo.ModTime(),
				})
			}
		}

		// Newest first; tie-break by filename for deterministic ordering.
		sort.Slice(payloads, func(i, j int) bool {
			if !payloads[i].Modified.Equal(payloads[j].Modified) {
				return payloads[i].Modified.After(payloads[j].Modified)
			}
			return payloads[i].Filename < payloads[j].Filename
		})

		resp := listResponse{Files: payloads}

		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(resp); err != nil {
			http.Error(w, fmt.Sprintf("failed to encode response: %v", err), http.StatusInternalServerError)
			return
		}
	})
}

// hashFilename generates a short, deterministic hash for a given filename.
func hashFilename(name string) string {
	sum := sha256.Sum256([]byte(name))
	return hex.EncodeToString(sum[:8]) // short 8-byte hash for readability
}

func (h *Handler) Download(id string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		absPath, err := filepath.Abs(h.Destination)
		if err != nil {
			http.Error(w, fmt.Sprintf("failed to resolve destination: %v", err), http.StatusInternalServerError)
			return
		}

		files, err := os.ReadDir(absPath)
		if err != nil {
			http.Error(w, fmt.Sprintf("failed to read directory: %v", err), http.StatusInternalServerError)
			return
		}

		var targetFile string
		for _, f := range files {
			if !f.IsDir() && strings.HasSuffix(strings.ToLower(f.Name()), ".zip") && hashFilename(f.Name()) == id {
				targetFile = f.Name()
				break
			}
		}
		if targetFile == "" {
			http.Error(w, "file not found", http.StatusNotFound)
			return
		}

		filePath := filepath.Join(absPath, targetFile)

		// Set headers for download
		w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", targetFile))
		w.Header().Set("Content-Type", "application/zip")

		// Serve the file
		http.ServeFile(w, r, filePath)
	})
}

func (h *Handler) Delete(id string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		absPath, err := filepath.Abs(h.Destination)
		if err != nil {
			http.Error(w, fmt.Sprintf("failed to resolve destination: %v", err), http.StatusInternalServerError)
			return
		}

		files, err := os.ReadDir(absPath)
		if err != nil {
			http.Error(w, fmt.Sprintf("failed to read directory: %v", err), http.StatusInternalServerError)
			return
		}

		var targetFile string
		for _, f := range files {
			if !f.IsDir() && strings.HasSuffix(strings.ToLower(f.Name()), ".zip") {
				if hashFilename(f.Name()) == id {
					targetFile = filepath.Join(absPath, f.Name())
					break
				}
			}
		}

		if targetFile == "" {
			http.Error(w, fmt.Sprintf("file with id %s not found", id), http.StatusNotFound)
			return
		}

		if err := os.Remove(targetFile); err != nil {
			http.Error(w, fmt.Sprintf("failed to delete file: %v", err), http.StatusInternalServerError)
			return
		}
		w.WriteHeader(http.StatusOK)
	})
}

// generateRandomFilename creates a random filename with timestamp.
func generateRandomFilename() (string, error) {
	b := make([]byte, 8)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("failed to generate random bytes: %w", err)
	}
	randomStr := hex.EncodeToString(b)
	timestamp := time.Now().Format("2006-01-02_15-04-05")
	return fmt.Sprintf("restore-%s-%s.zip", timestamp, randomStr), nil
}

// restore restores the backup file and writes the response. It goes on when the client disconnects, because
// the timeout of a proxy would stop every long restore. The result is also logged, as nobody may be left to
// read the response.
func (h *Handler) restore(w http.ResponseWriter, r *http.Request, file string) {
	logger := h.Logger
	if logger == nil {
		logger = slog.New(slog.DiscardHandler)
	}
	logger = logger.With(slog.String("component", "backup"), slog.String("file", file))

	if err := backup.Import(context.WithoutCancel(r.Context()), h.stores(), file, h.Logger); err != nil {
		logger.Error("restore failed, the data is unchanged", slog.String("error", err.Error()))
		status := http.StatusInternalServerError
		if errors.Is(err, backup.ErrInvalidBackup) {
			status = http.StatusBadRequest
		}
		http.Error(w, fmt.Sprintf("failed to restore backup: %v", err), status)
		return
	}
	logger.Info("restore completed")
	w.WriteHeader(http.StatusOK)
}

// saveUpload copies an uploaded file to dstPath, and removes the part that it wrote when the copy fails.
func saveUpload(dstPath string, src io.Reader) error {
	dst, err := os.Create(dstPath) //nolint:gosec // variable value is controlled
	if err != nil {
		return fmt.Errorf("failed to create file: %w", err)
	}
	if _, err := io.Copy(dst, src); err != nil {
		_ = dst.Close()
		if remErr := os.Remove(dstPath); remErr != nil {
			return fmt.Errorf("failed to save file because of: %w and failed to cleanup afterwards: %w", err, remErr)
		}
		return fmt.Errorf("failed to save file: %w", err)
	}
	// Close the file before a restore reads it
	if err := dst.Close(); err != nil {
		return fmt.Errorf("failed to close uploaded file: %w", err)
	}
	return nil
}

// RestoreUpload handles uploading a backup file and restoring from it.
func (h *Handler) RestoreUpload() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Limit the upload size (100MB)
		r.Body = http.MaxBytesReader(w, r.Body, 100<<20)

		//nolint:gosec // G120: body is bounded by http.MaxBytesReader above; gosec taint analysis does not track the r.Body reassignment
		if err := r.ParseMultipartForm(100 << 20); err != nil {
			http.Error(w, fmt.Sprintf("failed to parse form: %v", err), http.StatusBadRequest)
			return
		}

		file, handler, err := r.FormFile("file")
		if err != nil {
			http.Error(w, fmt.Sprintf("failed to get file: %v", err), http.StatusBadRequest)
			return
		}
		// The file was only read, and the response may be out already, so an error here has no use for the client
		defer func() { _ = file.Close() }()

		// Only allow .zip files
		if !strings.HasSuffix(strings.ToLower(handler.Filename), ".zip") {
			http.Error(w, "only .zip files are allowed", http.StatusBadRequest)
			return
		}

		absPath, err := filepath.Abs(h.Destination)
		if err != nil {
			http.Error(w, fmt.Sprintf("failed to resolve destination: %v", err), http.StatusInternalServerError)
			return
		}

		// Generate random filename
		randomFilename, err := generateRandomFilename()
		if err != nil {
			http.Error(w, fmt.Sprintf("failed to generate filename: %v", err), http.StatusInternalServerError)
			return
		}

		dstPath := filepath.Join(absPath, randomFilename)
		if err := saveUpload(dstPath, file); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}

		// Attempt to restore from the uploaded file
		h.restore(w, r, dstPath)
	})
}

// RestoreFromExisting restores from an existing backup file by id.
func (h *Handler) RestoreFromExisting(id string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		absPath, err := filepath.Abs(h.Destination)
		if err != nil {
			http.Error(w, fmt.Sprintf("failed to resolve destination: %v", err), http.StatusInternalServerError)
			return
		}

		files, err := os.ReadDir(absPath)
		if err != nil {
			http.Error(w, fmt.Sprintf("failed to read directory: %v", err), http.StatusInternalServerError)
			return
		}

		var targetFile string
		for _, f := range files {
			if !f.IsDir() && strings.HasSuffix(strings.ToLower(f.Name()), ".zip") && hashFilename(f.Name()) == id {
				targetFile = filepath.Join(absPath, f.Name())
				break
			}
		}

		if targetFile == "" {
			http.Error(w, fmt.Sprintf("backup file with id %s not found", id), http.StatusNotFound)
			return
		}

		// Attempt to restore from the file
		h.restore(w, r, targetFile)
	})
}

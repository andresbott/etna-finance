package tasks

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"path/filepath"
	"time"

	"github.com/andresbott/etna/internal/accounting"
	"github.com/andresbott/etna/internal/backup"
	"github.com/andresbott/etna/internal/csvimport"
	"github.com/andresbott/etna/internal/filestore"
	"github.com/andresbott/etna/internal/marketdata"
	"github.com/andresbott/etna/internal/taskrunner"
	"github.com/andresbott/etna/internal/toolsdata"
	"github.com/go-bumbu/tempo"
)

const (
	BackupTaskName      = "backup"
	scheduledBackupName = "scheduled-backup"
)

// BackupTaskDef is the task definition for the backup task, used in the API task list.
var BackupTaskDef = TaskDef{
	ID:          BackupTaskName,
	Name:        "Backup",
	Description: "Export accounting and financial data to a ZIP file.",
}

// backupFileName returns the on-disk name for a backup created at t.
// Second precision avoids two backups in the same minute overwriting each other.
func backupFileName(t time.Time) string {
	return fmt.Sprintf("etna-finance-backup-%s.zip", t.Format("2006-01-02_15-04-05"))
}

// BackupTaskCfg holds the configuration for the scheduled backup task.
type BackupTaskCfg struct {
	// Store is the accounting store to export data from.
	Store *accounting.Store
	// MdStore is the market data store to export data from.
	MdStore *marketdata.Store
	// CsvStore is the CSV import store to export data from.
	CsvStore *csvimport.Store
	// FileStore is the file attachment store to export data from.
	FileStore *filestore.Store
	// ToolsDataStore is the tools data store to export data from.
	ToolsDataStore *toolsdata.Store
	// Destination is the directory where backup ZIP files are written.
	Destination string
	// Interval is how often the backup runs. Defaults to 24 hours.
	Interval time.Duration
	// Logger for backup task messages.
	Logger *slog.Logger
}

// NewBackupTaskFn returns the task function that performs the actual backup export.
// It can be used to enqueue a one-off backup from the API.
func NewBackupTaskFn(store *accounting.Store, mdStore *marketdata.Store, csvStore *csvimport.Store, fileStore *filestore.Store, tdStore *toolsdata.Store, schStore *taskrunner.ScheduleStore, destination string, l *slog.Logger) func(ctx context.Context) error {
	return newBackupFunc(store, mdStore, csvStore, fileStore, tdStore, schStore, destination, l)
}

func newBackupFunc(store *accounting.Store, mdStore *marketdata.Store, csvStore *csvimport.Store, fileStore *filestore.Store, tdStore *toolsdata.Store, schStore *taskrunner.ScheduleStore, destination string, l *slog.Logger) func(ctx context.Context) error {
	return func(ctx context.Context) error {
		zipFile := filepath.Join(destination, backupFileName(time.Now()))

		l.Info("starting backup",
			slog.String("component", "tasks"),
			slog.String("file", zipFile),
		)
		tempo.Info(ctx, fmt.Sprintf("starting backup: %s", zipFile))

		err := backup.ExportToFile(ctx, store, mdStore, csvStore, fileStore, tdStore, schStore, zipFile)
		if err != nil {
			l.Error("backup failed",
				slog.String("component", "tasks"),
				slog.String("error", err.Error()),
			)
			logBackupError(ctx, err)
			return fmt.Errorf("backup export failed: %w", err)
		}

		l.Info("backup completed",
			slog.String("component", "tasks"),
			slog.String("file", zipFile),
		)
		tempo.Info(ctx, fmt.Sprintf("backup completed: %s", zipFile))
		return nil
	}
}

// logBackupError writes the error of a backup to the task log, with one line for each missing attachment.
func logBackupError(ctx context.Context, err error) {
	var incomplete *backup.IncompleteError
	if !errors.As(err, &incomplete) {
		tempo.Error(ctx, fmt.Sprintf("backup failed: %v", err))
		return
	}
	tempo.Error(ctx, fmt.Sprintf("the backup is incomplete: %s was written, but without these attachments:", incomplete.ZipFile))
	for _, m := range incomplete.Missing {
		tempo.Error(ctx, m.String())
	}
	tempo.Error(ctx, backup.MissingAttachmentHint)
}

package backup

import (
	"errors"
	"fmt"
	"io/fs"

	"github.com/andresbott/etna/internal/accounting"
	"github.com/andresbott/etna/internal/csvimport"
	"github.com/andresbott/etna/internal/filestore"
	"github.com/andresbott/etna/internal/marketdata"
	"github.com/andresbott/etna/internal/toolsdata"
)

// ErrInvalidBackup marks the errors of Import that the backup file causes: it is damaged, or its content
// does not fit together. All other errors come from the server, such as a database error or a full disk.
var ErrInvalidBackup = errors.New("invalid backup file")

func invalidBackup(err error) error {
	return fmt.Errorf("%w: %w", ErrInvalidBackup, err)
}

// readError marks an error of reading the zip file with ErrInvalidBackup, unless the disk failed.
func readError(err error) error {
	var diskErr *fs.PathError
	if errors.As(err, &diskErr) {
		return err
	}
	return invalidBackup(err)
}

// sqliteUniqueConstraint is the extended result code SQLITE_CONSTRAINT_UNIQUE.
const sqliteUniqueConstraint = 2067

// contentError marks the error of a store with ErrInvalidBackup if the store refused the data of the
// backup. An error that it does not know counts as an error of the server.
func contentError(err error) error {
	var (
		accountingErr accounting.ValidationError
		marketDataErr marketdata.ValidationError
		csvImportErr  csvimport.ValidationError
		toolsDataErr  toolsdata.ValidationError
		sqliteErr     interface{ Code() int }
	)
	switch {
	case errors.As(err, &accountingErr), errors.As(err, &marketDataErr),
		errors.As(err, &csvImportErr), errors.As(err, &toolsDataErr),
		errors.Is(err, marketdata.ErrInstrumentSymbolDuplicate), errors.Is(err, filestore.ErrMimeNotAllowed):
		return invalidBackup(err)
	case errors.As(err, &sqliteErr) && sqliteErr.Code() == sqliteUniqueConstraint:
		// The restore has emptied the tables, so both rows are from the backup
		return invalidBackup(err)
	default:
		return err
	}
}

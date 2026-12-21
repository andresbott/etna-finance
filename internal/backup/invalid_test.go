package backup

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"syscall"
	"testing"
)

// The server has caused these errors, so they must not blame the backup.
func TestServerErrorsAreNotInvalidBackup(t *testing.T) {
	diskError := fmt.Errorf("failed to read accounts.json: %w", &fs.PathError{Op: "read", Path: "backup.zip", Err: syscall.EIO})
	for _, err := range []error{
		readError(diskError),
		contentError(diskError),
		contentError(context.Canceled),
		contentError(errors.New("database is locked")),
	} {
		if errors.Is(err, ErrInvalidBackup) {
			t.Errorf("the error %q blames the backup", err)
		}
	}
	if err := contentError(nil); err != nil {
		t.Errorf("got error %v for no error", err)
	}
}

func TestImportMissingFile(t *testing.T) {
	err := Import(t.Context(), newRestoreTarget(t).stores(), "testdata/absent.zip", nil)
	if err == nil || errors.Is(err, ErrInvalidBackup) {
		t.Errorf("got error %v, want one that does not blame the backup", err)
	}
}

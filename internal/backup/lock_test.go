package backup

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"
)

// A backup and a restore wait for each other, and stop waiting when their context ends.
func TestGate(t *testing.T) {
	s := newRestoreTarget(t)
	before := s.snapshot(t)
	dir := t.TempDir()
	actions := map[string]func(ctx context.Context) error{
		"backup": func(ctx context.Context) error {
			return ExportToFile(ctx, s.stores(), filepath.Join(dir, "backup.zip"))
		},
		"restore": func(ctx context.Context) error { return Import(ctx, s.stores(), oldBackup, nil) },
	}

	for _, name := range []string{"backup", "restore"} {
		release, err := acquire(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithTimeout(t.Context(), 20*time.Millisecond)
		defer cancel()
		if err := actions[name](ctx); !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("%s: got error %v, want %v", name, err, context.DeadlineExceeded)
		}
		release()
		// A context that has ended does not start, also when nothing else runs
		if err := actions[name](ctx); !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("%s with an ended context: got error %v, want %v", name, err, context.DeadlineExceeded)
		}
	}
	if got := dirEntries(t, dir); len(got) != 0 {
		t.Errorf("the backup wrote files without the gate: %v", got)
	}
	s.checkUnchanged(t, before)

	for _, name := range []string{"backup", "restore"} {
		release, err := acquire(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		done := make(chan error, 1)
		go func() { done <- actions[name](t.Context()) }()
		select {
		case err := <-done:
			release()
			t.Errorf("%s did not wait: %v", name, err)
		case <-time.After(20 * time.Millisecond):
			release()
			if err := <-done; err != nil {
				t.Errorf("%s after the wait: %v", name, err)
			}
		}
	}
}

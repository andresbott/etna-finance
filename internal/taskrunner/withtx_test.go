package taskrunner

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func TestWithTx(t *testing.T) {
	// With one connection, a query outside the transaction blocks until the timeout.
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "test.db")), &gorm.Config{Logger: logger.Discard})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = sqlDB.Close() }()
	sqlDB.SetMaxOpenConns(1)
	store, err := NewScheduleStore(db)
	if err != nil {
		t.Fatal(err)
	}

	fill := func(s *ScheduleStore, name string) error {
		_, err := s.Create(ctx, Schedule{TaskName: name, CronExpression: "0 3 * * *"})
		return err
	}
	// assertOnly checks that the original store holds one schedule with this task name.
	assertOnly := func(name string) {
		t.Helper()
		schedules, err := store.List(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if len(schedules) != 1 || schedules[0].TaskName != name {
			t.Errorf("got schedules %+v, want only %q", schedules, name)
		}
	}

	if err := fill(store, "old"); err != nil {
		t.Fatal(err)
	}
	replace := func(tx *gorm.DB) error {
		bound := store.WithTx(tx)
		if err := bound.WipeData(ctx); err != nil {
			return err
		}
		return fill(bound, "new")
	}

	errForced := errors.New("forced")
	err = db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := replace(tx); err != nil {
			return err
		}
		return errForced
	})
	if !errors.Is(err, errForced) {
		t.Fatalf("got error %v, want the forced one", err)
	}
	assertOnly("old")

	if err := db.WithContext(ctx).Transaction(replace); err != nil {
		t.Fatal(err)
	}
	assertOnly("new")
}

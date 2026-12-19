package csvimport

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/glebarez/sqlite"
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
	store, err := NewStore(db)
	if err != nil {
		t.Fatal(err)
	}

	fill := func(s *Store, name string) error {
		profile := validProfile()
		profile.Name = name
		if _, err := s.CreateProfile(ctx, profile); err != nil {
			return err
		}
		group := validCategoryRuleGroup()
		group.Name = name
		_, err := s.CreateCategoryRuleGroup(ctx, group)
		return err
	}
	// assertOnly checks that the original store holds one profile and one rule group with this name.
	assertOnly := func(name string) {
		t.Helper()
		profiles, err := store.ListProfiles(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if len(profiles) != 1 || profiles[0].Name != name {
			t.Errorf("got profiles %+v, want only %q", profiles, name)
		}
		groups, err := store.ListCategoryRuleGroups(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if len(groups) != 1 || groups[0].Name != name {
			t.Errorf("got rule groups %+v, want only %q", groups, name)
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

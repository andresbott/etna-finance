package csvimport

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/glebarez/sqlite"
	"github.com/google/go-cmp/cmp"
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
		return s.SetCategoryPatterns(ctx, 5, []CategoryPattern{{Pattern: name}})
	}
	// assertOnly checks that the original store holds one profile and one pattern with this name.
	assertOnly := func(name string) {
		t.Helper()
		profiles, err := store.ListProfiles(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if len(profiles) != 1 || profiles[0].Name != name {
			t.Errorf("got profiles %+v, want only %q", profiles, name)
		}
		patterns, err := store.ListCategoryPatterns(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if diff := cmp.Diff(map[uint][]CategoryPattern{5: {{Pattern: name}}}, patterns); diff != "" {
			t.Errorf("unexpected patterns (-want +got):\n%s", diff)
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

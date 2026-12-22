package papertrading

import (
	"context"
	"errors"
	"testing"
	"time"

	"gorm.io/gorm"
)

func TestWithTx(t *testing.T) {
	// With one connection, a query outside the transaction blocks until the timeout.
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	store := newTestStore(t, newMarket(), "2024-07-01")
	sqlDB, err := store.db.DB()
	if err != nil {
		t.Fatal(err)
	}
	sqlDB.SetMaxOpenConns(1)

	assertOnly := func(name string) {
		t.Helper()
		all, err := store.Export(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if len(all) != 1 || all[0].Scenario.Name != name || len(all[0].Trades) != 2 || all[0].Trades[0].Type != Buy {
			t.Errorf("got %+v, want only %q with its trades in order", all, name)
		}
	}
	replaceWith := func(name string) func(tx *gorm.DB) error {
		return func(tx *gorm.DB) error {
			bound := store.WithTx(tx)
			if err := bound.WipeData(ctx); err != nil {
				return err
			}
			return bound.Restore(ctx, ScenarioTrades{
				Scenario: Scenario{Name: name},
				Trades:   []Trade{buy(7, "2024-01-10", 1, 100), sell(8, "2024-02-10", 1, 100)},
			})
		}
	}
	if err := store.db.Transaction(replaceWith("old")); err != nil {
		t.Fatal(err)
	}
	assertOnly("old")

	errForced := errors.New("forced")
	err = store.db.Transaction(func(tx *gorm.DB) error {
		return errors.Join(replaceWith("new")(tx), errForced)
	})
	if !errors.Is(err, errForced) {
		t.Fatalf("got error %v, want the forced one", err)
	}
	assertOnly("old")
	if err := store.db.Transaction(replaceWith("new")); err != nil {
		t.Fatal(err)
	}
	assertOnly("new")
}

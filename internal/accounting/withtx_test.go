package accounting

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/go-bumbu/testdbs"
	"github.com/google/go-cmp/cmp"
	"golang.org/x/text/currency"
	"gorm.io/gorm"
)

// storeContent is the part of the data that TestWithTx compares.
type storeContent struct {
	Categories []Category
	Accounts   []Account
	Positions  []Position
}

func readStoreContent(ctx context.Context, t *testing.T, store *Store) storeContent {
	t.Helper()
	var got storeContent
	var errs [3]error
	got.Categories, errs[0] = store.ListDescendantCategories(ctx, 0, -1, ExpenseCategory)
	got.Accounts, errs[1] = store.ListAccounts(ctx)
	got.Positions, errs[2] = store.ListAllPositions(ctx)
	if err := errors.Join(errs[:]...); err != nil {
		t.Fatal(err)
	}
	return got
}

// fillStores adds a nested category and a stock purchase, which reads the instrument through the
// market data.
func fillStores(ctx context.Context, t *testing.T, store *Store, md *fakeMarket, name string, quantity float64) {
	t.Helper()
	parent, err := store.CreateCategory(ctx, CategoryData{Name: name, Type: ExpenseCategory}, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.CreateCategory(ctx, CategoryData{Name: name + " child", Type: ExpenseCategory}, parent); err != nil {
		t.Fatal(err)
	}
	investmentID, cashID, instrumentID := setupStockBuySellTest(ctx, t, store, md)
	_, err = store.CreateStockBuy(ctx, StockBuy{
		Description: name, Date: getDate("2025-01-10"),
		InvestmentAccountID: investmentID, CashAccountID: cashID, InstrumentID: instrumentID,
		Quantity: quantity, TotalAmount: 1000, StockAmount: 1000,
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestWithTx(t *testing.T) {
	for _, db := range testdbs.DBs() {
		t.Run(db.DbType(), func(t *testing.T) {
			// With one connection, a query outside the transaction blocks until the timeout.
			ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
			defer cancel()
			conn := db.ConnDbName("TestAccountingWithTx")
			sqlDB, err := conn.DB()
			if err != nil {
				t.Fatal(err)
			}
			sqlDB.SetMaxOpenConns(1)
			sameCurrency := cmp.Comparer(func(a, b currency.Unit) bool { return a == b })
			store, md := newAccountingStoreWithMarketData(t, conn)
			fillStores(ctx, t, store, md, "old", 10)
			before := readStoreContent(ctx, t, store)

			var inTx storeContent
			replace := func(tx *gorm.DB) error {
				// The bound store must read the new market data: only that has the instrument of the second fill.
				boundMd := newFakeMarket()
				boundMd.lastID = 100
				bound, err := store.WithTx(tx, boundMd)
				if err != nil {
					return err
				}
				if err := bound.WipeData(ctx); err != nil {
					return err
				}
				fillStores(ctx, t, bound, boundMd, "new", 7)
				inTx = readStoreContent(ctx, t, bound)
				return nil
			}

			errForced := errors.New("forced")
			err = conn.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
				if err := replace(tx); err != nil {
					return err
				}
				return errForced
			})
			if !errors.Is(err, errForced) {
				t.Fatalf("got error %v, want the forced one", err)
			}
			if diff := cmp.Diff(before, readStoreContent(ctx, t, store), sameCurrency); diff != "" {
				t.Errorf("the rollback did not restore the data (-want +got):\n%s", diff)
			}

			if err := conn.WithContext(ctx).Transaction(replace); err != nil {
				t.Fatal(err)
			}
			after := readStoreContent(ctx, t, store)
			if diff := cmp.Diff(inTx, after, sameCurrency); diff != "" {
				t.Errorf("the original store does not read the committed data (-want +got):\n%s", diff)
			}
			if len(after.Categories) != 2 || len(after.Positions) != 1 || after.Positions[0].Quantity != 7 {
				t.Errorf("unexpected data after the commit: %+v", after)
			}
			if _, err := store.CreateCategory(ctx, CategoryData{Name: "later", Type: ExpenseCategory}, after.Categories[0].ID); err != nil {
				t.Errorf("the original store cannot write after the commit: %v", err)
			}
		})
	}
}

// The bound store keeps the options of the original, and works without market data.
func TestWithTxKeepsOptions(t *testing.T) {
	for _, db := range testdbs.DBs() {
		t.Run(db.DbType(), func(t *testing.T) {
			conn := db.ConnDbName("TestWithTxKeepsOptions")
			store, err := NewStore(conn, nil, WithMainCurrency("CHF"))
			if err != nil {
				t.Fatal(err)
			}
			err = conn.Transaction(func(tx *gorm.DB) error {
				bound, err := store.WithTx(tx, nil)
				if err != nil {
					return err
				}
				if bound.mainCurrency != "CHF" {
					t.Errorf("got main currency %q, want CHF", bound.mainCurrency)
				}
				return nil
			})
			if err != nil {
				t.Fatal(err)
			}
		})
	}
}

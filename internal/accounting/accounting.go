// Package accounting stores accounts, categories and transactions, and calculates balances, share lots and reports.
package accounting

import (
	"context"
	"errors"
	"fmt"

	closuretree "github.com/go-bumbu/closure-tree"
	"gorm.io/gorm"

	"github.com/andresbott/etna/internal/marketdata"
)

type Store struct {
	db           *gorm.DB
	categoryTree *closuretree.Tree
	marketStore  *marketdata.Store
	mainCurrency string
}

// Option is a functional option for configuring a Store.
type Option func(*Store)

// WithMainCurrency sets the main currency used for FX conversion in balance reports.
func WithMainCurrency(c string) Option {
	return func(s *Store) {
		s.mainCurrency = c
	}
}

func NewStore(db *gorm.DB, marketStore *marketdata.Store, opts ...Option) (*Store, error) {
	if db == nil {
		return nil, errors.New("db cannot be nil")
	}

	b := Store{
		db:          db,
		marketStore: marketStore,
	}
	for _, opt := range opts {
		opt(&b)
	}

	stmt := &gorm.Statement{DB: db}
	err := stmt.Parse(&dbAccount{})
	if err != nil {
		return nil, fmt.Errorf("error parsing schema: %w", err)
	}

	err = db.AutoMigrate(&dbAccountProvider{}, &dbAccount{}, &dbTransaction{}, &dbEntry{}, &dbTrade{}, &dbLot{}, &dbLotDisposal{}, &dbPosition{})
	if err != nil {
		return nil, err
	}

	// Migration: remove soft-deleted transactions and drop the deleted_at column.
	// Transactions previously used GORM soft-delete, but this caused ghost records
	// that broke backup export and category-rule reapply (entries were hard-deleted
	// while the transaction row lingered with deleted_at set).
	if db.Migrator().HasColumn(&dbTransaction{}, "deleted_at") {
		if err := db.Exec("DELETE FROM db_transactions WHERE deleted_at IS NOT NULL").Error; err != nil {
			return nil, fmt.Errorf("purge soft-deleted transactions: %w", err)
		}
		if err := db.Migrator().DropColumn(&dbTransaction{}, "deleted_at"); err != nil {
			return nil, fmt.Errorf("drop deleted_at column: %w", err)
		}
	}

	// Migration: flip sign of expense entries in stock sell transactions.
	// Previously these were stored with positive amounts, but regular expenses use negative amounts.
	// This makes them consistent with the expense convention (Amount < 0).
	if err := db.Exec(`UPDATE db_entries SET amount = -amount
		WHERE entry_type = ? AND amount > 0
		AND transaction_id IN (SELECT id FROM db_transactions WHERE type = ?)`,
		expenseEntry, StockSellTransaction).Error; err != nil {
		return nil, fmt.Errorf("migrate stock sell expense sign: %w", err)
	}

	categoryTree, err := closuretree.New(db, dbCategory{}) // init the closure tree, this includes gorm automigrate
	if err != nil {
		return nil, err
	}
	b.categoryTree = categoryTree

	return &b, nil
}

// WithTx returns a copy of the store that runs its queries in tx. The original store is not changed.
// Pass the market data store bound to the same tx: the store reads instruments and prices through it.
//
// It reads the schema first. In SQLite, a transaction that starts with a read cannot write after
// another connection has committed, so write in tx before this call when the transaction writes.
func (store *Store) WithTx(tx *gorm.DB, marketStore *marketdata.Store) (*Store, error) {
	categoryTree, err := closuretree.New(tx, dbCategory{})
	if err != nil {
		return nil, fmt.Errorf("failed to bind category tree: %w", err)
	}
	bound := *store
	bound.db = tx
	bound.categoryTree = categoryTree
	bound.marketStore = marketStore
	return &bound, nil
}

// GetInstrument returns instrument info by id from the marketdata store.
// Returns marketdata.ErrInstrumentNotFound if no marketdata store is set or the instrument is missing.
func (store *Store) GetInstrument(ctx context.Context, id uint) (marketdata.Instrument, error) {
	if store.marketStore == nil {
		return marketdata.Instrument{}, marketdata.ErrInstrumentNotFound
	}
	return store.marketStore.GetInstrument(ctx, id)
}

func NewValidationErr(in string) ValidationError {
	return ValidationError(in)
}

type ValidationError string

func (v ValidationError) Error() string {
	return string(v)
}

func (store *Store) WipeData(ctx context.Context) error {
	tables := []string{
		"db_lot_disposals",
		"db_lots",
		"db_trades",
		"db_positions",
		"db_account_providers",
		"db_accounts",
		"db_transactions",
		"db_entries",
		"db_categories",
	}

	for _, table := range tables {
		db := store.db.WithContext(ctx).Table(table)
		if err := db.Where("1 = 1").Delete(nil).Error; err != nil {
			return fmt.Errorf("failed to delete data in table '%s' : %w", table, err)
		}
	}

	return nil
}

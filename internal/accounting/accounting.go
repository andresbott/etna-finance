// Package accounting stores accounts, categories and transactions, and calculates balances, share lots and reports.
package accounting

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	closuretree "github.com/go-bumbu/closure-tree"
	"gorm.io/gorm"
)

type Store struct {
	db           *gorm.DB
	categoryTree *closuretree.Tree
	marketData   MarketData // nil: no market data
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

func NewStore(db *gorm.DB, marketData MarketData, opts ...Option) (*Store, error) {
	if db == nil {
		return nil, errors.New("db cannot be nil")
	}

	b := Store{
		db:         db,
		marketData: marketData,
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

	if err := migrateLotEntries(db); err != nil {
		return nil, fmt.Errorf("migrate lot entries: %w", err)
	}

	categoryTree, err := closuretree.New(db, dbCategory{}) // init the closure tree, this includes gorm automigrate
	if err != nil {
		return nil, err
	}
	b.categoryTree = categoryTree

	return &b, nil
}

// migrateLotEntries fills the entry fields of the lots and disposals written before they existed. No split exists when
// it runs, so the entered quantities are the stored ones. A lot of a stock transfer gets the date of its trade, and the
// lot that it came from: the oldest lot of the source account with the same instrument, open date and cost.
func migrateLotEntries(db *gorm.DB) error {
	return db.Transaction(func(tx *gorm.DB) error {
		var lots []dbLot
		pending := tx.Where("entry_date IS NULL OR entry_date = ?", time.Time{})
		if err := pending.Order("id").Find(&lots).Error; err != nil {
			return err
		}
		if len(lots) > 0 {
			ids := make([]uint, len(lots))
			for i, lot := range lots {
				ids[i] = lot.ID
			}
			if err := tx.Model(&dbLot{}).Where("id IN ?", ids).Updates(map[string]any{
				"entry_qty":     gorm.Expr("original_qty"),
				"entry_date":    gorm.Expr("open_date"),
				"source_lot_id": 0,
			}).Error; err != nil {
				return err
			}
		}
		for _, lot := range lots {
			if err := migrateTransferLot(tx, lot); err != nil {
				return err
			}
		}
		return tx.Model(&dbLotDisposal{}).Where("entry_qty IS NULL OR entry_qty = 0").
			Update("entry_qty", gorm.Expr("quantity")).Error
	})
}

// migrateTransferLot sets the entry date and the source lot of a lot that a stock transfer created. It leaves other lots
// as they are.
func migrateTransferLot(tx *gorm.DB, lot dbLot) error {
	var in dbTrade
	err := tx.Where("id = ? AND trade_type = ?", lot.TradeID, TransferInTrade).First(&in).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	var transfers int64
	if err := tx.Model(&dbTransaction{}).Where("id = ? AND type = ?", in.TransactionID, StockTransferTransaction).
		Count(&transfers).Error; err != nil {
		return err
	}
	if transfers == 0 {
		return nil // the lot of a vest opens on the vest date
	}
	sourceID, found, err := findSourceLot(tx, lot, in.TransactionID)
	if err != nil {
		return err
	}
	if !found {
		slog.Warn("no source lot found for a transferred lot, a split will not change it",
			slog.Uint64("lot", uint64(lot.ID)), slog.Uint64("transaction", uint64(in.TransactionID)))
	}
	return tx.Model(&dbLot{}).Where("id = ?", lot.ID).
		Updates(map[string]any{"entry_date": in.Date, "source_lot_id": sourceID}).Error
}

// findSourceLot returns the lot that a lot of a stock transfer came from: the oldest lot of the transfer-out account with
// the same instrument, open date and cost.
func findSourceLot(tx *gorm.DB, lot dbLot, transactionID uint) (uint, bool, error) {
	var out dbTrade
	err := tx.Where("transaction_id = ? AND trade_type = ?", transactionID, TransferOutTrade).First(&out).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return 0, false, nil
	}
	if err != nil {
		return 0, false, err
	}
	var candidates []dbLot
	if err := tx.Where("account_id = ? AND instrument_id = ?", out.AccountID, lot.InstrumentID).
		Order("id").Find(&candidates).Error; err != nil {
		return 0, false, err
	}
	for _, c := range candidates {
		if c.OpenDate.Equal(lot.OpenDate) && c.CostPerShare == lot.CostPerShare {
			return c.ID, true, nil
		}
	}
	return 0, false, nil
}

// WithTx returns a copy of the store that runs its queries in tx. The original store is not changed.
// Pass the market data bound to the same tx: the store reads instruments and prices through it.
//
// It reads the schema first. In SQLite, a transaction that starts with a read cannot write after
// another connection has committed, so write in tx before this call when the transaction writes.
func (store *Store) WithTx(tx *gorm.DB, marketData MarketData) (*Store, error) {
	categoryTree, err := closuretree.New(tx, dbCategory{})
	if err != nil {
		return nil, fmt.Errorf("failed to bind category tree: %w", err)
	}
	bound := *store
	bound.db = tx
	bound.categoryTree = categoryTree
	bound.marketData = marketData
	return &bound, nil
}

// GetInstrument returns an instrument by id, or ErrInstrumentNotFound if it is missing or if the store has no market data.
func (store *Store) GetInstrument(ctx context.Context, id uint) (Instrument, error) {
	if store.marketData == nil {
		return Instrument{}, ErrInstrumentNotFound
	}
	return store.marketData.GetInstrument(ctx, id)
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

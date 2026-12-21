package accounting

import (
	"context"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"

	"golang.org/x/text/currency"
	"gorm.io/gorm"
)

type TxType int

const (
	UnknownTransaction TxType = iota
	IncomeTransaction
	ExpenseTransaction
	TransferTransaction
	StockBuyTransaction
	StockSellTransaction
	StockGrantTransaction // position increase without cash (vest, gift, grant, etc.)
	StockTransferTransaction
	LoanTransaction
	BalanceStatusTransaction
	StockVestTransaction
	StockForfeitTransaction
	RevaluationTransaction
)

type dbTransaction struct {
	ID           uint      `gorm:"primaryKey"`
	Date         time.Time `gorm:"not null"`
	Description  string    `gorm:"size:255"`
	Notes        string    `gorm:"size:1024"`
	Type         TxType
	CreatedAt    time.Time
	UpdatedAt    time.Time
	AttachmentID *uint
	Entries      []dbEntry `gorm:"foreignKey:TransactionID"` // One-to-many relationship
	Trades       []dbTrade `gorm:"foreignKey:TransactionID"` // One-to-many for stock operations
}

type Transaction interface {
	isTransaction() // ensure only this package can implement the Transaction interface
}

type baseTx struct{}

func (t baseTx) isTransaction() {}

// EmptyTransaction stands for a stored transaction whose type has no Go type of its own.
type EmptyTransaction struct {
	ID   uint
	Type TxType

	baseTx
}

type Income struct {
	ID           uint
	Description  string
	Notes        string
	Amount       float64
	AccountID    uint
	CategoryID   uint
	Date         time.Time
	AttachmentID *uint

	baseTx
}

type Expense struct {
	ID           uint
	Description  string
	Notes        string
	Amount       float64
	AccountID    uint
	CategoryID   uint
	Date         time.Time
	AttachmentID *uint

	baseTx
}

type Transfer struct {
	ID              uint
	Description     string
	Notes           string
	OriginAmount    float64
	OriginAccountID uint
	TargetAmount    float64
	TargetAccountID uint
	Date            time.Time
	AttachmentID    *uint

	baseTx
}

// StockBuy represents a stock purchase.
// It creates two entries: one on the investment account (securities), one on the cash account (money out).
// Currencies may differ between accounts.
type StockBuy struct {
	ID                  uint
	Description         string
	Notes               string
	Date                time.Time
	InvestmentAccountID uint // account of type Investment (position entry)
	CashAccountID       uint // account of type Cash/Checkin/Savings (money in that account's currency)
	InstrumentID        uint
	Quantity            float64
	TotalAmount         float64 // total cash spent (positive), in cash account currency
	StockAmount         float64 // monetary value of shares (positive), in investment account / instrument currency
	AttachmentID        *uint
	baseTx
}

// StockSell represents a stock sale.
// Creates 2–4 entries: position decrease at cost, capital repatriation, optional P&L, optional fees.
// CostBasis and RealizedGainLoss are computed from replay; Fees is user input.
type StockSell struct {
	ID                  uint
	Description         string
	Notes               string
	Date                time.Time
	InvestmentAccountID uint
	CashAccountID       uint
	InstrumentID        uint
	Quantity            float64
	PricePerShare       float64        // user-supplied sale price per share
	TotalAmount         float64        // gross proceeds (positive)
	Fees                float64        // sell-side fees (optional, default 0)
	CostBasis           float64        // allocated cost from replay (computed)
	RealizedGainLoss    float64        // P&L = totalAmount - costBasis - fees (computed)
	LotSelections       []LotSelection // nil/empty → FIFO; non-nil → manual allocation
	AttachmentID        *uint
	// ShortAfterSplit is read only: a lot that the sell took shares from has more shares taken from it than it had,
	// because a split changed after the sell (see dbLot.ShortQty).
	ShortAfterSplit bool
	baseTx
}

// StockGrant represents a position increase without a cash leg (RSU vest, gift, award, etc.).
// Single entry on a position account (Investment or Grant).
// FairMarketValue is per-share FMV at grant/vest; used for cost basis when shares are sold or transferred.
type StockGrant struct {
	ID              uint
	Description     string
	Notes           string
	Date            time.Time
	AccountID       uint // Investment or Restricted Stock account that receives the shares
	InstrumentID    uint
	Quantity        float64
	FairMarketValue float64 // per-share FMV at grant/vest; 0 if omitted (cost basis = 0 for those shares)
	AttachmentID    *uint
	baseTx
}

// StockTransfer represents a transfer of shares between two position accounts (e.g. RestrictedStock → Investment).
type StockTransfer struct {
	ID              uint
	Description     string
	Notes           string
	Date            time.Time
	SourceAccountID uint // Investment or RestrictedStock
	TargetAccountID uint // Investment or RestrictedStock
	InstrumentID    uint
	Quantity        float64
	AttachmentID    *uint
	baseTx
}

// StockVest represents a vesting event: shares move from a Restricted Stock account to an
// Investment account, lot cost basis is updated to the market price at vesting, and
// compensation income is recorded for category reporting.
type StockVest struct {
	ID              uint
	Description     string
	Notes           string
	Date            time.Time
	SourceAccountID uint // Restricted Stock account
	TargetAccountID uint // Investment account
	InstrumentID    uint
	Quantity        float64        // total shares vested (derived from trades, authoritative)
	VestingPrice    float64        // market price per share at vesting
	CategoryID      uint           // income category for reporting
	LotSelections   []LotSelection // manual lot selection from restricted stock lots
	AttachmentID    *uint
	baseTx
}

// StockForfeit represents a forfeiture of restricted stock shares. When an employee leaves,
// remaining unvested RSUs are forfeited. This simply closes/reduces lots in the
// restricted stock account. No target account, no income entry, just closing lots.
type StockForfeit struct {
	ID            uint
	Description   string
	Notes         string
	Date          time.Time
	AccountID     uint // restricted stock account
	InstrumentID  uint
	Quantity      float64 // total forfeited (derived from trade)
	LotSelections []LotSelection
	AttachmentID  *uint
	baseTx
}

// BalanceStatus records the real bank statement balance at a point in time.
// It does NOT affect the running balance calculation.
type BalanceStatus struct {
	ID           uint
	Description  string
	Notes        string
	Amount       float64
	AccountID    uint
	Date         time.Time
	AttachmentID *uint
	baseTx
}

// Revaluation adjusts an account's balance to reflect gains/losses (e.g. pension fund value change).
// Amount is the delta (positive = gain, negative = loss). It IS included in balance calculations
// but NOT in category reports.
type Revaluation struct {
	ID           uint
	Description  string
	Notes        string
	Amount       float64 // delta: positive = gain, negative = loss
	Balance      float64 // informative: the target balance the user entered
	AccountID    uint
	Date         time.Time
	AttachmentID *uint
	baseTx
}

var allowedRevaluationAccountTypes = []AccountType{PensionAccountType, SavingsAccountType}

// CreateTransaction creates a new transaction in the DB.
// It delegates to the appropriate CreateX function depending on the input type.
func (store *Store) CreateTransaction(ctx context.Context, input Transaction) (uint, error) {
	switch item := input.(type) {
	case Income:
		return store.CreateIncome(ctx, item)
	case Expense:
		return store.CreateExpense(ctx, item)
	case Transfer:
		return store.CreateTransfer(ctx, item)
	case StockBuy:
		return store.CreateStockBuy(ctx, item)
	case StockSell:
		return store.CreateStockSell(ctx, item)
	case StockGrant:
		return store.CreateStockGrant(ctx, item)
	case StockTransfer:
		return store.CreateStockTransfer(ctx, item)
	case BalanceStatus:
		return store.CreateBalanceStatus(ctx, item)
	case StockVest:
		return store.CreateStockVest(ctx, item)
	case StockForfeit:
		return store.CreateStockForfeit(ctx, item)
	case Revaluation:
		return store.CreateRevaluation(ctx, item)
	default:
		return 0, errors.New("invalid transaction type")
	}
}

func (store *Store) CreateIncome(ctx context.Context, item Income) (uint, error) {
	if item.AccountID == 0 {
		return 0, ValidationError("account id is required")
	}

	acc, err := store.GetAccount(ctx, item.AccountID)
	if err != nil {
		return 0, fmt.Errorf("error creating income: %w", err)
	}
	if !slices.Contains(allowedIncomeAccountTypes, acc.Type) {
		return 0, NewValidationErr(fmt.Sprintf("incompatible account type %s for income transaction", acc.Type.String()))
	}

	if item.CategoryID != 0 {
		cat, err := store.GetCategory(ctx, item.CategoryID)
		if err != nil {
			return 0, fmt.Errorf("error creating income: %w", err)
		}
		if cat.Type != IncomeCategory {
			return 0, NewValidationErr("incompatible category type for Income transaction")
		}
	}

	return store.createChecked(ctx, incomeToDb(item))
}

// createChecked validates and stores a transaction that has only entries.
func (store *Store) createChecked(ctx context.Context, tx dbTransaction) (uint, error) {
	if err := validateTransaction(tx); err != nil {
		return 0, err
	}
	if err := store.db.WithContext(ctx).Create(&tx).Error; err != nil {
		return 0, err
	}
	return tx.ID, nil
}

func incomeToDb(item Income) dbTransaction {
	return dbTransaction{
		Description: item.Description,
		Notes:       item.Notes,
		Date:        item.Date,
		Type:        IncomeTransaction,
		Entries: []dbEntry{
			{
				AccountID:  item.AccountID,
				CategoryID: item.CategoryID,
				Amount:     item.Amount,
				EntryType:  incomeEntry,
			},
		},
	}
}

func (store *Store) CreateExpense(ctx context.Context, item Expense) (uint, error) {
	if item.AccountID == 0 {
		return 0, ValidationError("account id is required")
	}
	acc, err := store.GetAccount(ctx, item.AccountID)
	if err != nil {
		return 0, fmt.Errorf("error creating expense: %w", err)
	}
	if !slices.Contains(allowedExpenseAccountTypes, acc.Type) {
		return 0, NewValidationErr(fmt.Sprintf("incompatible account type %s for expense transaction", acc.Type.String()))
	}

	if item.CategoryID != 0 {
		cat, err := store.GetCategory(ctx, item.CategoryID)
		if err != nil {
			return 0, fmt.Errorf("error creating expense: %w", err)
		}
		if cat.Type != ExpenseCategory {
			return 0, NewValidationErr("incompatible category type for Expense transaction")
		}
	}

	return store.createChecked(ctx, expenseToDb(item))
}

func expenseToDb(item Expense) dbTransaction {
	return dbTransaction{
		Description: item.Description,
		Notes:       item.Notes,
		Date:        item.Date,
		Type:        ExpenseTransaction,
		Entries: []dbEntry{
			{
				AccountID:  item.AccountID,
				CategoryID: item.CategoryID,
				Amount:     -item.Amount,
				EntryType:  expenseEntry,
			},
		},
	}
}

func (store *Store) CreateBalanceStatus(ctx context.Context, item BalanceStatus) (uint, error) {
	if item.AccountID == 0 {
		return 0, ValidationError("account id is required")
	}

	acc, err := store.GetAccount(ctx, item.AccountID)
	if err != nil {
		return 0, fmt.Errorf("error creating balance status: %w", err)
	}
	if !slices.Contains(allowedBalanceStatusAccountTypes, acc.Type) {
		return 0, NewValidationErr(fmt.Sprintf("incompatible account type %s for balance status transaction", acc.Type.String()))
	}

	return store.createChecked(ctx, balanceStatusToDb(item))
}

func balanceStatusToDb(item BalanceStatus) dbTransaction {
	return dbTransaction{
		Description: item.Description,
		Notes:       item.Notes,
		Date:        item.Date,
		Type:        BalanceStatusTransaction,
		Entries: []dbEntry{
			{
				AccountID: item.AccountID,
				Amount:    item.Amount,
				EntryType: balanceStatusEntry,
			},
		},
	}
}

func (store *Store) CreateRevaluation(ctx context.Context, item Revaluation) (uint, error) {
	if item.AccountID == 0 {
		return 0, ValidationError("account id is required")
	}

	acc, err := store.GetAccount(ctx, item.AccountID)
	if err != nil {
		return 0, fmt.Errorf("error creating revaluation: %w", err)
	}
	if !slices.Contains(allowedRevaluationAccountTypes, acc.Type) {
		return 0, NewValidationErr(fmt.Sprintf("incompatible account type %s for revaluation transaction", acc.Type.String()))
	}

	return store.createChecked(ctx, revaluationToDb(item))
}

func revaluationToDb(item Revaluation) dbTransaction {
	return dbTransaction{
		Description: item.Description,
		Notes:       item.Notes,
		Date:        item.Date,
		Type:        RevaluationTransaction,
		Entries: []dbEntry{
			{
				AccountID: item.AccountID,
				Amount:    item.Amount,
				Balance:   item.Balance,
				EntryType: revaluationEntry,
			},
		},
	}
}

func (store *Store) CreateTransfer(ctx context.Context, item Transfer) (uint, error) {
	if item.OriginAccountID == 0 || item.TargetAccountID == 0 {
		return 0, ValidationError("origin and target account IDs are required")
	}

	if item.OriginAccountID == item.TargetAccountID {
		return 0, ValidationError("origin and target account must be different")
	}

	originAcc, err := store.GetAccount(ctx, item.OriginAccountID)
	if err != nil {
		return 0, fmt.Errorf("error creating transfer: %w", err)
	}

	if !slices.Contains(allowedTransferAccountTypes, originAcc.Type) {
		return 0, NewValidationErr(fmt.Sprintf("incompatible account type %s for transfer transaction", originAcc.Type.String()))
	}
	targetAcc, err := store.GetAccount(ctx, item.TargetAccountID)
	if err != nil {
		return 0, fmt.Errorf("error creating transfer: %w", err)
	}
	if !slices.Contains(allowedTransferAccountTypes, targetAcc.Type) {
		return 0, NewValidationErr(fmt.Sprintf("incompatible account type %s for transfer transaction", targetAcc.Type.String()))
	}

	return store.createChecked(ctx, transferToDb(item))
}

func transferToDb(item Transfer) dbTransaction {
	return dbTransaction{
		Description: item.Description,
		Notes:       item.Notes,
		Date:        item.Date,
		Type:        TransferTransaction,
		Entries: []dbEntry{
			{
				AccountID: item.OriginAccountID,
				Amount:    -item.OriginAmount,
				EntryType: transferOutEntry,
			},
			{
				AccountID: item.TargetAccountID,
				Amount:    item.TargetAmount,
				EntryType: transferInEntry,
			},
		},
	}
}

// allowedIncomeAccountTypes lists account types that can receive income transactions.
var allowedIncomeAccountTypes = []AccountType{CashAccountType, CheckinAccountType, SavingsAccountType, LentAccountType, PrepaidExpenseAccountType}

// allowedExpenseAccountTypes lists account types that can have expense transactions.
var allowedExpenseAccountTypes = []AccountType{CashAccountType, CheckinAccountType, SavingsAccountType, LentAccountType, PrepaidExpenseAccountType}

// allowedBalanceStatusAccountTypes lists account types that can have balance status transactions.
var allowedBalanceStatusAccountTypes = []AccountType{CashAccountType, CheckinAccountType, SavingsAccountType, LentAccountType, PrepaidExpenseAccountType}

// allowedTransferAccountTypes lists account types that can participate in transfers.
var allowedTransferAccountTypes = []AccountType{CashAccountType, CheckinAccountType, SavingsAccountType, LentAccountType, PensionAccountType, PrepaidExpenseAccountType}

// allowedStockCashAccountTypes lists account types that can be the cash side of stock buy/sell.
var allowedStockCashAccountTypes = []AccountType{CashAccountType, CheckinAccountType, SavingsAccountType}

var allowedPositionAccountTypes = []AccountType{InvestmentAccountType, RestrictedStockAccountType}

// resolveInstrumentCurrencyFromTx fetches the instrument currency from the existing transaction.
func (store *Store) resolveInstrumentCurrencyFromTx(ctx context.Context, txID uint) (currency.Unit, error) {
	existing, err := store.GetTransaction(ctx, txID)
	if err != nil {
		return currency.Unit{}, fmt.Errorf("error validating currency match: %w", err)
	}
	var existingInstrumentID uint
	switch tx := existing.(type) {
	case StockBuy:
		existingInstrumentID = tx.InstrumentID
	case StockSell:
		existingInstrumentID = tx.InstrumentID
	}
	if existingInstrumentID == 0 {
		return currency.Unit{}, nil
	}
	inst, err := store.GetInstrument(ctx, existingInstrumentID)
	if err != nil {
		return currency.Unit{}, fmt.Errorf("error validating currency match: %w", err)
	}
	return inst.Currency, nil
}

// resolveAccountCurrencyFromTx fetches the investment account currency from the existing transaction.
func (store *Store) resolveAccountCurrencyFromTx(ctx context.Context, txID uint) (currency.Unit, error) {
	existing, err := store.GetTransaction(ctx, txID)
	if err != nil {
		return currency.Unit{}, fmt.Errorf("error validating currency match: %w", err)
	}
	var existingAccountID uint
	switch tx := existing.(type) {
	case StockBuy:
		existingAccountID = tx.InvestmentAccountID
	case StockSell:
		existingAccountID = tx.InvestmentAccountID
	}
	if existingAccountID == 0 {
		return currency.Unit{}, nil
	}
	acc, err := store.GetAccount(ctx, existingAccountID)
	if err != nil {
		return currency.Unit{}, fmt.Errorf("error validating currency match: %w", err)
	}
	return acc.Currency, nil
}

// validateStockCurrencyMatch checks that the instrument currency matches the investment account currency
// during partial updates. If either the account or instrument is being changed, it resolves the other
// from the existing transaction to perform the comparison.
func (store *Store) validateStockCurrencyMatch(
	ctx context.Context, txID uint,
	newAccountID *uint, newInstrumentID *uint,
	newInstrument *Instrument,
) error {
	if newAccountID == nil && newInstrumentID == nil {
		return nil
	}

	var accCurrency, instCurrency currency.Unit

	if newAccountID != nil {
		acc, err := store.GetAccount(ctx, *newAccountID)
		if err != nil {
			return fmt.Errorf("error validating currency match: %w", err)
		}
		accCurrency = acc.Currency
	}

	if newInstrument != nil {
		instCurrency = newInstrument.Currency
	}

	// If only one changed, resolve the other from the existing transaction
	if newAccountID != nil && newInstrumentID == nil {
		var err error
		instCurrency, err = store.resolveInstrumentCurrencyFromTx(ctx, txID)
		if err != nil {
			return err
		}
	} else if newAccountID == nil && newInstrumentID != nil {
		var err error
		accCurrency, err = store.resolveAccountCurrencyFromTx(ctx, txID)
		if err != nil {
			return err
		}
	}

	if accCurrency != (currency.Unit{}) && instCurrency != (currency.Unit{}) && accCurrency != instCurrency {
		return NewValidationErr(fmt.Sprintf(
			"instrument currency %s does not match investment account currency %s",
			instCurrency, accCurrency))
	}
	return nil
}

func (store *Store) CreateStockBuy(ctx context.Context, item StockBuy) (uint, error) {
	if item.InvestmentAccountID == 0 {
		return 0, ValidationError("investment account id is required")
	}
	if item.CashAccountID == 0 {
		return 0, ValidationError("cash account id is required")
	}
	if item.InstrumentID == 0 {
		return 0, ValidationError("instrument id is required")
	}
	if item.Quantity <= 0 {
		return 0, ValidationError("quantity must be positive")
	}
	if item.TotalAmount <= 0 {
		return 0, ValidationError("total amount must be positive")
	}
	if item.StockAmount <= 0 {
		return 0, ValidationError("stock amount must be positive")
	}

	invAcc, err := store.GetAccount(ctx, item.InvestmentAccountID)
	if err != nil {
		return 0, fmt.Errorf("error creating stock buy: %w", err)
	}
	if invAcc.Type != InvestmentAccountType {
		return 0, NewValidationErr("investment account must be an Investment account for stock buy")
	}

	cashAcc, err := store.GetAccount(ctx, item.CashAccountID)
	if err != nil {
		return 0, fmt.Errorf("error creating stock buy: %w", err)
	}
	if !slices.Contains(allowedStockCashAccountTypes, cashAcc.Type) {
		return 0, NewValidationErr("cash account must be Cash, Checkin or Savings for stock buy")
	}

	instrument, err := store.GetInstrument(ctx, item.InstrumentID)
	if err != nil {
		if errors.Is(err, ErrInstrumentNotFound) {
			return 0, ValidationError("instrument not found")
		}
		return 0, fmt.Errorf("error creating stock buy: %w", err)
	}

	if instrument.Currency != invAcc.Currency {
		return 0, NewValidationErr(fmt.Sprintf(
			"instrument currency %s does not match investment account currency %s",
			instrument.Currency, invAcc.Currency))
	}
	if instrument.Currency != cashAcc.Currency {
		return 0, NewValidationErr(fmt.Sprintf(
			"instrument currency %s does not match cash account currency %s",
			instrument.Currency, cashAcc.Currency))
	}

	if err := validateTransaction(stockBuyToDb(item)); err != nil {
		return 0, err
	}
	return store.writeStockBuy(ctx, item, instrument.Currency.String())
}

// writeStockBuy stores a buy without any check.
func (store *Store) writeStockBuy(ctx context.Context, item StockBuy, instrumentCurrency string) (uint, error) {
	splits, err := store.loadSplits(ctx, item.InstrumentID)
	if err != nil {
		return 0, err
	}
	tx := stockBuyToDb(item)
	var txID uint
	err = store.db.WithContext(ctx).Transaction(func(dbTx *gorm.DB) error {
		if err := dbTx.Create(&tx).Error; err != nil {
			return err
		}
		txID = tx.ID

		pricePerShare := 0.0
		if item.Quantity > 0 {
			pricePerShare = item.StockAmount / item.Quantity
		}
		trade := dbTrade{
			TransactionID: tx.ID,
			AccountID:     item.InvestmentAccountID,
			InstrumentID:  item.InstrumentID,
			TradeType:     BuyTrade,
			Quantity:      item.Quantity,
			PricePerShare: pricePerShare,
			TotalAmount:   item.StockAmount,
			Currency:      instrumentCurrency,
			Date:          item.Date,
		}
		return store.createTrade(ctx, dbTx, splits[item.InstrumentID], trade)
	})
	if err != nil {
		return 0, err
	}
	return txID, nil
}

// stockBuyToDb returns a transaction with the cash entry only: trades and lots track the position.
func stockBuyToDb(item StockBuy) dbTransaction {
	return dbTransaction{
		Description: item.Description,
		Notes:       item.Notes,
		Date:        item.Date,
		Type:        StockBuyTransaction,
		Entries: []dbEntry{
			{
				AccountID: item.CashAccountID,
				Amount:    -item.TotalAmount,
				EntryType: stockCashOutEntry,
			},
		},
	}
}

// Note: computeCostBasisForSell and ListStockPositionTransactions have been removed.
// Cost basis is now computed via FIFO lot allocation in lot.go.

func roundMoney(v float64) float64 {
	return math.Round(v*100) / 100
}

// validateStockSell validates all inputs for a stock sell and returns the resolved instrument and computed fees.
func (store *Store) validateStockSell(ctx context.Context, item StockSell) (Instrument, float64, error) {
	if item.InvestmentAccountID == 0 {
		return Instrument{}, 0, ValidationError("investment account id is required")
	}
	if item.CashAccountID == 0 {
		return Instrument{}, 0, ValidationError("cash account id is required")
	}
	if item.InstrumentID == 0 {
		return Instrument{}, 0, ValidationError("instrument id is required")
	}
	if item.Quantity <= 0 {
		return Instrument{}, 0, ValidationError("quantity must be positive")
	}
	if item.TotalAmount <= 0 {
		return Instrument{}, 0, ValidationError("total amount must be positive")
	}
	fees := roundMoney(item.Fees)
	if fees < 0 {
		return Instrument{}, 0, ValidationError("fees cannot be negative")
	}

	invAcc, err := store.GetAccount(ctx, item.InvestmentAccountID)
	if err != nil {
		return Instrument{}, 0, fmt.Errorf("error creating stock sell: %w", err)
	}
	if invAcc.Type != InvestmentAccountType {
		return Instrument{}, 0, NewValidationErr("investment account must be an Investment account for stock sell")
	}

	cashAcc, err := store.GetAccount(ctx, item.CashAccountID)
	if err != nil {
		return Instrument{}, 0, fmt.Errorf("error creating stock sell: %w", err)
	}
	if !slices.Contains(allowedStockCashAccountTypes, cashAcc.Type) {
		return Instrument{}, 0, NewValidationErr("cash account must be Cash, Checkin or Savings for stock sell")
	}

	instrument, err := store.GetInstrument(ctx, item.InstrumentID)
	if err != nil {
		if errors.Is(err, ErrInstrumentNotFound) {
			return Instrument{}, 0, ValidationError("instrument not found")
		}
		return Instrument{}, 0, fmt.Errorf("error creating stock sell: %w", err)
	}

	if instrument.Currency != invAcc.Currency {
		return Instrument{}, 0, NewValidationErr(fmt.Sprintf(
			"instrument currency %s does not match investment account currency %s",
			instrument.Currency, invAcc.Currency))
	}
	if instrument.Currency != cashAcc.Currency {
		return Instrument{}, 0, NewValidationErr(fmt.Sprintf(
			"instrument currency %s does not match cash account currency %s",
			instrument.Currency, cashAcc.Currency))
	}
	return instrument, fees, nil
}

func (store *Store) CreateStockSell(ctx context.Context, item StockSell) (uint, error) {
	instrument, fees, err := store.validateStockSell(ctx, item)
	if err != nil {
		return 0, err
	}
	item.Fees = fees
	if len(item.LotSelections) > 0 {
		if err := checkLotTotal(item.LotSelections, item.Quantity); err != nil {
			return 0, err
		}
	}
	return store.writeStockSell(ctx, item, instrument.Currency.String(), LotQtyEpsilon, validateTransaction)
}

// writeStockSell stores a sell. The only checks are the one on the finished row, and that there are enough
// shares. A lot selection can have up to tolerance more than its lot. Without lot selections, it takes the shares from
// the oldest lots.
func (store *Store) writeStockSell(ctx context.Context, item StockSell, instrumentCurrency string, tolerance float64, check func(dbTransaction) error) (uint, error) {
	splits, err := store.loadSplits(ctx, item.InstrumentID)
	if err != nil {
		return 0, err
	}
	var txID uint
	err = store.db.WithContext(ctx).Transaction(func(dbTx *gorm.DB) error {
		// Create the sell trade first (to get its ID for lot disposals)
		trade := sellTrade(item)
		trade.Currency = instrumentCurrency
		if err := dbTx.Create(&trade).Error; err != nil {
			return err
		}
		costBasis, err := allocateSell(ctx, dbTx, splits[item.InstrumentID], item, tolerance, trade.ID)
		if err != nil {
			return err
		}

		tx := dbTransaction{
			Description: item.Description,
			Notes:       item.Notes,
			Date:        item.Date,
			Type:        StockSellTransaction,
			Entries:     sellEntries(item, item.Fees, costBasis),
		}
		if err := check(tx); err != nil {
			return err
		}
		if err := dbTx.Create(&tx).Error; err != nil {
			return err
		}
		txID = tx.ID

		// Update trade with transaction ID
		if err := dbTx.Model(&trade).Update("transaction_id", tx.ID).Error; err != nil {
			return err
		}

		// Update position
		return store.updatePosition(ctx, dbTx, splits[item.InstrumentID], item.InvestmentAccountID, item.InstrumentID)
	})
	if err != nil {
		return 0, err
	}
	return txID, nil
}

// sellTrade returns the trade of a sell, without the transaction and the currency. Without a price per share, it
// calculates it from the total amount.
func sellTrade(item StockSell) dbTrade {
	pricePerShare := item.PricePerShare
	if pricePerShare == 0 && item.Quantity > 0 {
		pricePerShare = item.TotalAmount / item.Quantity
	}
	return dbTrade{
		AccountID:     item.InvestmentAccountID,
		InstrumentID:  item.InstrumentID,
		TradeType:     SellTrade,
		Quantity:      item.Quantity,
		PricePerShare: pricePerShare,
		TotalAmount:   item.TotalAmount,
		Date:          item.Date,
	}
}

// allocateSell takes the shares of a sell from the selected lots, or from the oldest ones without a selection. It
// returns their cost, rounded to cents. splits are the active splits of the instrument.
func allocateSell(ctx context.Context, dbTx *gorm.DB, splits []Split, item StockSell, tolerance float64, tradeID uint) (float64, error) {
	var costBasis float64
	var err error
	if len(item.LotSelections) > 0 {
		costBasis, err = allocateLotsManual(ctx, dbTx, splits, item.LotSelections, tolerance, item.TotalAmount, item.Quantity, item.Date, tradeID)
	} else {
		costBasis, err = allocateLotsForSell(ctx, dbTx, splits, item.InvestmentAccountID, item.InstrumentID, item.Quantity, item.TotalAmount, item.Date, tradeID)
	}
	if err != nil {
		return 0, err
	}
	return roundMoney(costBasis), nil
}

// sellEntries returns the entries of a sell: the cash, the gain or loss, the fees, and the cost that leaves the position.
// A loss and the fees are negative, as in a regular expense.
func sellEntries(item StockSell, fees, costBasis float64) []dbEntry {
	entries := []dbEntry{{AccountID: item.CashAccountID, Amount: item.TotalAmount - fees, EntryType: stockCashInEntry}}
	realizedGainLoss := roundMoney(item.TotalAmount - fees - costBasis)
	if realizedGainLoss > 0 {
		entries = append(entries, dbEntry{AccountID: item.CashAccountID, Amount: realizedGainLoss, EntryType: incomeEntry})
	} else if realizedGainLoss < 0 {
		entries = append(entries, dbEntry{AccountID: item.CashAccountID, Amount: realizedGainLoss, EntryType: expenseEntry})
	}
	if fees > 0 {
		entries = append(entries, dbEntry{AccountID: item.CashAccountID, Amount: -fees, EntryType: expenseEntry})
	}
	if costBasis != 0 {
		entries = append(entries, dbEntry{AccountID: item.InvestmentAccountID, Amount: -costBasis, EntryType: stockSellEntry})
	}
	return entries
}

func (store *Store) CreateStockGrant(ctx context.Context, item StockGrant) (uint, error) {
	if item.AccountID == 0 {
		return 0, ValidationError("account id is required")
	}
	if item.InstrumentID == 0 {
		return 0, ValidationError("instrument id is required")
	}
	if item.Quantity <= 0 {
		return 0, ValidationError("quantity must be positive")
	}

	acc, err := store.GetAccount(ctx, item.AccountID)
	if err != nil {
		return 0, fmt.Errorf("error creating stock grant: %w", err)
	}
	if !slices.Contains(allowedPositionAccountTypes, acc.Type) {
		return 0, NewValidationErr("account must be Investment or RestrictedStock for stock grant")
	}

	instrument, err := store.GetInstrument(ctx, item.InstrumentID)
	if err != nil {
		if errors.Is(err, ErrInstrumentNotFound) {
			return 0, ValidationError("instrument not found")
		}
		return 0, fmt.Errorf("error creating stock grant: %w", err)
	}

	if instrument.Currency != acc.Currency {
		return 0, NewValidationErr(fmt.Sprintf(
			"instrument currency %s does not match account currency %s",
			instrument.Currency, acc.Currency))
	}

	if item.FairMarketValue < 0 {
		return 0, ValidationError("fair market value cannot be negative")
	}
	if item.Description == "" {
		return 0, NewValidationErr("description cannot be empty")
	}
	if item.Date.IsZero() {
		return 0, NewValidationErr("date cannot be zero")
	}
	return store.writeStockGrant(ctx, item, instrument.Currency.String())
}

// writeStockGrant stores a grant without any check.
func (store *Store) writeStockGrant(ctx context.Context, item StockGrant, instrumentCurrency string) (uint, error) {
	// Grant: no cash movement, so no entries in db_entries. Only trade + lot + position.
	tx := dbTransaction{
		Description: item.Description,
		Notes:       item.Notes,
		Date:        item.Date,
		Type:        StockGrantTransaction,
	}

	splits, err := store.loadSplits(ctx, item.InstrumentID)
	if err != nil {
		return 0, err
	}
	var txID uint
	err = store.db.WithContext(ctx).Transaction(func(dbTx *gorm.DB) error {
		if err := dbTx.Create(&tx).Error; err != nil {
			return err
		}
		txID = tx.ID

		trade := dbTrade{
			TransactionID: tx.ID,
			AccountID:     item.AccountID,
			InstrumentID:  item.InstrumentID,
			TradeType:     GrantTrade,
			Quantity:      item.Quantity,
			PricePerShare: item.FairMarketValue,
			TotalAmount:   item.FairMarketValue * item.Quantity,
			Currency:      instrumentCurrency,
			Date:          item.Date,
		}
		return store.createTrade(ctx, dbTx, splits[item.InstrumentID], trade)
	})
	if err != nil {
		return 0, err
	}
	return txID, nil
}

// validateStockTransfer validates all inputs for a stock transfer.
func (store *Store) validateStockTransfer(ctx context.Context, item StockTransfer) error {
	if item.SourceAccountID == 0 || item.TargetAccountID == 0 {
		return ValidationError("source and target account ids are required")
	}
	if item.SourceAccountID == item.TargetAccountID {
		return ValidationError("source and target accounts must be different")
	}
	if item.InstrumentID == 0 {
		return ValidationError("instrument id is required")
	}
	if item.Quantity <= 0 {
		return ValidationError("quantity must be positive")
	}
	if item.Description == "" {
		return NewValidationErr("description cannot be empty")
	}
	if item.Date.IsZero() {
		return NewValidationErr("date cannot be zero")
	}

	srcAcc, err := store.GetAccount(ctx, item.SourceAccountID)
	if err != nil {
		return fmt.Errorf("error creating stock transfer: %w", err)
	}
	if !slices.Contains(allowedPositionAccountTypes, srcAcc.Type) {
		return NewValidationErr("source account must be Investment or RestrictedStock for stock transfer")
	}

	tgtAcc, err := store.GetAccount(ctx, item.TargetAccountID)
	if err != nil {
		return fmt.Errorf("error creating stock transfer: %w", err)
	}
	if !slices.Contains(allowedPositionAccountTypes, tgtAcc.Type) {
		return NewValidationErr("target account must be Investment or RestrictedStock for stock transfer")
	}

	instrument, err := store.GetInstrument(ctx, item.InstrumentID)
	if err != nil {
		if errors.Is(err, ErrInstrumentNotFound) {
			return ValidationError("instrument not found")
		}
		return fmt.Errorf("error creating stock transfer: %w", err)
	}

	if instrument.Currency != srcAcc.Currency {
		return NewValidationErr(fmt.Sprintf(
			"instrument currency %s does not match source account currency %s",
			instrument.Currency, srcAcc.Currency))
	}
	if instrument.Currency != tgtAcc.Currency {
		return NewValidationErr(fmt.Sprintf(
			"instrument currency %s does not match target account currency %s",
			instrument.Currency, tgtAcc.Currency))
	}
	return nil
}

// validateStockVest validates all inputs for a stock vest transaction.
func (store *Store) validateStockVest(ctx context.Context, item StockVest) error {
	if item.SourceAccountID == 0 {
		return ValidationError("source account is required")
	}
	if item.TargetAccountID == 0 {
		return ValidationError("target account is required")
	}
	if item.SourceAccountID == item.TargetAccountID {
		return ValidationError("source and target must be different accounts")
	}
	if item.InstrumentID == 0 {
		return ValidationError("instrument is required")
	}
	if len(item.LotSelections) == 0 {
		return ValidationError("lot selections are required")
	}
	if item.VestingPrice <= 0 {
		return ValidationError("vesting price must be greater than 0")
	}
	if item.CategoryID == 0 {
		return ValidationError("category is required")
	}

	cat, err := store.GetCategory(ctx, item.CategoryID)
	if err != nil {
		return fmt.Errorf("error validating stock vest: %w", err)
	}
	if cat.Type != IncomeCategory {
		return ValidationError("category must be an income category for stock vest")
	}

	sourceAccount, err := store.GetAccount(ctx, item.SourceAccountID)
	if err != nil {
		return err
	}
	if sourceAccount.Type != RestrictedStockAccountType {
		return ValidationError("source account must be a restricted stock account")
	}

	targetAccount, err := store.GetAccount(ctx, item.TargetAccountID)
	if err != nil {
		return err
	}
	if targetAccount.Type != InvestmentAccountType {
		return ValidationError("target account must be an investment account")
	}

	return nil
}

// validateStockVestFields validates all StockVest fields except LotSelections.
// Used by UpdateStockVest where lot selections are reconstructed later if not provided.
func (store *Store) validateStockVestFields(ctx context.Context, item StockVest) error {
	if item.SourceAccountID == 0 {
		return ValidationError("source account is required")
	}
	if item.TargetAccountID == 0 {
		return ValidationError("target account is required")
	}
	if item.SourceAccountID == item.TargetAccountID {
		return ValidationError("source and target must be different accounts")
	}
	if item.InstrumentID == 0 {
		return ValidationError("instrument is required")
	}
	if item.VestingPrice <= 0 {
		return ValidationError("vesting price must be greater than 0")
	}
	if item.CategoryID == 0 {
		return ValidationError("category is required")
	}

	cat, err := store.GetCategory(ctx, item.CategoryID)
	if err != nil {
		return fmt.Errorf("error validating stock vest: %w", err)
	}
	if cat.Type != IncomeCategory {
		return ValidationError("category must be an income category for stock vest")
	}

	sourceAccount, err := store.GetAccount(ctx, item.SourceAccountID)
	if err != nil {
		return err
	}
	if sourceAccount.Type != RestrictedStockAccountType {
		return ValidationError("source account must be a restricted stock account")
	}

	targetAccount, err := store.GetAccount(ctx, item.TargetAccountID)
	if err != nil {
		return err
	}
	if targetAccount.Type != InvestmentAccountType {
		return ValidationError("target account must be an investment account")
	}

	return nil
}

func (store *Store) CreateStockTransfer(ctx context.Context, item StockTransfer) (uint, error) {
	if err := store.validateStockTransfer(ctx, item); err != nil {
		return 0, err
	}
	return store.writeStockTransfer(ctx, item, item.Quantity, nil)
}

// writeStockTransfer stores a transfer. The only check is that the source has lotQuantity shares to move. Without lot
// selections, it moves the shares of the oldest lots.
func (store *Store) writeStockTransfer(ctx context.Context, item StockTransfer, lotQuantity float64, selections []LotSelection) (uint, error) {
	splits, err := store.loadSplits(ctx, item.InstrumentID)
	if err != nil {
		return 0, err
	}

	// Transfer: no cash movement, lot transfer logic + trade records for metadata.
	tx := dbTransaction{
		Description: item.Description,
		Notes:       item.Notes,
		Date:        item.Date,
		Type:        StockTransferTransaction,
	}

	var txID uint
	err = store.db.WithContext(ctx).Transaction(func(dbTx *gorm.DB) error {
		if err := dbTx.Create(&tx).Error; err != nil {
			return err
		}
		txID = tx.ID

		// Create trade records for metadata (source out + target in)
		outTrade := dbTrade{
			TransactionID: tx.ID,
			AccountID:     item.SourceAccountID,
			InstrumentID:  item.InstrumentID,
			TradeType:     TransferOutTrade,
			Quantity:      item.Quantity,
			Date:          item.Date,
		}
		if err := dbTx.Create(&outTrade).Error; err != nil {
			return err
		}
		inTrade := dbTrade{
			TransactionID: tx.ID,
			AccountID:     item.TargetAccountID,
			InstrumentID:  item.InstrumentID,
			TradeType:     TransferInTrade,
			Quantity:      item.Quantity,
			Date:          item.Date,
		}
		if err := dbTx.Create(&inTrade).Error; err != nil {
			return err
		}

		// Transfer lots from source to target
		if err := transferLots(ctx, dbTx, splits[item.InstrumentID], item.SourceAccountID, item.TargetAccountID, item.InstrumentID, lotQuantity, selections, item.Date, inTrade.ID); err != nil {
			return err
		}

		// Update positions for both accounts
		if err := store.updatePosition(ctx, dbTx, splits[item.InstrumentID], item.SourceAccountID, item.InstrumentID); err != nil {
			return err
		}
		return store.updatePosition(ctx, dbTx, splits[item.InstrumentID], item.TargetAccountID, item.InstrumentID)
	})
	if err != nil {
		return 0, err
	}
	return txID, nil
}

func (store *Store) CreateStockVest(ctx context.Context, item StockVest) (uint, error) {
	if err := store.validateStockVest(ctx, item); err != nil {
		return 0, err
	}

	totalQuantity := 0.0
	for _, sel := range item.LotSelections {
		totalQuantity += sel.Quantity
	}

	if totalQuantity <= 0 {
		return 0, ValidationError("total vesting quantity must be greater than 0")
	}
	item.Quantity = totalQuantity
	return store.writeStockVest(ctx, item, LotQtyEpsilon)
}

// writeStockVest stores a vest. The only checks are those of the lot selections, see vestLots.
func (store *Store) writeStockVest(ctx context.Context, item StockVest, tolerance float64) (uint, error) {
	splits, err := store.loadSplits(ctx, item.InstrumentID)
	if err != nil {
		return 0, err
	}

	tx := dbTransaction{
		Description: item.Description,
		Notes:       item.Notes,
		Date:        item.Date,
		Type:        StockVestTransaction,
	}

	var txID uint
	err = store.db.WithContext(ctx).Transaction(func(dbTx *gorm.DB) error {
		if err := dbTx.Create(&tx).Error; err != nil {
			return err
		}
		txID = tx.ID

		// Create income entry for category tracking
		incomeAmount := roundMoney(item.VestingPrice * item.Quantity)
		entry := dbEntry{
			TransactionID: tx.ID,
			AccountID:     item.TargetAccountID,
			Amount:        incomeAmount,
			EntryType:     stockVestIncomeEntry,
			CategoryID:    item.CategoryID,
		}
		if err := dbTx.Create(&entry).Error; err != nil {
			return err
		}

		// Create trade records for metadata
		outTrade := dbTrade{
			TransactionID: tx.ID,
			AccountID:     item.SourceAccountID,
			InstrumentID:  item.InstrumentID,
			TradeType:     TransferOutTrade,
			Quantity:      item.Quantity,
			Date:          item.Date,
		}
		if err := dbTx.Create(&outTrade).Error; err != nil {
			return err
		}
		inTrade := dbTrade{
			TransactionID: tx.ID,
			AccountID:     item.TargetAccountID,
			InstrumentID:  item.InstrumentID,
			TradeType:     TransferInTrade,
			Quantity:      item.Quantity,
			PricePerShare: item.VestingPrice,
			Date:          item.Date,
		}
		if err := dbTx.Create(&inTrade).Error; err != nil {
			return err
		}

		// Vest lots: close/reduce source, create new with vesting price
		if err := vestLots(ctx, dbTx, splits[item.InstrumentID], item.LotSelections, tolerance, item.VestingPrice, item.Date, inTrade.ID, item.SourceAccountID, item.TargetAccountID, item.InstrumentID); err != nil {
			return err
		}

		// Update positions for both accounts
		if err := store.updatePosition(ctx, dbTx, splits[item.InstrumentID], item.SourceAccountID, item.InstrumentID); err != nil {
			return err
		}
		return store.updatePosition(ctx, dbTx, splits[item.InstrumentID], item.TargetAccountID, item.InstrumentID)
	})
	if err != nil {
		return 0, err
	}
	return txID, nil
}

func validateTransaction(tx dbTransaction) error {
	if tx.Description == "" {
		return NewValidationErr("description cannot be empty")
	}
	if tx.Date.IsZero() {
		return NewValidationErr("date cannot be zero")
	}
	for _, entry := range tx.Entries {
		if entry.Amount == 0 {
			return NewValidationErr("amount cannot be zero")
		}
		if entry.AccountID == 0 {
			return NewValidationErr("account id cannot be zero")
		}
	}
	return nil
}

var (
	ErrTransactionNotFound     = errors.New("transaction not found")
	ErrTransactionTypeNotFound = errors.New("transaction type not found")
	ErrEntryNotFound           = errors.New("transaction entry not found")
)

// GetTransaction Returns a transaction after reading it from the DB
// Note that type assertion needs to be used to transform the Transaction into a specific type.
func (store *Store) GetTransaction(ctx context.Context, id uint) (Transaction, error) {
	var payload dbTransaction
	q := store.db.WithContext(ctx).Preload("Entries").Preload("Trades").Where("id = ?", id).First(&payload)
	if q.Error != nil {
		if errors.Is(q.Error, gorm.ErrRecordNotFound) {
			return nil, ErrTransactionNotFound
		}
		return nil, q.Error
	}
	tr, err := publicTransactions(payload)
	if err != nil {
		return nil, err
	}
	// Populate lot selections from stored disposals for sell/vest/forfeit.
	switch v := tr.(type) {
	case StockSell:
		if sels := store.populateLotSelectionsFromDisposals(ctx, payload.Trades, SellTrade); sels != nil {
			v.LotSelections = sels
		}
		short, err := store.sellShortAfterSplit(ctx, payload.Trades)
		if err != nil {
			return nil, err
		}
		v.ShortAfterSplit = short
		tr = v
	case StockVest:
		if sels := store.populateLotSelectionsFromDisposals(ctx, payload.Trades, TransferInTrade); sels != nil {
			v.LotSelections = sels
			tr = v
		}
	case StockForfeit:
		if sels := store.populateLotSelectionsFromDisposals(ctx, payload.Trades, ForfeitTrade); sels != nil {
			v.LotSelections = sels
			tr = v
		}
	}
	return tr, nil
}

// publicTransactions takes a db representation of the transaction and returns a specific type.
func publicTransactions(in dbTransaction) (Transaction, error) {
	switch in.Type {
	case IncomeTransaction:
		return incomeFromDb(in)
	case ExpenseTransaction:
		return expenseFromDb(in)
	case TransferTransaction:
		return transferFromDb(in)
	case StockBuyTransaction:
		return stockBuyFromDb(in)
	case StockSellTransaction:
		return stockSellFromDb(in)
	case StockGrantTransaction:
		return stockGrantFromDb(in)
	case StockTransferTransaction:
		return stockTransferFromDb(in)
	case BalanceStatusTransaction:
		return balanceStatusFromDb(in)
	case RevaluationTransaction:
		return revaluationFromDb(in)
	case StockVestTransaction:
		return stockVestFromDb(in)
	case StockForfeitTransaction:
		return stockForfeitFromDb(in)
	default:
		return EmptyTransaction{}, ErrTransactionTypeNotFound
	}
}

func incomeFromDb(in dbTransaction) (Transaction, error) {
	return Income{
		Description:  in.Description,
		Notes:        in.Notes,
		Date:         in.Date,
		Amount:       in.Entries[0].Amount,
		AccountID:    in.Entries[0].AccountID,
		CategoryID:   in.Entries[0].CategoryID,
		AttachmentID: in.AttachmentID,
	}, nil
}

func balanceStatusFromDb(in dbTransaction) (Transaction, error) {
	return BalanceStatus{
		ID:           in.ID,
		Description:  in.Description,
		Notes:        in.Notes,
		Date:         in.Date,
		Amount:       in.Entries[0].Amount,
		AccountID:    in.Entries[0].AccountID,
		AttachmentID: in.AttachmentID,
	}, nil
}

func revaluationFromDb(in dbTransaction) (Transaction, error) {
	return Revaluation{
		ID:           in.ID,
		Description:  in.Description,
		Notes:        in.Notes,
		Date:         in.Date,
		Amount:       in.Entries[0].Amount,
		Balance:      in.Entries[0].Balance,
		AccountID:    in.Entries[0].AccountID,
		AttachmentID: in.AttachmentID,
	}, nil
}

func expenseFromDb(in dbTransaction) (Transaction, error) {
	return Expense{
		Description:  in.Description,
		Notes:        in.Notes,
		Date:         in.Date,
		Amount:       -in.Entries[0].Amount,
		AccountID:    in.Entries[0].AccountID,
		CategoryID:   in.Entries[0].CategoryID,
		AttachmentID: in.AttachmentID,
	}, nil
}

func transferFromDb(in dbTransaction) (Transaction, error) {
	var inEntity, outEntry dbEntry
	for _, entry := range in.Entries {
		switch entry.EntryType {
		case transferInEntry:
			inEntity = entry
		case transferOutEntry:
			outEntry = entry
		default:
			return nil, fmt.Errorf("unexpected entry type: %v found in transfer", entry.EntryType)
		}
	}
	return Transfer{
		Description:     in.Description,
		Notes:           in.Notes,
		OriginAmount:    -outEntry.Amount,
		OriginAccountID: outEntry.AccountID,
		TargetAmount:    inEntity.Amount,
		TargetAccountID: inEntity.AccountID,
		Date:            in.Date,
		AttachmentID:    in.AttachmentID,
	}, nil
}

func stockBuyFromDb(in dbTransaction) (Transaction, error) {
	// Read trade data
	var trade *dbTrade
	for i := range in.Trades {
		if in.Trades[i].TradeType == BuyTrade {
			trade = &in.Trades[i]
			break
		}
	}

	// Find cash entry
	var cashEntry *dbEntry
	for i := range in.Entries {
		if in.Entries[i].EntryType == stockCashOutEntry {
			cashEntry = &in.Entries[i]
			break
		}
	}

	if trade == nil || cashEntry == nil {
		return nil, errors.New("stock buy transaction must have trade and cash entry")
	}
	return StockBuy{
		ID:                  in.ID,
		Description:         in.Description,
		Notes:               in.Notes,
		Date:                in.Date,
		InvestmentAccountID: trade.AccountID,
		CashAccountID:       cashEntry.AccountID,
		InstrumentID:        trade.InstrumentID,
		Quantity:            trade.Quantity,
		TotalAmount:         -cashEntry.Amount,
		StockAmount:         trade.TotalAmount,
		AttachmentID:        in.AttachmentID,
	}, nil
}

// deriveCostBasis computes lossAmount and fees from the expense entries of a stock sell transaction.
// Two expense entries: the larger is the realized loss, the smaller is fees.
// One expense entry: it is fees if there is also income (gain scenario), otherwise it is a loss.
func deriveCostBasis(expenseAmounts []float64, incomeAmount float64) (lossAmount, fees float64) {
	if len(expenseAmounts) == 2 {
		if expenseAmounts[0] >= expenseAmounts[1] {
			return expenseAmounts[0], expenseAmounts[1]
		}
		return expenseAmounts[1], expenseAmounts[0]
	}
	if len(expenseAmounts) == 1 {
		if incomeAmount > 0 {
			return 0, expenseAmounts[0]
		}
		return expenseAmounts[0], 0
	}
	return 0, 0
}

func stockSellFromDb(in dbTransaction) (Transaction, error) {
	// Read trade data
	var trade *dbTrade
	for i := range in.Trades {
		if in.Trades[i].TradeType == SellTrade {
			trade = &in.Trades[i]
			break
		}
	}

	// Find cash entries
	var cashEntry *dbEntry
	var incomeAmount float64
	var expenseAmounts []float64
	for i := range in.Entries {
		e := &in.Entries[i]
		switch e.EntryType {
		case stockCashInEntry:
			cashEntry = e
		case incomeEntry:
			incomeAmount += e.Amount
		case expenseEntry:
			expenseAmounts = append(expenseAmounts, math.Abs(e.Amount))
		default:
			// the other entry types do not count for a sell: its shares come from the trade
		}
	}

	if trade == nil {
		return nil, errors.New("stock sell transaction must have a sell trade")
	}

	// Derive cost basis from lot disposals or compute from entries
	totalAmount := trade.TotalAmount
	lossAmount, fees := deriveCostBasis(expenseAmounts, incomeAmount)
	realizedGainLoss := incomeAmount - lossAmount
	costBasis := roundMoney(totalAmount - fees - realizedGainLoss)

	cashAccountID := uint(0)
	if cashEntry != nil {
		cashAccountID = cashEntry.AccountID
	}

	return StockSell{
		ID:                  in.ID,
		Description:         in.Description,
		Notes:               in.Notes,
		Date:                in.Date,
		InvestmentAccountID: trade.AccountID,
		CashAccountID:       cashAccountID,
		InstrumentID:        trade.InstrumentID,
		Quantity:            trade.Quantity,
		PricePerShare:       trade.PricePerShare,
		TotalAmount:         totalAmount,
		CostBasis:           costBasis,
		RealizedGainLoss:    realizedGainLoss,
		Fees:                fees,
		AttachmentID:        in.AttachmentID,
	}, nil
}

func stockGrantFromDb(in dbTransaction) (Transaction, error) {
	var trade *dbTrade
	for i := range in.Trades {
		if in.Trades[i].TradeType == GrantTrade {
			trade = &in.Trades[i]
			break
		}
	}
	if trade == nil {
		return nil, errors.New("stock grant transaction must have a grant trade")
	}
	return StockGrant{
		ID:              in.ID,
		Description:     in.Description,
		Notes:           in.Notes,
		Date:            in.Date,
		AccountID:       trade.AccountID,
		InstrumentID:    trade.InstrumentID,
		Quantity:        trade.Quantity,
		FairMarketValue: trade.PricePerShare,
		AttachmentID:    in.AttachmentID,
	}, nil
}

func stockTransferFromDb(in dbTransaction) (Transaction, error) {
	var outTrade, inTrade *dbTrade
	for i := range in.Trades {
		t := &in.Trades[i]
		switch t.TradeType {
		case TransferOutTrade:
			outTrade = t
		case TransferInTrade:
			inTrade = t
		default:
			// only the pair of transfer trades counts here
		}
	}
	if outTrade == nil || inTrade == nil {
		return nil, errors.New("stock transfer transaction must have out and in trade records")
	}
	return StockTransfer{
		ID:              in.ID,
		Description:     in.Description,
		Notes:           in.Notes,
		Date:            in.Date,
		SourceAccountID: outTrade.AccountID,
		TargetAccountID: inTrade.AccountID,
		InstrumentID:    outTrade.InstrumentID,
		Quantity:        outTrade.Quantity,
		AttachmentID:    in.AttachmentID,
	}, nil
}

func stockVestFromDb(in dbTransaction) (Transaction, error) {
	var outTrade, inTrade *dbTrade
	for i := range in.Trades {
		t := &in.Trades[i]
		switch t.TradeType {
		case TransferOutTrade:
			outTrade = t
		case TransferInTrade:
			inTrade = t
		default:
			// only the pair of transfer trades counts here
		}
	}
	if outTrade == nil || inTrade == nil {
		return nil, errors.New("stock vest transaction must have out and in trade records")
	}

	var categoryID uint
	for _, e := range in.Entries {
		if e.EntryType == stockVestIncomeEntry {
			categoryID = e.CategoryID
			break
		}
	}

	return StockVest{
		ID:              in.ID,
		Description:     in.Description,
		Notes:           in.Notes,
		Date:            in.Date,
		SourceAccountID: outTrade.AccountID,
		TargetAccountID: inTrade.AccountID,
		InstrumentID:    outTrade.InstrumentID,
		Quantity:        outTrade.Quantity,
		VestingPrice:    inTrade.PricePerShare,
		CategoryID:      categoryID,
		AttachmentID:    in.AttachmentID,
	}, nil
}

// guardGrantHasDownstream blocks deletion/update of a grant when any of its lots
// have been partially or fully consumed by downstream operations (vests, transfers, sells).
// A lot is considered "consumed" when its current Quantity is less than its OriginalQty.
func (store *Store) guardGrantHasDownstream(ctx context.Context, tx *gorm.DB, transactionID uint) error {
	var trades []dbTrade
	if err := tx.WithContext(ctx).Where("transaction_id = ?", transactionID).Find(&trades).Error; err != nil {
		return err
	}
	for _, trade := range trades {
		if trade.TradeType != GrantTrade {
			continue
		}
		var lots []dbLot
		if err := tx.WithContext(ctx).Where("trade_id = ?", trade.ID).Find(&lots).Error; err != nil {
			return err
		}
		for _, lot := range lots {
			if lot.Quantity < lot.OriginalQty-0.0001 {
				return ValidationError("cannot delete grant: some shares have been used by downstream transactions (vests, transfers, or sells)")
			}
		}
	}
	return nil
}

// guardVestHasDownstream blocks deletion/update of a vest when any of the
// vested (target) lots have been consumed by downstream operations: sells
// (lot disposals) or transfers (Quantity < OriginalQty).
func (store *Store) guardVestHasDownstream(ctx context.Context, tx *gorm.DB, transactionID uint) error {
	var trades []dbTrade
	if err := tx.WithContext(ctx).Where("transaction_id = ?", transactionID).Find(&trades).Error; err != nil {
		return err
	}
	for _, trade := range trades {
		if trade.TradeType != TransferInTrade {
			continue
		}
		var targetLots []dbLot
		if err := tx.WithContext(ctx).Where("trade_id = ?", trade.ID).Find(&targetLots).Error; err != nil {
			return err
		}
		if len(targetLots) == 0 {
			continue
		}
		targetLotIDs := make([]uint, len(targetLots))
		for i, tl := range targetLots {
			targetLotIDs[i] = tl.ID
		}
		// Check for sells (lot disposals). Ignore disposals that:
		//  - reference a sell trade that no longer exists (orphans left behind when a
		//    sell could not be fully cascaded), and
		//  - have a negligible (dust) quantity from floating-point accumulation in FIFO
		//    allocation; these represent no real shares but would otherwise block the
		//    vest from ever being deleted.
		var disposalCount int64
		if err := tx.WithContext(ctx).Model(&dbLotDisposal{}).
			Where("lot_id IN ?", targetLotIDs).
			Where("sell_trade_id IN (?)", tx.Model(&dbTrade{}).Select("id")).
			Where("quantity > ?", LotQtyEpsilon).
			Count(&disposalCount).Error; err != nil {
			return err
		}
		if disposalCount > 0 {
			return ValidationError("cannot modify vest: some vested shares have been sold")
		}
		// Check for transfers or other consumption (Quantity < OriginalQty)
		for _, tl := range targetLots {
			if tl.Quantity < tl.OriginalQty-0.0001 {
				return ValidationError("cannot modify vest: some vested shares have been used by downstream transactions (transfers or sells)")
			}
		}
	}
	return nil
}

// guardTransferHasDownstream blocks deletion/update of a stock transfer when
// any of the transferred (target) lots have been consumed by downstream
// operations: sells (lot disposals) or further transfers (Quantity < OriginalQty).
func (store *Store) guardTransferHasDownstream(ctx context.Context, tx *gorm.DB, transactionID uint) error {
	var trades []dbTrade
	if err := tx.WithContext(ctx).Where("transaction_id = ?", transactionID).Find(&trades).Error; err != nil {
		return err
	}
	for _, trade := range trades {
		if trade.TradeType != TransferInTrade {
			continue
		}
		var targetLots []dbLot
		if err := tx.WithContext(ctx).Where("trade_id = ?", trade.ID).Find(&targetLots).Error; err != nil {
			return err
		}
		for _, tl := range targetLots {
			if tl.Quantity < tl.OriginalQty-0.0001 {
				return ValidationError("cannot modify transfer: some transferred shares have been used by downstream transactions")
			}
		}
		if len(targetLots) == 0 {
			continue
		}
		targetLotIDs := make([]uint, len(targetLots))
		for i, tl := range targetLots {
			targetLotIDs[i] = tl.ID
		}
		// Only count disposals whose sell trade still exists and that represent a
		// non-negligible quantity; orphaned or dust disposals must not permanently
		// block deletion of the transfer.
		var disposalCount int64
		if err := tx.WithContext(ctx).Model(&dbLotDisposal{}).
			Where("lot_id IN ?", targetLotIDs).
			Where("sell_trade_id IN (?)", tx.Model(&dbTrade{}).Select("id")).
			Where("quantity > ?", LotQtyEpsilon).
			Count(&disposalCount).Error; err != nil {
			return err
		}
		if disposalCount > 0 {
			return ValidationError("cannot modify transfer: some transferred shares have been sold")
		}
	}
	return nil
}

// restoreSourceLots adds back quantities from target lots (created by a TransferInTrade)
// to the original source lots in FIFO order.
//
// It counts the shares in the units of the trade date: a target lot is in the units of its open date, which is the one
// of its source lot for a transfer and the vest date for a vest. splits are the active splits of the instrument.
func restoreSourceLots(ctx context.Context, dbTx *gorm.DB, splits []Split, inTradeID, sourceAccountID, instrumentID uint) error {
	restoreQty, date, err := movedShares(ctx, dbTx, splits, inTradeID)
	if err != nil {
		return err
	}
	if restoreQty <= 0 {
		return nil
	}
	var srcLots []dbLot
	if err := dbTx.WithContext(ctx).
		Where("account_id = ? AND instrument_id = ?", sourceAccountID, instrumentID).
		Order("open_date ASC, id ASC").
		Find(&srcLots).Error; err != nil {
		return err
	}
	remaining := restoreQty
	tolerance := dustTolerance(splits, restoreQty)
	for i := range srcLots {
		if remaining <= tolerance {
			break
		}
		addBack, err := giveBackToLot(ctx, dbTx, splits, &srcLots[i], remaining, tolerance, date)
		if err != nil {
			return err
		}
		remaining -= addBack
	}
	return nil
}

// movedShares returns the shares of the lots of a transfer-in trade, in the shares of its date, and that date.
func movedShares(ctx context.Context, dbTx *gorm.DB, splits []Split, inTradeID uint) (float64, time.Time, error) {
	var inTrade dbTrade
	if err := dbTx.WithContext(ctx).Where("id = ?", inTradeID).First(&inTrade).Error; err != nil {
		return 0, time.Time{}, err
	}
	var targetLots []dbLot
	if err := dbTx.WithContext(ctx).Where("trade_id = ?", inTradeID).Find(&targetLots).Error; err != nil {
		return 0, time.Time{}, err
	}
	moved := 0.0
	for _, tl := range targetLots {
		moved += tl.Quantity * lotFactor(splits, tl, inTrade.Date)
	}
	return moved, inTrade.Date, nil
}

// giveBackToLot adds up to quantity shares of date back to a source lot, as many as it lacks, and saves the lot. It
// returns how many shares of date it added. It gives back nothing when that is no more than tolerance, see dustTolerance.
func giveBackToLot(ctx context.Context, dbTx *gorm.DB, splits []Split, lot *dbLot, quantity, tolerance float64, date time.Time) (float64, error) {
	factor := lotFactor(splits, *lot, date)
	addBack := math.Min(quantity, (lot.OriginalQty-lot.Quantity)*factor)
	if addBack <= tolerance {
		return 0, nil
	}
	lot.Quantity += addBack / factor
	if factor != 1 && lot.Quantity > lot.OriginalQty*(1-FloatError) {
		lot.Quantity = lot.OriginalQty // without the rounding errors of the conversion
	}
	lot.CostBasis = roundMoney(lot.Quantity * lot.CostPerShare)
	lot.ClosedDate = nil
	if lot.Quantity >= lot.OriginalQty {
		lot.Status = LotOpen
	} else {
		lot.Status = LotPartial
	}
	if err := dbTx.WithContext(ctx).Save(lot).Error; err != nil {
		return 0, fmt.Errorf("failed to restore source lot: %w", err)
	}
	return addBack, nil
}

// restoreTransferSourceLots loads the trades for the given transaction and restores
// source lots consumed by a transfer-in trade. splits must hold the splits of the instrument of the transaction.
func restoreTransferSourceLots(ctx context.Context, tx *gorm.DB, splits instrumentSplits, txID uint) error {
	var trades []dbTrade
	if err := tx.WithContext(ctx).Where("transaction_id = ?", txID).Find(&trades).Error; err != nil {
		return err
	}
	inTrade := findInTrade(trades)
	outTrade := findOutTrade(trades)
	if inTrade != nil && outTrade != nil {
		return restoreSourceLots(ctx, tx, splits[outTrade.InstrumentID], inTrade.ID, outTrade.AccountID, outTrade.InstrumentID)
	}
	return nil
}

// findInTrade finds the TransferInTrade from a slice of trades.
func findInTrade(trades []dbTrade) *dbTrade {
	for i := range trades {
		if trades[i].TradeType == TransferInTrade {
			return &trades[i]
		}
	}
	return nil
}

// findOutTrade finds the TransferOutTrade from a slice of trades.
func findOutTrade(trades []dbTrade) *dbTrade {
	for i := range trades {
		if trades[i].TradeType == TransferOutTrade {
			return &trades[i]
		}
	}
	return nil
}

// reconstructLotSelectionsFIFO builds lot selections from available source lots using FIFO order. totalQty and the
// selections are in the shares of date, splits are the active splits of the instrument. It returns a ValidationError
// when the lots lack more than LotQtyEpsilon of totalQty, for example after a split change left the lots short: an edit
// must not silently move fewer shares.
func reconstructLotSelectionsFIFO(ctx context.Context, dbTx *gorm.DB, splits []Split, accountID, instrumentID uint, totalQty float64, date time.Time) ([]LotSelection, error) {
	srcLots, factors, _, err := openLots(ctx, dbTx, splits, accountID, instrumentID, date)
	if err != nil {
		return nil, err
	}
	var selections []LotSelection
	rem := totalQty
	tolerance := dustTolerance(splits, totalQty)
	for i, sl := range srcLots {
		if rem <= tolerance {
			break
		}
		take := takeUpTo(sl.Quantity*factors[i], rem, tolerance)
		selections = append(selections, LotSelection{LotID: sl.ID, Quantity: take})
		rem -= take
	}
	if rem > max(tolerance, LotQtyEpsilon) {
		return nil, ValidationError(fmt.Sprintf(
			"insufficient quantity: the lots have %.4f shares, %.4f needed", totalQty-rem, totalQty))
	}
	return selections, nil
}

// populateLotSelectionsFromDisposals loads lot selections from stored disposals for a
// given trade type on a transaction. Their quantities are in the shares of the transaction date, as entered.
func (store *Store) populateLotSelectionsFromDisposals(ctx context.Context, trades []dbTrade, tradeType TradeType) []LotSelection {
	for _, t := range trades {
		if t.TradeType == tradeType {
			var disposals []dbLotDisposal
			if dbErr := store.db.WithContext(ctx).Where("sell_trade_id = ?", t.ID).Find(&disposals).Error; dbErr == nil && len(disposals) > 0 {
				selections := make([]LotSelection, 0, len(disposals))
				for _, d := range disposals {
					selections = append(selections, LotSelection{LotID: d.LotID, Quantity: d.EntryQty})
				}
				return selections
			}
			break
		}
	}
	return nil
}

// sellShortAfterSplit reports whether the sell trade among trades took shares from a lot with a ShortQty.
func (store *Store) sellShortAfterSplit(ctx context.Context, trades []dbTrade) (bool, error) {
	var sellTradeIDs []uint
	for _, t := range trades {
		if t.TradeType == SellTrade {
			sellTradeIDs = append(sellTradeIDs, t.ID)
		}
	}
	if len(sellTradeIDs) == 0 {
		return false, nil
	}
	var count int64
	if err := store.db.WithContext(ctx).Model(&dbLotDisposal{}).
		Joins("JOIN db_lots ON db_lots.id = db_lot_disposals.lot_id").
		Where("db_lot_disposals.sell_trade_id IN ? AND db_lots.short_qty > ?", sellTradeIDs, LotQtyEpsilon).
		Count(&count).Error; err != nil {
		return false, fmt.Errorf("failed to check the lots of the sell: %w", err)
	}
	return count > 0, nil
}

// guardBeforeDelete applies the appropriate guard checks before deleting a transaction,
// based on the transaction type.
func (store *Store) guardBeforeDelete(ctx context.Context, tx *gorm.DB, txType TxType, id uint) error {
	switch txType {
	case StockGrantTransaction:
		return store.guardGrantHasDownstream(ctx, tx, id)
	case StockVestTransaction:
		return store.guardVestHasDownstream(ctx, tx, id)
	case StockTransferTransaction:
		return store.guardTransferHasDownstream(ctx, tx, id)
	default:
		return nil
	}
}

func (store *Store) DeleteTransaction(ctx context.Context, id uint) error {
	splits, err := store.transactionSplits(ctx, id)
	if err != nil {
		return err
	}
	return store.db.Transaction(func(tx *gorm.DB) error {
		return store.deleteTransaction(ctx, tx, splits, id)
	})
}

// transactionSplits loads the active splits of the instruments of the trades of a transaction, and of the more
// instruments, such as the new instrument of an update. Call it before the write transaction: it reads market data.
func (store *Store) transactionSplits(ctx context.Context, id uint, more ...uint) (instrumentSplits, error) {
	var instrumentIDs []uint
	if err := store.db.WithContext(ctx).Model(&dbTrade{}).Where("transaction_id = ?", id).
		Distinct().Pluck("instrument_id", &instrumentIDs).Error; err != nil {
		return nil, err
	}
	return store.loadSplits(ctx, append(instrumentIDs, more...)...)
}

// deleteTransaction deletes a transaction in tx. splits must hold the splits of the instruments of its trades.
func (store *Store) deleteTransaction(ctx context.Context, tx *gorm.DB, splits instrumentSplits, id uint) error {
	var dbTx dbTransaction
	if err := tx.WithContext(ctx).Where("id = ?", id).First(&dbTx).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return ErrTransactionNotFound
		}
		return err
	}

	// Guard: block deletion if downstream operations depend on this transaction's lots.
	if err := store.guardBeforeDelete(ctx, tx, dbTx.Type, id); err != nil {
		return err
	}

	// For vest and transfer transactions, restore source lots before deleting trades.
	// The generic deleteTrade does not handle TransferOut/In lot restoration,
	// so we must do it explicitly here.
	if dbTx.Type == StockVestTransaction || dbTx.Type == StockTransferTransaction {
		if err := restoreTransferSourceLots(ctx, tx, splits, id); err != nil {
			return err
		}
	}

	// Delete trades (and cascading lots/disposals/positions) for stock transactions
	if err := store.deleteTradesByTransactionID(ctx, tx, splits, id); err != nil {
		return err
	}

	// Delete entries
	if err := tx.WithContext(ctx).
		Where("transaction_id = ?", id).
		Delete(&dbEntry{}).Error; err != nil {
		return err
	}

	// Delete transaction
	d := tx.WithContext(ctx).
		Where("id = ?", id).
		Delete(&dbTransaction{})
	if d.Error != nil {
		return d.Error
	}
	if d.RowsAffected == 0 {
		return ErrTransactionNotFound
	}
	return nil
}

// SetAttachmentID sets or clears the attachment ID on a transaction.
// Pass nil to detach (clear) the attachment.
func (store *Store) SetAttachmentID(ctx context.Context, txID uint, attachmentID *uint) error {
	result := store.db.WithContext(ctx).
		Model(&dbTransaction{}).
		Where("id = ?", txID).
		Update("attachment_id", attachmentID)
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		return ErrTransactionNotFound
	}
	return nil
}

type TransactionUpdate interface {
	isTxUpdate() // ensure only this package can implement the Transaction interface
}

type txUpdate struct{}

func (t txUpdate) isTxUpdate() {}

type EmptyTransactionUpdate struct {
	txUpdate
}

type IncomeUpdate struct {
	Description *string
	Notes       *string
	Amount      *float64
	AccountID   *uint
	CategoryID  *uint
	Date        *time.Time

	txUpdate
}

type ExpenseUpdate struct {
	Description *string
	Notes       *string
	Amount      *float64
	AccountID   *uint
	CategoryID  *uint
	Date        *time.Time

	txUpdate
}

type TransferUpdate struct {
	Description     *string
	Notes           *string
	OriginAmount    *float64
	OriginAccountID *uint
	TargetAmount    *float64
	TargetAccountID *uint
	Date            *time.Time

	txUpdate
}

type StockBuyUpdate struct {
	Description         *string
	Notes               *string
	Date                *time.Time
	InstrumentID        *uint
	Quantity            *float64
	TotalAmount         *float64
	StockAmount         *float64
	InvestmentAccountID *uint
	CashAccountID       *uint

	txUpdate
}

type StockSellUpdate struct {
	Description         *string
	Notes               *string
	Date                *time.Time
	InstrumentID        *uint
	Quantity            *float64
	PricePerShare       *float64
	TotalAmount         *float64
	Fees                *float64
	InvestmentAccountID *uint
	CashAccountID       *uint
	LotSelections       []LotSelection // nil/empty → FIFO; non-nil → manual allocation

	txUpdate
}

type StockGrantUpdate struct {
	Description     *string
	Notes           *string
	Date            *time.Time
	InstrumentID    *uint
	Quantity        *float64
	AccountID       *uint
	FairMarketValue *float64

	txUpdate
}

type StockTransferUpdate struct {
	Description     *string
	Notes           *string
	Date            *time.Time
	InstrumentID    *uint
	Quantity        *float64
	SourceAccountID *uint
	TargetAccountID *uint

	txUpdate
}

type StockVestUpdate struct {
	Description     *string
	Notes           *string
	Date            *time.Time
	InstrumentID    *uint
	VestingPrice    *float64
	CategoryID      *uint
	SourceAccountID *uint
	TargetAccountID *uint
	LotSelections   []LotSelection

	txUpdate
}

type StockForfeitUpdate struct {
	Description   *string
	Notes         *string
	Date          *time.Time
	AccountID     *uint
	InstrumentID  *uint
	LotSelections []LotSelection

	txUpdate
}

type BalanceStatusUpdate struct {
	Description *string
	Notes       *string
	Date        *time.Time
	Amount      *float64
	AccountID   *uint

	txUpdate
}

type RevaluationUpdate struct {
	Description *string
	Notes       *string
	Date        *time.Time
	Amount      *float64
	Balance     *float64
	AccountID   *uint

	txUpdate
}

// TODO: there is nothing preventing an income category to be tagged with an expense entry

func (store *Store) UpdateTransaction(ctx context.Context, input TransactionUpdate, id uint) error {
	switch item := input.(type) {
	case IncomeUpdate:
		return store.UpdateIncome(ctx, item, id)
	case ExpenseUpdate:
		return store.UpdateExpense(ctx, item, id)
	case TransferUpdate:
		return store.UpdateTransfer(ctx, item, id)
	case StockBuyUpdate:
		return store.UpdateStockBuy(ctx, item, id)
	case StockSellUpdate:
		return store.UpdateStockSell(ctx, item, id)
	case StockGrantUpdate:
		return store.UpdateStockGrant(ctx, item, id)
	case StockTransferUpdate:
		return store.UpdateStockTransfer(ctx, item, id)
	case StockVestUpdate:
		return store.UpdateStockVest(ctx, item, id)
	case StockForfeitUpdate:
		return store.UpdateStockForfeit(ctx, item, id)
	case BalanceStatusUpdate:
		return store.UpdateBalanceStatus(ctx, item, id)
	case RevaluationUpdate:
		return store.UpdateRevaluation(ctx, item, id)
	default:
		return errors.New("invalid baseTx type")
	}
}

func (store *Store) UpdateIncome(ctx context.Context, input IncomeUpdate, id uint) error {
	params := updateIncomeExpenseParams{
		description:          input.Description,
		notes:                input.Notes,
		date:                 input.Date,
		amount:               input.Amount,
		accountID:            input.AccountID,
		categoryID:           input.CategoryID,
		amountMultiplier:     1,
		expectedCategoryType: IncomeCategory,
		txType:               IncomeTransaction,
		entryType:            incomeEntry,
		allowedAccountTypes:  allowedIncomeAccountTypes,
	}
	return store.updateIncomeExpense(ctx, params, id)
}

func (store *Store) UpdateExpense(ctx context.Context, input ExpenseUpdate, id uint) error {
	params := updateIncomeExpenseParams{
		description:          input.Description,
		notes:                input.Notes,
		date:                 input.Date,
		amount:               input.Amount,
		accountID:            input.AccountID,
		categoryID:           input.CategoryID,
		amountMultiplier:     -1,
		expectedCategoryType: ExpenseCategory,
		txType:               ExpenseTransaction,
		entryType:            expenseEntry,
		allowedAccountTypes:  allowedExpenseAccountTypes,
	}
	return store.updateIncomeExpense(ctx, params, id)
}

func (store *Store) UpdateBalanceStatus(ctx context.Context, input BalanceStatusUpdate, id uint) error {
	params := updateIncomeExpenseParams{
		description:         input.Description,
		notes:               input.Notes,
		date:                input.Date,
		amount:              input.Amount,
		accountID:           input.AccountID,
		amountMultiplier:    1,
		txType:              BalanceStatusTransaction,
		entryType:           balanceStatusEntry,
		allowedAccountTypes: allowedBalanceStatusAccountTypes,
	}
	return store.updateIncomeExpense(ctx, params, id)
}

func (store *Store) UpdateRevaluation(ctx context.Context, input RevaluationUpdate, id uint) error {
	params := updateIncomeExpenseParams{
		description:         input.Description,
		notes:               input.Notes,
		date:                input.Date,
		amount:              input.Amount,
		balance:             input.Balance,
		accountID:           input.AccountID,
		amountMultiplier:    1,
		txType:              RevaluationTransaction,
		entryType:           revaluationEntry,
		allowedAccountTypes: allowedRevaluationAccountTypes,
	}
	return store.updateIncomeExpense(ctx, params, id)
}

type updateIncomeExpenseParams struct {
	description          *string
	notes                *string
	date                 *time.Time
	amount               *float64
	balance              *float64
	accountID            *uint
	categoryID           *uint
	amountMultiplier     int
	expectedCategoryType CategoryType
	txType               TxType
	entryType            entryType
	allowedAccountTypes  []AccountType // if set, overrides the default for account validation
}

func (store *Store) validateCategory(ctx context.Context, categoryID uint, expectedType CategoryType) error {
	if categoryID != 0 {
		cat, err := store.GetCategory(ctx, categoryID)
		if err != nil {
			return fmt.Errorf("error updating transaction: %w", err)
		}
		if cat.Type != expectedType {
			return NewValidationErr("incompatible category type for transaction")
		}
	}
	return nil
}

// updateIncomeExpense is a common function to update incomes and expenses.
func (store *Store) updateIncomeExpense(ctx context.Context, params updateIncomeExpenseParams, id uint) error {
	header, headerFields, err := updatedHeader(params.description, params.notes, params.date)
	if err != nil {
		return err
	}
	entry, entryFields, err := store.updatedEntry(ctx, params)
	if err != nil {
		return err
	}
	if len(headerFields) == 0 && len(entryFields) == 0 {
		return ErrNoChanges
	}

	wParams := writeTxUpdateParams{
		selectedFields:   headerFields,
		updateStruct:     header,
		entryType1Fields: entryFields,
		entryType1Values: entry,
		txType:           params.txType,
		entryType1:       params.entryType,
	}

	if err := store.writeTxUpdate(wParams, id); err != nil {
		return fmt.Errorf("error updating transaction: %w", err)
	}
	return nil
}

// updatedHeader returns the new values of the fields that every transaction has, and the names of the fields to write.
// A nil field was not sent, so it stays.
func updatedHeader(description, notes *string, date *time.Time) (dbTransaction, []string, error) {
	var tx dbTransaction
	if err := mergeHeader(&tx.Description, &tx.Notes, &tx.Date, description, notes, date); err != nil {
		return dbTransaction{}, nil, err
	}
	var fields []string
	if description != nil {
		fields = append(fields, "Description")
	}
	if notes != nil { // an empty text clears the notes
		fields = append(fields, "Notes")
	}
	if date != nil {
		fields = append(fields, "Date")
	}
	return tx, fields, nil
}

// updatedEntry returns the new values of the entry of an income, expense, balance status or revaluation, and the names of
// the fields to write.
func (store *Store) updatedEntry(ctx context.Context, params updateIncomeExpenseParams) (dbEntry, []string, error) {
	var entry dbEntry
	var fields []string
	if params.amount != nil {
		if *params.amount == 0 {
			return dbEntry{}, nil, NewValidationErr("amount cannot be zero")
		}
		entry.Amount = float64(params.amountMultiplier) * (*params.amount)
		fields = append(fields, "Amount")
	}
	if params.balance != nil { // informative, for a revaluation
		entry.Balance = *params.balance
		fields = append(fields, "Balance")
	}
	if params.accountID != nil {
		allowed := allowedTransferAccountTypes
		if params.allowedAccountTypes != nil {
			allowed = params.allowedAccountTypes
		}
		if err := store.checkEntryAccount(ctx, *params.accountID, allowed); err != nil {
			return dbEntry{}, nil, err
		}
		entry.AccountID = *params.accountID
		fields = append(fields, "AccountID")
	}
	if params.categoryID != nil {
		if err := store.validateCategory(ctx, *params.categoryID, params.expectedCategoryType); err != nil {
			return dbEntry{}, nil, err
		}
		entry.CategoryID = *params.categoryID
		fields = append(fields, "CategoryID")
	}
	return entry, fields, nil
}

// checkEntryAccount makes sure that the new account of an entry exists and has one of the allowed types.
func (store *Store) checkEntryAccount(ctx context.Context, accountID uint, allowed []AccountType) error {
	if accountID == 0 {
		return NewValidationErr("account cannot be zero")
	}
	acc, err := store.GetAccount(ctx, accountID)
	if err != nil {
		return fmt.Errorf("error updating transaction: %w", err)
	}
	if !slices.Contains(allowed, acc.Type) {
		return NewValidationErr(fmt.Sprintf("incompatible account type '%s' for transaction", acc.Type.String()))
	}
	return nil
}

type writeTxUpdateParams struct {
	// define the transaction
	selectedFields []string
	updateStruct   dbTransaction
	txType         TxType
	// define the first entry type
	entryType1Fields []string
	entryType1Values dbEntry
	entryType1       entryType
	// define the second entry type
	entryType2Fields []string
	entryType2Values dbEntry
	entryType2       entryType
}

func (store *Store) writeTxUpdate(params writeTxUpdateParams, id uint) error {
	return store.db.Transaction(func(tx *gorm.DB) error {
		// Update the main transaction
		if len(params.selectedFields) > 0 {
			q := tx.Model(&dbTransaction{}).
				Where("id = ? AND type = ?", id, params.txType).
				Select(params.selectedFields).
				Updates(params.updateStruct)

			if q.Error != nil {
				return q.Error
			}
			if q.RowsAffected == 0 {
				return ErrTransactionNotFound
			}
		}
		if err := writeEntryUpdate(tx, id, params.entryType1, params.entryType1Fields, params.entryType1Values); err != nil {
			return err
		}
		return writeEntryUpdate(tx, id, params.entryType2, params.entryType2Fields, params.entryType2Values)
	})
}

// writeEntryUpdate writes the given fields of the entries of one type of a transaction. Without fields it does nothing.
func writeEntryUpdate(tx *gorm.DB, id uint, kind entryType, fields []string, values dbEntry) error {
	if len(fields) == 0 {
		return nil
	}
	q := tx.Model(&dbEntry{}).
		Where("transaction_id = ? AND entry_type = ?", id, kind).
		Select(fields).
		Updates(values)
	if q.Error != nil {
		return q.Error
	}
	if q.RowsAffected == 0 {
		return ErrEntryNotFound
	}
	return nil
}

func (store *Store) UpdateTransfer(ctx context.Context, input TransferUpdate, id uint) error {
	header, headerFields, err := updatedHeader(input.Description, input.Notes, input.Date)
	if err != nil {
		return err
	}
	targetEntry, targetFields, err := store.updatedTransferEntry(ctx, input.TargetAmount, input.TargetAccountID)
	if err != nil {
		return err
	}
	originEntry, originFields, err := store.updatedTransferEntry(ctx, input.OriginAmount, input.OriginAccountID)
	if err != nil {
		return err
	}
	originEntry.Amount = -originEntry.Amount // the money leaves this account

	if len(headerFields) == 0 && len(targetFields) == 0 && len(originFields) == 0 {
		return ErrNoChanges
	}

	// Prevent same origin and target account
	if err := store.validateTransferAccounts(ctx, input, id); err != nil {
		return err
	}

	wParams := writeTxUpdateParams{
		selectedFields: headerFields,
		updateStruct:   header,
		txType:         TransferTransaction,

		entryType1Fields: targetFields,
		entryType1Values: targetEntry,
		entryType1:       transferInEntry,

		entryType2Fields: originFields,
		entryType2Values: originEntry,
		entryType2:       transferOutEntry,
	}
	if err := store.writeTxUpdate(wParams, id); err != nil {
		return fmt.Errorf("error updating transaction: %w", err)
	}
	return nil
}

// updatedTransferEntry returns the new values of one side of a transfer, and the names of the fields to write.
func (store *Store) updatedTransferEntry(ctx context.Context, amount *float64, accountID *uint) (dbEntry, []string, error) {
	var entry dbEntry
	var fields []string
	if amount != nil {
		if *amount == 0 {
			return dbEntry{}, nil, NewValidationErr("amount cannot be zero")
		}
		entry.Amount = *amount
		fields = append(fields, "Amount")
	}
	if accountID != nil {
		if *accountID == 0 {
			return dbEntry{}, nil, NewValidationErr("amount cannot be zero")
		}
		acc, err := store.GetAccount(ctx, *accountID)
		if err != nil {
			return dbEntry{}, nil, fmt.Errorf("error creating transaction: %w", err)
		}
		if !slices.Contains(allowedTransferAccountTypes, acc.Type) {
			return dbEntry{}, nil, NewValidationErr(fmt.Sprintf("incompatible account type '%s' for transfer transaction", acc.Type.String()))
		}
		entry.AccountID = *accountID
		fields = append(fields, "AccountID")
	}
	return entry, fields, nil
}

func (store *Store) validateTransferAccounts(ctx context.Context, input TransferUpdate, id uint) error {
	if input.OriginAccountID == nil && input.TargetAccountID == nil {
		return nil
	}

	effectiveOrigin := uint(0)
	effectiveTarget := uint(0)
	if input.OriginAccountID != nil {
		effectiveOrigin = *input.OriginAccountID
	}
	if input.TargetAccountID != nil {
		effectiveTarget = *input.TargetAccountID
	}

	// If only one side is changing, resolve the other from the existing transaction
	if effectiveOrigin != 0 && effectiveTarget != 0 {
		if effectiveOrigin == effectiveTarget {
			return NewValidationErr("origin and target account must be different")
		}
		return nil
	}

	existing, err := store.GetTransaction(ctx, id)
	if err != nil {
		return fmt.Errorf("error fetching existing transfer: %w", err)
	}
	t, ok := existing.(Transfer)
	if !ok {
		return nil
	}
	if effectiveOrigin == 0 {
		effectiveOrigin = t.OriginAccountID
	}
	if effectiveTarget == 0 {
		effectiveTarget = t.TargetAccountID
	}

	if effectiveOrigin != 0 && effectiveTarget != 0 && effectiveOrigin == effectiveTarget {
		return NewValidationErr("origin and target account must be different")
	}
	return nil
}

func (store *Store) mergeStockBuyFields(ctx context.Context, buy *StockBuy, input StockBuyUpdate) error {
	if err := mergeHeader(&buy.Description, &buy.Notes, &buy.Date, input.Description, input.Notes, input.Date); err != nil {
		return err
	}
	if err := store.mergeAccount(ctx, &buy.InvestmentAccountID, input.InvestmentAccountID, positionAccount("investment account"), "stock buy"); err != nil {
		return err
	}
	if err := store.mergeInstrument(ctx, &buy.InstrumentID, input.InstrumentID, "stock buy"); err != nil {
		return err
	}
	if err := store.mergeAccount(ctx, &buy.CashAccountID, input.CashAccountID, stockCashAccount(), "stock buy"); err != nil {
		return err
	}
	if err := mergePositive(&buy.Quantity, input.Quantity, "quantity"); err != nil {
		return err
	}
	if err := mergePositive(&buy.TotalAmount, input.TotalAmount, "total amount"); err != nil {
		return err
	}
	return mergePositive(&buy.StockAmount, input.StockAmount, "stock amount")
}

func (store *Store) UpdateStockBuy(ctx context.Context, input StockBuyUpdate, id uint) error {
	existing, err := store.GetTransaction(ctx, id)
	if err != nil {
		return err
	}
	buy, ok := existing.(StockBuy)
	if !ok {
		return ErrTransactionNotFound
	}

	if err := store.mergeStockBuyFields(ctx, &buy, input); err != nil {
		return err
	}

	if err := store.validateStockCurrencyMatch(ctx, id, &buy.InvestmentAccountID, &buy.InstrumentID, nil); err != nil {
		return err
	}
	cashAcc, err := store.GetAccount(ctx, buy.CashAccountID)
	if err != nil {
		return fmt.Errorf("error validating stock buy: %w", err)
	}
	inst, err := store.GetInstrument(ctx, buy.InstrumentID)
	if err != nil {
		return fmt.Errorf("error validating stock buy: %w", err)
	}
	if inst.Currency != cashAcc.Currency {
		return NewValidationErr(fmt.Sprintf(
			"instrument currency %s does not match cash account currency %s",
			inst.Currency, cashAcc.Currency))
	}

	splits, err := store.transactionSplits(ctx, id, buy.InstrumentID)
	if err != nil {
		return err
	}

	// Delete and recreate: delete old trades/lots/entries, recreate everything
	return store.db.WithContext(ctx).Transaction(func(dbTx *gorm.DB) error {
		if err := store.deleteTradesByTransactionID(ctx, dbTx, splits, id); err != nil {
			return err
		}
		if err := dbTx.Where("transaction_id = ?", id).Delete(&dbEntry{}).Error; err != nil {
			return err
		}

		// Update transaction fields
		if err := dbTx.Model(&dbTransaction{}).Where("id = ?", id).Updates(map[string]any{
			"description": buy.Description,
			"notes":       buy.Notes,
			"date":        buy.Date,
		}).Error; err != nil {
			return err
		}

		// Recreate cash entry
		cashEntry := dbEntry{
			TransactionID: id,
			AccountID:     buy.CashAccountID,
			Amount:        -buy.TotalAmount,
			EntryType:     stockCashOutEntry,
		}
		if err := dbTx.Create(&cashEntry).Error; err != nil {
			return err
		}

		// Recreate trade + lot + position
		pricePerShare := 0.0
		if buy.Quantity > 0 {
			pricePerShare = buy.StockAmount / buy.Quantity
		}
		trade := dbTrade{
			TransactionID: id,
			AccountID:     buy.InvestmentAccountID,
			InstrumentID:  buy.InstrumentID,
			TradeType:     BuyTrade,
			Quantity:      buy.Quantity,
			PricePerShare: pricePerShare,
			TotalAmount:   buy.StockAmount,
			Date:          buy.Date,
		}
		return store.createTrade(ctx, dbTx, splits[buy.InstrumentID], trade)
	})
}

func (store *Store) mergeStockSellFields(ctx context.Context, sell *StockSell, input StockSellUpdate) error {
	if err := mergeHeader(&sell.Description, &sell.Notes, &sell.Date, input.Description, input.Notes, input.Date); err != nil {
		return err
	}
	if err := store.mergeAccount(ctx, &sell.InvestmentAccountID, input.InvestmentAccountID, positionAccount("investment account"), "stock sell"); err != nil {
		return err
	}
	if err := store.mergeAccount(ctx, &sell.CashAccountID, input.CashAccountID, stockCashAccount(), "stock sell"); err != nil {
		return err
	}
	if err := store.mergeInstrument(ctx, &sell.InstrumentID, input.InstrumentID, "stock sell"); err != nil {
		return err
	}
	if err := mergePositive(&sell.Quantity, input.Quantity, "quantity"); err != nil {
		return err
	}
	merge(&sell.PricePerShare, input.PricePerShare)
	if err := mergePositive(&sell.TotalAmount, input.TotalAmount, "total amount"); err != nil {
		return err
	}
	if err := mergeNotNegative(&sell.Fees, input.Fees, "fees"); err != nil {
		return err
	}
	// Propagate manual lot selections (nil → keep FIFO)
	sell.LotSelections = input.LotSelections
	return nil
}

func (store *Store) UpdateStockSell(ctx context.Context, input StockSellUpdate, id uint) error {
	existing, err := store.GetTransaction(ctx, id)
	if err != nil {
		return err
	}
	sell, ok := existing.(StockSell)
	if !ok {
		return ErrTransactionNotFound
	}

	if err := store.mergeStockSellFields(ctx, &sell, input); err != nil {
		return err
	}

	if err := store.validateStockCurrencyMatch(ctx, id, &sell.InvestmentAccountID, &sell.InstrumentID, nil); err != nil {
		return err
	}

	// Delete and recreate: delete old trades/lots/entries, then recreate
	return store.recreateStockSell(ctx, id, sell)
}

func (store *Store) recreateStockSell(ctx context.Context, id uint, sell StockSell) error {
	splits, err := store.transactionSplits(ctx, id, sell.InstrumentID)
	if err != nil {
		return err
	}
	return store.db.WithContext(ctx).Transaction(func(dbTx *gorm.DB) error {
		if err := store.deleteTradesByTransactionID(ctx, dbTx, splits, id); err != nil {
			return err
		}
		if err := replaceTxHeader(dbTx, id, sell.Description, sell.Notes, sell.Date); err != nil {
			return err
		}

		trade := sellTrade(sell)
		trade.TransactionID = id
		if err := dbTx.Create(&trade).Error; err != nil {
			return err
		}
		if len(sell.LotSelections) > 0 {
			if err := checkLotTotal(sell.LotSelections, sell.Quantity); err != nil {
				return err
			}
		}
		costBasis, err := allocateSell(ctx, dbTx, splits[sell.InstrumentID], sell, LotQtyEpsilon, trade.ID)
		if err != nil {
			return err
		}

		entries := sellEntries(sell, roundMoney(sell.Fees), costBasis)
		for i := range entries {
			entries[i].TransactionID = id
		}
		if err := dbTx.Create(&entries).Error; err != nil {
			return err
		}
		return store.updatePosition(ctx, dbTx, splits[sell.InstrumentID], sell.InvestmentAccountID, sell.InstrumentID)
	})
}

// replaceTxHeader deletes the entries of a transaction, and writes the fields that every transaction has. An update of a
// stock transaction uses it, before it writes the entries and trades again.
func replaceTxHeader(dbTx *gorm.DB, id uint, description, notes string, date time.Time) error {
	if err := dbTx.Where("transaction_id = ?", id).Delete(&dbEntry{}).Error; err != nil {
		return err
	}
	return updateTxHeader(dbTx, id, description, notes, date)
}

// updateTxHeader writes the fields that every transaction has.
func updateTxHeader(dbTx *gorm.DB, id uint, description, notes string, date time.Time) error {
	return dbTx.Model(&dbTransaction{}).Where("id = ?", id).Updates(map[string]any{
		"description": description,
		"notes":       notes,
		"date":        date,
	}).Error
}

func (store *Store) mergeStockGrantFields(ctx context.Context, grant *StockGrant, input StockGrantUpdate) error {
	if err := mergeHeader(&grant.Description, &grant.Notes, &grant.Date, input.Description, input.Notes, input.Date); err != nil {
		return err
	}
	if err := store.mergeAccount(ctx, &grant.AccountID, input.AccountID, positionAccount("account"), "stock grant"); err != nil {
		return err
	}
	if err := store.mergeInstrument(ctx, &grant.InstrumentID, input.InstrumentID, "stock grant"); err != nil {
		return err
	}
	if err := mergePositive(&grant.Quantity, input.Quantity, "quantity"); err != nil {
		return err
	}
	return mergeNotNegative(&grant.FairMarketValue, input.FairMarketValue, "fair market value")
}

func (store *Store) UpdateStockGrant(ctx context.Context, input StockGrantUpdate, id uint) error {
	existing, err := store.GetTransaction(ctx, id)
	if err != nil {
		return err
	}
	grant, ok := existing.(StockGrant)
	if !ok {
		return ErrTransactionNotFound
	}

	if err := store.mergeStockGrantFields(ctx, &grant, input); err != nil {
		return err
	}

	splits, err := store.transactionSplits(ctx, id, grant.InstrumentID)
	if err != nil {
		return err
	}

	// Delete and recreate trades/lots
	return store.db.WithContext(ctx).Transaction(func(dbTx *gorm.DB) error {
		// Guard: block update if lots have been consumed by downstream operations
		if err := store.guardGrantHasDownstream(ctx, dbTx, id); err != nil {
			return err
		}

		if err := store.deleteTradesByTransactionID(ctx, dbTx, splits, id); err != nil {
			return err
		}

		// Update transaction fields
		if err := dbTx.Model(&dbTransaction{}).Where("id = ?", id).Updates(map[string]any{
			"description": grant.Description,
			"notes":       grant.Notes,
			"date":        grant.Date,
		}).Error; err != nil {
			return err
		}

		// Recreate trade + lot + position
		grantCostBasis := grant.FairMarketValue * grant.Quantity
		trade := dbTrade{
			TransactionID: id,
			AccountID:     grant.AccountID,
			InstrumentID:  grant.InstrumentID,
			TradeType:     GrantTrade,
			Quantity:      grant.Quantity,
			PricePerShare: grant.FairMarketValue,
			TotalAmount:   grantCostBasis,
			Date:          grant.Date,
		}
		return store.createTrade(ctx, dbTx, splits[grant.InstrumentID], trade)
	})
}

func (store *Store) mergeStockTransferFields(ctx context.Context, transfer *StockTransfer, input StockTransferUpdate) error {
	if err := mergeHeader(&transfer.Description, &transfer.Notes, &transfer.Date, input.Description, input.Notes, input.Date); err != nil {
		return err
	}
	if err := store.mergeAccount(ctx, &transfer.SourceAccountID, input.SourceAccountID, positionAccount("source account"), "stock transfer"); err != nil {
		return err
	}
	if err := store.mergeAccount(ctx, &transfer.TargetAccountID, input.TargetAccountID, positionAccount("target account"), "stock transfer"); err != nil {
		return err
	}
	if err := store.mergeInstrument(ctx, &transfer.InstrumentID, input.InstrumentID, "stock transfer"); err != nil {
		return err
	}
	return mergePositive(&transfer.Quantity, input.Quantity, "quantity")
}

func (store *Store) mergeStockVestFields(existing *StockVest, input StockVestUpdate) error {
	if input.Description != nil {
		existing.Description = *input.Description
	}
	if input.Notes != nil {
		existing.Notes = *input.Notes
	}
	if input.Date != nil {
		existing.Date = *input.Date
	}
	if input.InstrumentID != nil {
		existing.InstrumentID = *input.InstrumentID
	}
	if input.VestingPrice != nil {
		existing.VestingPrice = *input.VestingPrice
	}
	if input.CategoryID != nil {
		existing.CategoryID = *input.CategoryID
	}
	if input.SourceAccountID != nil {
		existing.SourceAccountID = *input.SourceAccountID
	}
	if input.TargetAccountID != nil {
		existing.TargetAccountID = *input.TargetAccountID
	}
	if input.LotSelections != nil {
		existing.LotSelections = input.LotSelections
	}
	return nil
}

func (store *Store) UpdateStockTransfer(ctx context.Context, input StockTransferUpdate, id uint) error {
	existing, err := store.GetTransaction(ctx, id)
	if err != nil {
		return err
	}
	transfer, ok := existing.(StockTransfer)
	if !ok {
		return ErrTransactionNotFound
	}

	old := transfer // the lots and positions of its accounts and instrument change too

	if err := store.mergeStockTransferFields(ctx, &transfer, input); err != nil {
		return err
	}
	splits, err := store.loadSplits(ctx, old.InstrumentID, transfer.InstrumentID)
	if err != nil {
		return err
	}

	// Delete and recreate
	return store.db.WithContext(ctx).Transaction(func(dbTx *gorm.DB) error {
		// Guard: block update if transferred lots have been consumed downstream
		if err := store.guardTransferHasDownstream(ctx, dbTx, id); err != nil {
			return err
		}

		// Restore source lots before deleting trades
		if _, err := restoreConsumedLots(ctx, dbTx, splits[old.InstrumentID], id, old.SourceAccountID, old.InstrumentID); err != nil {
			return err
		}
		if err := store.deleteTradesByTransactionID(ctx, dbTx, splits, id); err != nil {
			return err
		}

		if err := updateTxHeader(dbTx, id, transfer.Description, transfer.Notes, transfer.Date); err != nil {
			return err
		}

		inTradeID, err := createTransferTrades(dbTx, dbTrade{
			TransactionID: id, InstrumentID: transfer.InstrumentID, Quantity: transfer.Quantity, Date: transfer.Date,
		}, transfer.SourceAccountID, transfer.TargetAccountID, 0)
		if err != nil {
			return err
		}

		// Transfer lots
		if err := transferLots(ctx, dbTx, splits[transfer.InstrumentID], transfer.SourceAccountID, transfer.TargetAccountID, transfer.InstrumentID, transfer.Quantity, nil, transfer.Date, inTradeID); err != nil {
			return err
		}

		// Update positions for both new and old accounts/instruments
		return store.updateTransferPositions(ctx, dbTx, splits,
			transfer.SourceAccountID, transfer.TargetAccountID, transfer.InstrumentID,
			old.SourceAccountID, old.TargetAccountID, old.InstrumentID)
	})
}

// restoreConsumedLots gives the shares of a transfer or vest back to the lots they came from, and returns how many the
// transaction moved, or 0 without a transfer-in trade. Pass the account and instrument from before the update: those lots
// were consumed.
func restoreConsumedLots(ctx context.Context, dbTx *gorm.DB, splits []Split, id, sourceAccountID, instrumentID uint) (float64, error) {
	var trades []dbTrade
	if err := dbTx.WithContext(ctx).Where("transaction_id = ?", id).Find(&trades).Error; err != nil {
		return 0, err
	}
	inTrade := findInTrade(trades)
	if inTrade == nil {
		return 0, nil
	}
	return inTrade.Quantity, restoreSourceLots(ctx, dbTx, splits, inTrade.ID, sourceAccountID, instrumentID)
}

// createTransferTrades stores the trades of both sides of a transfer or vest, with the fields that trade has for both, and
// returns the ID of the transfer-in trade. Only that one has a price: the vesting price, or 0.
func createTransferTrades(dbTx *gorm.DB, trade dbTrade, sourceAccountID, targetAccountID uint, price float64) (uint, error) {
	out, in := trade, trade
	out.AccountID, out.TradeType = sourceAccountID, TransferOutTrade
	if err := dbTx.Create(&out).Error; err != nil {
		return 0, err
	}
	in.AccountID, in.TradeType, in.PricePerShare = targetAccountID, TransferInTrade, price
	if err := dbTx.Create(&in).Error; err != nil {
		return 0, err
	}
	return in.ID, nil
}

func (store *Store) UpdateStockVest(ctx context.Context, input StockVestUpdate, id uint) error {
	existing, err := store.GetTransaction(ctx, id)
	if err != nil {
		return err
	}
	vest, ok := existing.(StockVest)
	if !ok {
		return ErrTransactionNotFound
	}
	old := vest // the lots and positions of its accounts and instrument change too

	if err := store.mergeStockVestFields(&vest, input); err != nil {
		return err
	}

	if err := store.validateStockVestFields(ctx, vest); err != nil {
		return err
	}
	splits, err := store.loadSplits(ctx, old.InstrumentID, vest.InstrumentID)
	if err != nil {
		return err
	}

	return store.db.WithContext(ctx).Transaction(func(dbTx *gorm.DB) error {
		return store.rewriteStockVest(ctx, dbTx, splits, id, old, vest)
	})
}

// rewriteStockVest deletes the entry, trades and lots of a vest, and stores the new version. Without lot selections, it
// vests as many shares as before, from the oldest lots. splits must hold the splits of both instruments.
func (store *Store) rewriteStockVest(ctx context.Context, dbTx *gorm.DB, splits instrumentSplits, id uint, old, vest StockVest) error {
	// Guard: block update if vested lots have been consumed downstream
	if err := store.guardVestHasDownstream(ctx, dbTx, id); err != nil {
		return err
	}

	// Restore source lots before deletion; the delete then settles the lots, so the selections below come from the
	// settled state
	oldQuantity, err := restoreConsumedLots(ctx, dbTx, splits[old.InstrumentID], id, old.SourceAccountID, old.InstrumentID)
	if err != nil {
		return err
	}
	if err := store.deleteTradesByTransactionID(ctx, dbTx, splits, id); err != nil {
		return err
	}
	if len(vest.LotSelections) == 0 {
		vest.LotSelections, err = reconstructLotSelectionsFIFO(ctx, dbTx, splits[vest.InstrumentID], vest.SourceAccountID, vest.InstrumentID, oldQuantity, vest.Date)
		if err != nil {
			return err
		}
	}
	vest.Quantity = sumLotSelections(vest.LotSelections)

	if err := replaceTxHeader(dbTx, id, vest.Description, vest.Notes, vest.Date); err != nil {
		return err
	}

	entry := dbEntry{
		TransactionID: id,
		AccountID:     vest.TargetAccountID,
		Amount:        roundMoney(vest.VestingPrice * vest.Quantity),
		EntryType:     stockVestIncomeEntry,
		CategoryID:    vest.CategoryID,
	}
	if err := dbTx.Create(&entry).Error; err != nil {
		return err
	}
	inTradeID, err := createTransferTrades(dbTx, dbTrade{
		TransactionID: id, InstrumentID: vest.InstrumentID, Quantity: vest.Quantity, Date: vest.Date,
	}, vest.SourceAccountID, vest.TargetAccountID, vest.VestingPrice)
	if err != nil {
		return err
	}
	if err := vestLots(ctx, dbTx, splits[vest.InstrumentID], vest.LotSelections, LotQtyEpsilon, vest.VestingPrice, vest.Date, inTradeID, vest.SourceAccountID, vest.TargetAccountID, vest.InstrumentID); err != nil {
		return err
	}

	// Update positions for both old and new accounts/instruments
	return store.updateTransferPositions(ctx, dbTx, splits,
		vest.SourceAccountID, vest.TargetAccountID, vest.InstrumentID,
		old.SourceAccountID, old.TargetAccountID, old.InstrumentID)
}

// sumLotSelections returns how many shares are selected.
func sumLotSelections(selections []LotSelection) float64 {
	total := 0.0
	for _, sel := range selections {
		total += sel.Quantity
	}
	return total
}

// updateTransferPositions updates positions for the current and old source/target accounts. splits must hold the splits
// of both instruments.
func (store *Store) updateTransferPositions(ctx context.Context, dbTx *gorm.DB, splits instrumentSplits,
	srcAccountID, tgtAccountID, instrumentID uint,
	oldSrcAccountID, oldTgtAccountID, oldInstrumentID uint,
) error {
	if err := store.updatePosition(ctx, dbTx, splits[instrumentID], srcAccountID, instrumentID); err != nil {
		return err
	}
	if err := store.updatePosition(ctx, dbTx, splits[instrumentID], tgtAccountID, instrumentID); err != nil {
		return err
	}
	if oldSrcAccountID != srcAccountID || oldInstrumentID != instrumentID {
		if err := store.updatePosition(ctx, dbTx, splits[oldInstrumentID], oldSrcAccountID, oldInstrumentID); err != nil {
			return err
		}
	}
	if oldTgtAccountID != tgtAccountID || oldInstrumentID != instrumentID {
		if err := store.updatePosition(ctx, dbTx, splits[oldInstrumentID], oldTgtAccountID, oldInstrumentID); err != nil {
			return err
		}
	}
	return nil
}

// validateStockForfeit validates all inputs for a stock forfeit transaction.
func (store *Store) validateStockForfeit(ctx context.Context, item StockForfeit) error {
	if item.AccountID == 0 {
		return ValidationError("account is required")
	}
	if item.InstrumentID == 0 {
		return ValidationError("instrument is required")
	}
	if len(item.LotSelections) == 0 {
		return ValidationError("lot selections are required")
	}
	if item.Description == "" {
		return NewValidationErr("description cannot be empty")
	}
	if item.Date.IsZero() {
		return NewValidationErr("date cannot be zero")
	}

	acc, err := store.GetAccount(ctx, item.AccountID)
	if err != nil {
		return fmt.Errorf("error validating stock forfeit: %w", err)
	}
	if acc.Type != RestrictedStockAccountType {
		return ValidationError("account must be a restricted stock account")
	}

	return nil
}

// validateStockForfeitFields validates all StockForfeit fields except LotSelections.
// Used by UpdateStockForfeit where lot selections are reconstructed later if not provided.
func (store *Store) validateStockForfeitFields(ctx context.Context, item StockForfeit) error {
	if item.AccountID == 0 {
		return ValidationError("account is required")
	}
	if item.InstrumentID == 0 {
		return ValidationError("instrument is required")
	}
	if item.Description == "" {
		return NewValidationErr("description cannot be empty")
	}
	if item.Date.IsZero() {
		return NewValidationErr("date cannot be zero")
	}

	acc, err := store.GetAccount(ctx, item.AccountID)
	if err != nil {
		return fmt.Errorf("error validating stock forfeit: %w", err)
	}
	if acc.Type != RestrictedStockAccountType {
		return ValidationError("account must be a restricted stock account")
	}

	return nil
}

func (store *Store) CreateStockForfeit(ctx context.Context, item StockForfeit) (uint, error) {
	if err := store.validateStockForfeit(ctx, item); err != nil {
		return 0, err
	}

	totalQuantity := 0.0
	for _, sel := range item.LotSelections {
		totalQuantity += sel.Quantity
	}

	if totalQuantity <= 0 {
		return 0, ValidationError("total forfeit quantity must be greater than 0")
	}
	item.Quantity = totalQuantity
	return store.writeStockForfeit(ctx, item, LotQtyEpsilon)
}

// writeStockForfeit stores a forfeit. The only checks are those of the lot selections, see forfeitLots.
func (store *Store) writeStockForfeit(ctx context.Context, item StockForfeit, tolerance float64) (uint, error) {
	splits, err := store.loadSplits(ctx, item.InstrumentID)
	if err != nil {
		return 0, err
	}

	tx := dbTransaction{
		Description: item.Description,
		Notes:       item.Notes,
		Date:        item.Date,
		Type:        StockForfeitTransaction,
	}

	var txID uint
	err = store.db.WithContext(ctx).Transaction(func(dbTx *gorm.DB) error {
		if err := dbTx.Create(&tx).Error; err != nil {
			return err
		}
		txID = tx.ID

		// Create a single forfeit trade
		trade := dbTrade{
			TransactionID: tx.ID,
			AccountID:     item.AccountID,
			InstrumentID:  item.InstrumentID,
			TradeType:     ForfeitTrade,
			Quantity:      item.Quantity,
			Date:          item.Date,
		}
		if err := dbTx.Create(&trade).Error; err != nil {
			return err
		}

		// Forfeit lots: close/reduce source lots
		if err := forfeitLots(ctx, dbTx, splits[item.InstrumentID], item.LotSelections, tolerance, item.Date, trade.ID, item.AccountID, item.InstrumentID); err != nil {
			return err
		}

		// Update position
		return store.updatePosition(ctx, dbTx, splits[item.InstrumentID], item.AccountID, item.InstrumentID)
	})
	if err != nil {
		return 0, err
	}
	return txID, nil
}

func stockForfeitFromDb(in dbTransaction) (Transaction, error) {
	var trade *dbTrade
	for i := range in.Trades {
		if in.Trades[i].TradeType == ForfeitTrade {
			trade = &in.Trades[i]
			break
		}
	}
	if trade == nil {
		return nil, errors.New("stock forfeit transaction must have a forfeit trade")
	}
	return StockForfeit{
		ID:           in.ID,
		Description:  in.Description,
		Notes:        in.Notes,
		Date:         in.Date,
		AccountID:    trade.AccountID,
		InstrumentID: trade.InstrumentID,
		Quantity:     trade.Quantity,
		AttachmentID: in.AttachmentID,
	}, nil
}

func (store *Store) mergeStockForfeitFields(existing *StockForfeit, input StockForfeitUpdate) error {
	if input.Description != nil {
		existing.Description = *input.Description
	}
	if input.Notes != nil {
		existing.Notes = *input.Notes
	}
	if input.Date != nil {
		existing.Date = *input.Date
	}
	if input.AccountID != nil {
		existing.AccountID = *input.AccountID
	}
	if input.InstrumentID != nil {
		existing.InstrumentID = *input.InstrumentID
	}
	if input.LotSelections != nil {
		existing.LotSelections = input.LotSelections
	}
	return nil
}

func (store *Store) UpdateStockForfeit(ctx context.Context, input StockForfeitUpdate, id uint) error {
	existing, err := store.GetTransaction(ctx, id)
	if err != nil {
		return err
	}
	forfeit, ok := existing.(StockForfeit)
	if !ok {
		return ErrTransactionNotFound
	}
	old := forfeit // the position of its account and instrument changes too

	if err := store.mergeStockForfeitFields(&forfeit, input); err != nil {
		return err
	}

	if err := store.validateStockForfeitFields(ctx, forfeit); err != nil {
		return err
	}
	splits, err := store.transactionSplits(ctx, id, forfeit.InstrumentID)
	if err != nil {
		return err
	}

	return store.db.WithContext(ctx).Transaction(func(dbTx *gorm.DB) error {
		return store.rewriteStockForfeit(ctx, dbTx, splits, id, old, forfeit)
	})
}

// rewriteStockForfeit deletes the trade of a forfeit, and stores the new version. Without lot selections, it forfeits as
// many shares as before, from the oldest lots. splits must hold the splits of the old and the new instrument.
func (store *Store) rewriteStockForfeit(ctx context.Context, dbTx *gorm.DB, allSplits instrumentSplits, id uint, old, forfeit StockForfeit) error {
	oldQuantity, err := forfeitedQuantity(ctx, dbTx, id)
	if err != nil {
		return err
	}

	// Delete existing trades (this also restores forfeited lots via deleteTrade)
	if err := store.deleteTradesByTransactionID(ctx, dbTx, allSplits, id); err != nil {
		return err
	}
	splits := allSplits[forfeit.InstrumentID]
	if len(forfeit.LotSelections) == 0 && oldQuantity > 0 {
		forfeit.LotSelections, err = reconstructLotSelectionsFIFO(ctx, dbTx, splits, forfeit.AccountID, forfeit.InstrumentID, oldQuantity, forfeit.Date)
		if err != nil {
			return err
		}
	}

	if err := updateTxHeader(dbTx, id, forfeit.Description, forfeit.Notes, forfeit.Date); err != nil {
		return err
	}
	trade := dbTrade{
		TransactionID: id,
		AccountID:     forfeit.AccountID,
		InstrumentID:  forfeit.InstrumentID,
		TradeType:     ForfeitTrade,
		Quantity:      sumLotSelections(forfeit.LotSelections),
		Date:          forfeit.Date,
	}
	if err := dbTx.Create(&trade).Error; err != nil {
		return err
	}
	if err := forfeitLots(ctx, dbTx, splits, forfeit.LotSelections, LotQtyEpsilon, forfeit.Date, trade.ID, forfeit.AccountID, forfeit.InstrumentID); err != nil {
		return err
	}

	if err := store.updatePosition(ctx, dbTx, splits, forfeit.AccountID, forfeit.InstrumentID); err != nil {
		return err
	}
	if old.AccountID == forfeit.AccountID && old.InstrumentID == forfeit.InstrumentID {
		return nil
	}
	return store.updatePosition(ctx, dbTx, allSplits[old.InstrumentID], old.AccountID, old.InstrumentID)
}

// forfeitedQuantity returns the quantity of the forfeit trade of a transaction, or 0 without one.
func forfeitedQuantity(ctx context.Context, dbTx *gorm.DB, id uint) (float64, error) {
	var trades []dbTrade
	if err := dbTx.WithContext(ctx).Where("transaction_id = ?", id).Find(&trades).Error; err != nil {
		return 0, err
	}
	var quantity float64
	for i := range trades {
		if trades[i].TradeType == ForfeitTrade {
			quantity = trades[i].Quantity
		}
	}
	return quantity, nil
}

type ListOpts struct {
	StartDate     time.Time
	EndDate       time.Time
	AccountID     []int
	Types         []TxType
	CategoryIDs   []uint
	HasAttachment *bool
	Search        string
	Limit         int
	Page          int
}

const (
	MaxSearchResults     = 300
	DefaultSearchResults = 30
)

// ListTransactions returns a paginated list of transactions matching the filter criteria,
// along with the total count of matching transactions (before pagination).
// intermediate is the raw row shape returned by the ListTransactions query
// before it is converted into typed Transaction values.
type intermediate struct {
	Date          time.Time
	Description   string
	Notes         string
	Type          TxType
	TransactionID uint
	AttachmentID  *uint

	CategoryID       uint
	AccountID        uint
	IncomeAccountID  uint
	IncomeAmount     float64
	ExpenseAccountID uint
	ExpenseAmount    float64
	OriginAccountID  uint
	OriginAmount     float64
	TargetAccountID  uint
	TargetAmount     float64

	StockCashAccountID uint
	StockCashAmount    float64

	TradeBuyAccountID      uint
	TradeBuyInstrumentID   uint
	TradeBuyQuantity       float64
	TradeBuyAmount         float64
	TradeSellAccountID     uint
	TradeSellInstrumentID  uint
	TradeSellQuantity      float64
	TradeSellPricePerShare float64
	TradeSellAmount        float64
	TradeGrantAccountID    uint
	TradeGrantInstrumentID uint
	TradeGrantQuantity     float64
	TradeGrantFmv          float64

	TradeTransferSourceID     uint
	TradeTransferTargetID     uint
	TradeTransferInstrumentID uint
	TradeTransferQuantity     float64

	BalanceStatusAmount float64

	// Stock vest fields
	VestingPrice     float64
	VestCategoryID   uint
	VestIncomeAmount float64

	// Stock forfeit fields
	ForfeitAccountID    uint
	ForfeitInstrumentID uint
	ForfeitQuantity     float64

	RevaluationAmount  float64
	RevaluationBalance float64
}

func (store *Store) ListTransactions(ctx context.Context, opts ListOpts) ([]Transaction, int64, error) {
	db := store.db.WithContext(ctx).Table("db_transactions")

	startDate := toDate(opts.StartDate)
	endDate := endOfDay(opts.EndDate)

	db = db.Select(`
        db_transactions.id AS transaction_id,
        db_transactions.date,
        db_transactions.description,
        db_transactions.notes,
        db_transactions.type,
        db_transactions.attachment_id,
		COALESCE(MAX(db_entries.category_id), 0) AS category_id,
		COALESCE(MAX(db_entries.account_id), 0) AS account_id,

        -- income
        CAST(MAX(CASE WHEN db_entries.entry_type = 1 THEN db_entries.account_id END) AS INTEGER) AS income_account_id,
        CAST(SUM(CASE WHEN db_entries.entry_type = 1 THEN db_entries.amount ELSE 0 END) AS REAL) AS income_amount,

        -- expense
        CAST(MAX(CASE WHEN db_entries.entry_type = 2 THEN db_entries.account_id END) AS INTEGER) AS expense_account_id,
        CAST(SUM(CASE WHEN db_entries.entry_type = 2 THEN db_entries.amount ELSE 0 END) AS REAL) AS expense_amount,

        -- transfer (out)
        CAST(MAX(CASE WHEN db_entries.entry_type = 4 THEN db_entries.account_id END) AS INTEGER) AS origin_account_id,
        CAST(SUM(CASE WHEN db_entries.entry_type = 4 THEN db_entries.amount ELSE 0 END) AS REAL) AS origin_amount,

        -- transfer (in)
        CAST(MAX(CASE WHEN db_entries.entry_type = 3 THEN db_entries.account_id END) AS INTEGER) AS target_account_id,
        CAST(SUM(CASE WHEN db_entries.entry_type = 3 THEN db_entries.amount ELSE 0 END) AS REAL) AS target_amount,

        -- stock cash leg (out=7, in=8)
        CAST(MAX(CASE WHEN db_entries.entry_type IN (7, 8) THEN db_entries.account_id END) AS INTEGER) AS stock_cash_account_id,
        CAST(MAX(CASE WHEN db_entries.entry_type IN (7, 8) THEN db_entries.amount END) AS REAL) AS stock_cash_amount,

        -- stock buy/sell/grant from trades
        CAST(MAX(CASE WHEN db_trades.trade_type = 1 THEN db_trades.account_id END) AS INTEGER) AS trade_buy_account_id,
        CAST(MAX(CASE WHEN db_trades.trade_type = 1 THEN db_trades.instrument_id END) AS INTEGER) AS trade_buy_instrument_id,
        CAST(MAX(CASE WHEN db_trades.trade_type = 1 THEN db_trades.quantity END) AS REAL) AS trade_buy_quantity,
        CAST(MAX(CASE WHEN db_trades.trade_type = 1 THEN db_trades.total_amount END) AS REAL) AS trade_buy_amount,
        CAST(MAX(CASE WHEN db_trades.trade_type = 2 THEN db_trades.account_id END) AS INTEGER) AS trade_sell_account_id,
        CAST(MAX(CASE WHEN db_trades.trade_type = 2 THEN db_trades.instrument_id END) AS INTEGER) AS trade_sell_instrument_id,
        CAST(MAX(CASE WHEN db_trades.trade_type = 2 THEN db_trades.quantity END) AS REAL) AS trade_sell_quantity,
        COALESCE(MAX(CASE WHEN db_trades.trade_type = 2 THEN db_trades.price_per_share END), 0) AS trade_sell_price_per_share,
        CAST(MAX(CASE WHEN db_trades.trade_type = 2 THEN db_trades.total_amount END) AS REAL) AS trade_sell_amount,
        CAST(MAX(CASE WHEN db_trades.trade_type = 3 THEN db_trades.account_id END) AS INTEGER) AS trade_grant_account_id,
        CAST(MAX(CASE WHEN db_trades.trade_type = 3 THEN db_trades.instrument_id END) AS INTEGER) AS trade_grant_instrument_id,
        CAST(MAX(CASE WHEN db_trades.trade_type = 3 THEN db_trades.quantity END) AS REAL) AS trade_grant_quantity,
        CAST(MAX(CASE WHEN db_trades.trade_type = 3 THEN db_trades.price_per_share END) AS REAL) AS trade_grant_fmv,
        CAST(MAX(CASE WHEN db_trades.trade_type = 4 THEN db_trades.account_id END) AS INTEGER) AS trade_transfer_source_id,
        CAST(MAX(CASE WHEN db_trades.trade_type = 5 THEN db_trades.account_id END) AS INTEGER) AS trade_transfer_target_id,
        CAST(MAX(CASE WHEN db_trades.trade_type IN (4, 5) THEN db_trades.instrument_id END) AS INTEGER) AS trade_transfer_instrument_id,
        CAST(MAX(CASE WHEN db_trades.trade_type IN (4, 5) THEN db_trades.quantity END) AS REAL) AS trade_transfer_quantity,

        -- stock vest
        COALESCE(MAX(CASE WHEN db_trades.trade_type = 5 THEN db_trades.price_per_share END), 0) AS vesting_price,
        COALESCE(CAST(MAX(CASE WHEN db_entries.entry_type = 13 THEN db_entries.category_id END) AS INTEGER), 0) AS vest_category_id,
        COALESCE(MAX(CASE WHEN db_entries.entry_type = 13 THEN db_entries.amount END), 0) AS vest_income_amount,

        -- stock forfeit (trade_type = 6)
        CAST(MAX(CASE WHEN db_trades.trade_type = 6 THEN db_trades.account_id END) AS INTEGER) AS forfeit_account_id,
        CAST(MAX(CASE WHEN db_trades.trade_type = 6 THEN db_trades.instrument_id END) AS INTEGER) AS forfeit_instrument_id,
        CAST(MAX(CASE WHEN db_trades.trade_type = 6 THEN db_trades.quantity END) AS REAL) AS forfeit_quantity,

        -- balance status
        CAST(SUM(CASE WHEN db_entries.entry_type = 12 THEN db_entries.amount ELSE 0 END) AS REAL) AS balance_status_amount,

        -- revaluation
        CAST(SUM(CASE WHEN db_entries.entry_type = 14 THEN db_entries.amount ELSE 0 END) AS REAL) AS revaluation_amount,
        CAST(MAX(CASE WHEN db_entries.entry_type = 14 THEN db_entries.balance ELSE 0 END) AS REAL) AS revaluation_balance
    `).
		Joins("LEFT JOIN db_entries ON db_entries.transaction_id = db_transactions.id").
		Joins("LEFT JOIN db_trades ON db_trades.transaction_id = db_transactions.id")

	db = applyListFilters(db, startDate, endDate, opts)

	db = db.Group("db_transactions.id, db_transactions.date, db_transactions.description, db_transactions.notes, db_transactions.type")

	// Count total matching transactions before applying pagination.
	// We wrap the grouped query as a subquery so COUNT works correctly.
	var totalCount int64
	countErr := store.db.WithContext(ctx).Raw("SELECT COUNT(*) FROM (?) AS sub", db).Scan(&totalCount).Error
	if countErr != nil {
		return nil, 0, fmt.Errorf("count transactions: %w", countErr)
	}

	if opts.Limit == 0 {
		opts.Limit = DefaultSearchResults
	}
	if opts.Limit > MaxSearchResults {
		opts.Limit = MaxSearchResults
	}

	if opts.Page < 1 {
		opts.Page = 1
	}
	offset := (opts.Page - 1) * opts.Limit

	// Balance-status entries represent "end-of-day stated balance", so they
	// must sort as the last entry of their day.  In the DESC display order
	// that means they come FIRST within the same date (sort-key 0 < 1).
	db = db.Order("db_transactions.date DESC, CASE WHEN db_transactions.type = 9 THEN 0 ELSE 1 END, db_transactions.id DESC").
		Limit(opts.Limit).Offset(offset)

	var target []intermediate
	q := db.Scan(&target)
	if q.Error != nil {
		if errors.Is(q.Error, gorm.ErrRecordNotFound) {
			return nil, 0, ErrTransactionNotFound
		}
		return nil, 0, q.Error
	}

	var txs []Transaction
	for _, item := range target {
		txs = append(txs, intermediateToTransaction(item))
	}
	if err := store.markShortSells(ctx, txs); err != nil {
		return nil, 0, err
	}
	return txs, totalCount, nil
}

// markShortSells sets ShortAfterSplit on the stock sells of txs, as GetTransaction does, with one query for all of them.
func (store *Store) markShortSells(ctx context.Context, txs []Transaction) error {
	var sellTxIDs []uint
	for _, tx := range txs {
		if sell, ok := tx.(StockSell); ok {
			sellTxIDs = append(sellTxIDs, sell.ID)
		}
	}
	if len(sellTxIDs) == 0 {
		return nil
	}
	var shortIDs []uint
	if err := store.db.WithContext(ctx).Model(&dbLotDisposal{}).
		Distinct("db_trades.transaction_id").
		Joins("JOIN db_lots ON db_lots.id = db_lot_disposals.lot_id").
		Joins("JOIN db_trades ON db_trades.id = db_lot_disposals.sell_trade_id").
		Where("db_trades.transaction_id IN ? AND db_trades.trade_type = ? AND db_lots.short_qty > ?",
			sellTxIDs, SellTrade, LotQtyEpsilon).
		Pluck("db_trades.transaction_id", &shortIDs).Error; err != nil {
		return fmt.Errorf("failed to check the lots of the sells: %w", err)
	}
	for i, tx := range txs {
		if sell, ok := tx.(StockSell); ok && slices.Contains(shortIDs, sell.ID) {
			sell.ShortAfterSplit = true
			txs[i] = sell
		}
	}
	return nil
}

func applyListFilters(db *gorm.DB, startDate, endDate time.Time, opts ListOpts) *gorm.DB {
	db = db.Where("db_transactions.date BETWEEN ? AND ?", startDate, endDate)
	if len(opts.Types) > 0 {
		db = db.Where("db_transactions.type IN (?)", opts.Types)
	}
	if len(opts.AccountID) > 0 {
		db = db.Where(
			"(EXISTS (SELECT 1 FROM db_entries AS e WHERE e.transaction_id = db_transactions.id AND e.account_id IN (?))"+
				" OR EXISTS (SELECT 1 FROM db_trades AS t WHERE t.transaction_id = db_transactions.id AND t.account_id IN (?)))",
			opts.AccountID, opts.AccountID)
	}
	if len(opts.CategoryIDs) > 0 {
		db = db.Where(
			"EXISTS (SELECT 1 FROM db_entries AS ce WHERE ce.transaction_id = db_transactions.id AND ce.category_id IN (?))",
			opts.CategoryIDs)
		if len(opts.Types) == 0 {
			db = db.Where("db_transactions.type IN (?)", []TxType{IncomeTransaction, ExpenseTransaction, StockVestTransaction})
		}
	}
	if opts.HasAttachment != nil && *opts.HasAttachment {
		db = db.Where("db_transactions.attachment_id IS NOT NULL")
	}
	if opts.Search != "" {
		pattern := "%" + strings.ToLower(opts.Search) + "%"
		db = db.Where("(LOWER(db_transactions.description) LIKE ? OR LOWER(db_transactions.notes) LIKE ?)", pattern, pattern)
	}
	return db
}

func intermediateToTransaction(item intermediate) Transaction {
	switch item.Type {
	case IncomeTransaction:
		return Income{
			ID: item.TransactionID, Description: item.Description, Notes: item.Notes,
			Amount: item.IncomeAmount, AccountID: item.IncomeAccountID,
			CategoryID: item.CategoryID, Date: item.Date, AttachmentID: item.AttachmentID,
		}
	case ExpenseTransaction:
		return Expense{
			ID: item.TransactionID, Description: item.Description, Notes: item.Notes,
			Amount: -item.ExpenseAmount, AccountID: item.ExpenseAccountID,
			CategoryID: item.CategoryID, Date: item.Date, AttachmentID: item.AttachmentID,
		}
	case TransferTransaction:
		return Transfer{
			ID: item.TransactionID, Description: item.Description, Notes: item.Notes,
			Date: item.Date, OriginAmount: -item.OriginAmount, OriginAccountID: item.OriginAccountID,
			TargetAmount: item.TargetAmount, TargetAccountID: item.TargetAccountID,
			AttachmentID: item.AttachmentID,
		}
	case StockBuyTransaction:
		totalAmount := item.StockCashAmount
		if totalAmount < 0 {
			totalAmount = -totalAmount
		}
		return StockBuy{
			ID: item.TransactionID, Description: item.Description, Notes: item.Notes,
			Date: item.Date, InvestmentAccountID: item.TradeBuyAccountID,
			CashAccountID: item.StockCashAccountID, InstrumentID: item.TradeBuyInstrumentID,
			Quantity: item.TradeBuyQuantity, TotalAmount: totalAmount,
			StockAmount: item.TradeBuyAmount, AttachmentID: item.AttachmentID,
		}
	case StockSellTransaction:
		// StockCashAmount is the net cash-in entry (totalAmount - fees).
		// Derive fees from the difference; the cash-in entry is always non-negative.
		fees := roundMoney(item.TradeSellAmount - item.StockCashAmount)
		if fees < 0 {
			fees = 0
		}
		// ExpenseAmount (negative) includes both realized-loss and fees expenses.
		// Exclude the fee portion to get the true P&L.
		realizedGainLoss := roundMoney(item.IncomeAmount + item.ExpenseAmount + fees)
		costBasis := roundMoney(item.TradeSellAmount - fees - realizedGainLoss)
		return StockSell{
			ID: item.TransactionID, Description: item.Description, Notes: item.Notes,
			Date: item.Date, InvestmentAccountID: item.TradeSellAccountID,
			CashAccountID: item.StockCashAccountID, InstrumentID: item.TradeSellInstrumentID,
			Quantity: item.TradeSellQuantity, PricePerShare: item.TradeSellPricePerShare,
			TotalAmount: item.TradeSellAmount, Fees: fees,
			CostBasis: costBasis, RealizedGainLoss: realizedGainLoss,
			AttachmentID: item.AttachmentID,
		}
	case StockGrantTransaction:
		return StockGrant{
			ID: item.TransactionID, Description: item.Description, Notes: item.Notes,
			Date: item.Date, AccountID: item.TradeGrantAccountID,
			InstrumentID: item.TradeGrantInstrumentID, Quantity: item.TradeGrantQuantity,
			FairMarketValue: item.TradeGrantFmv, AttachmentID: item.AttachmentID,
		}
	case StockTransferTransaction:
		return StockTransfer{
			ID: item.TransactionID, Description: item.Description, Notes: item.Notes,
			Date: item.Date, SourceAccountID: item.TradeTransferSourceID,
			TargetAccountID: item.TradeTransferTargetID,
			InstrumentID:    item.TradeTransferInstrumentID,
			Quantity:        item.TradeTransferQuantity, AttachmentID: item.AttachmentID,
		}
	case StockVestTransaction:
		return StockVest{
			ID: item.TransactionID, Description: item.Description, Notes: item.Notes,
			Date: item.Date, SourceAccountID: item.TradeTransferSourceID,
			TargetAccountID: item.TradeTransferTargetID,
			InstrumentID:    item.TradeTransferInstrumentID,
			Quantity:        item.TradeTransferQuantity,
			VestingPrice:    item.VestingPrice, CategoryID: item.VestCategoryID,
			AttachmentID: item.AttachmentID,
		}
	case StockForfeitTransaction:
		return StockForfeit{
			ID: item.TransactionID, Description: item.Description, Notes: item.Notes,
			Date: item.Date, AccountID: item.ForfeitAccountID,
			InstrumentID: item.ForfeitInstrumentID,
			Quantity:     item.ForfeitQuantity,
			AttachmentID: item.AttachmentID,
		}
	case BalanceStatusTransaction:
		return BalanceStatus{
			ID: item.TransactionID, Description: item.Description, Notes: item.Notes,
			Date: item.Date, Amount: item.BalanceStatusAmount,
			AccountID: item.AccountID, AttachmentID: item.AttachmentID,
		}
	case RevaluationTransaction:
		return Revaluation{
			ID: item.TransactionID, Description: item.Description, Notes: item.Notes,
			Date: item.Date, Amount: item.RevaluationAmount, Balance: item.RevaluationBalance,
			AccountID: item.AccountID, AttachmentID: item.AttachmentID,
		}
	default:
		return EmptyTransaction{ID: item.TransactionID, Type: item.Type}
	}
}

// PriorPageBalance computes the net cash-balance effect on a single account of all
// transactions in the date range that are OLDER than the current page (i.e. at higher
// offsets in the DESC-ordered result set). This allows the frontend to compute accurate
// running balances even when entries are paginated.
func (store *Store) PriorPageBalance(ctx context.Context, opts ListOpts, accountID uint) (float64, error) {
	if opts.Page < 1 {
		opts.Page = 1
	}
	if opts.Limit == 0 {
		opts.Limit = DefaultSearchResults
	}
	if opts.Limit > MaxSearchResults {
		opts.Limit = MaxSearchResults
	}

	priorOffset := opts.Page * opts.Limit

	// Build subquery: transaction IDs matching the same filters as ListTransactions,
	// but starting at the offset AFTER the current page (older transactions).
	subQ := store.db.WithContext(ctx).Table("db_transactions").
		Select("db_transactions.id").
		Joins("LEFT JOIN db_entries ON db_entries.transaction_id = db_transactions.id").
		Joins("LEFT JOIN db_trades ON db_trades.transaction_id = db_transactions.id").
		Where("db_transactions.date BETWEEN ? AND ?", toDate(opts.StartDate), endOfDay(opts.EndDate))

	if len(opts.AccountID) > 0 {
		subQ = subQ.Where(
			"(EXISTS (SELECT 1 FROM db_entries AS e WHERE e.transaction_id = db_transactions.id AND e.account_id IN (?))"+
				" OR EXISTS (SELECT 1 FROM db_trades AS t WHERE t.transaction_id = db_transactions.id AND t.account_id IN (?)))",
			opts.AccountID, opts.AccountID)
	}

	if len(opts.Types) > 0 {
		subQ = subQ.Where("db_transactions.type IN (?)", opts.Types)
	}

	subQ = subQ.Group("db_transactions.id").
		Order("db_transactions.date DESC, CASE WHEN db_transactions.type = 9 THEN 0 ELSE 1 END, db_transactions.id DESC").
		Limit(-1).
		Offset(priorOffset)

	// Sum balance-relevant entries for those older transactions, filtered to the specific account.
	// Exclude income/expense entries from stock sell transactions: they record
	// realized gain/loss and fees for P&L but the cash flow is already captured
	// by the stockCashInEntry, so including them would double-count.
	var result float64
	err := store.db.WithContext(ctx).
		Table("db_entries").
		Joins("JOIN db_transactions AS pbt ON pbt.id = db_entries.transaction_id").
		Select("COALESCE(SUM(db_entries.amount), 0)").
		Where("db_entries.transaction_id IN (?)", subQ).
		Where("db_entries.account_id = ?", accountID).
		Where("db_entries.entry_type IN (?)", balanceEntryTypes).
		Where("NOT (db_entries.entry_type IN (?) AND pbt.type = ?)",
			[]entryType{incomeEntry, expenseEntry}, StockSellTransaction).
		Scan(&result).Error
	if err != nil {
		return 0, fmt.Errorf("prior page balance: %w", err)
	}
	return result, nil
}

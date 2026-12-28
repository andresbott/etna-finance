package backup

import (
	"encoding/json"
	"time"
)

const (
	SchemaV1 = "1.0.0"
)

const metaInfoFile = "metainfo.json"

type metaInfoV1 struct {
	Version string `json:"version"`
	Date    string `json:"date"`
}

const accountProviderFile = "account_provider.json"

type accountProviderV1 struct {
	ID          uint   `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Icon        string `json:"icon"`
}

const accountsFile = "accounts.json"

type accountV1 struct {
	ID                uint   `json:"id"`
	AccountProviderID uint   `json:"providerId"`
	Name              string `json:"name"`
	Description       string `json:"description"`
	Icon              string `json:"icon"`
	Notes             string `json:"notes,omitempty"`
	Currency          string `json:"currency"`
	Type              string `json:"accountType"`
	ImportProfileID   uint   `json:"importProfileId"`
	Favorite          bool   `json:"favorite,omitempty"`
}

const (
	incomeCategoriesFile  = "income_categories.json"
	expenseCategoriesFile = "expense_categories.json"
)

type categoryV1 struct {
	ID          uint   `json:"id"`
	ParentID    uint   `json:"ParentId"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Icon        string `json:"icon"`
}

const transactionsFile = "transactions.json"

const (
	txTypeIncome        = "income"
	txTypeExpense       = "expense"
	txTypeTransfer      = "transfer"
	txTypeStockBuy      = "stockbuy"
	txTypeStockSell     = "stocksell"
	txTypeStockGrant    = "stockgrant"
	txTypeStockTransfer = "stocktransfer"
	txTypeStockVest     = "stockvest"
	txTypeStockForfeit  = "stockforfeit"
	txTypeBalanceStatus = "balancestatus"
	txTypeRevaluation   = "revaluation"
)

type TransactionV1 struct {
	ID          uint   `json:"id"`
	Description string `json:"description"`
	Notes       string `json:"notes,omitempty"`
	// for income/expense
	Amount     float64 `json:"amount"`
	AccountID  uint    `json:"accountId"`
	CategoryID uint    `json:"categoryId"`

	// for transfer
	OriginAmount    float64 `json:"originAmount"`
	OriginAccountID uint    `json:"originAccountId"`
	TargetAmount    float64 `json:"targetAmount"`
	TargetAccountID uint    `json:"targetAccountId"`

	// for stock buy/sell
	InstrumentID        uint    `json:"instrumentId,omitempty"`
	Quantity            float64 `json:"quantity,omitempty"`
	PricePerShare       float64 `json:"pricePerShare,omitempty"`
	TotalAmount         float64 `json:"totalAmount,omitempty"`
	StockAmount         float64 `json:"stockAmount,omitempty"`
	InvestmentAccountID uint    `json:"investmentAccountId,omitempty"`
	CashAccountID       uint    `json:"cashAccountId,omitempty"`
	Fees                float64 `json:"fees,omitempty"`

	// for stock grant
	FairMarketValue float64 `json:"fairMarketValue,omitempty"`

	// for stock vest
	VestingPrice float64 `json:"vestingPrice,omitempty"`

	// for stock transfer / vest
	SourceAccountID uint `json:"sourceAccountId,omitempty"`

	// for revaluation (informative target balance)
	Balance float64 `json:"balance,omitempty"`

	AttachmentID *uint `json:"attachmentId,omitempty"`

	// How a stock transaction got its shares, see accounting.ShareSource. Backups of older versions lack both.
	StockOrder uint        `json:"stockOrder,omitempty"`
	Lots       []usedLotV1 `json:"lots,omitempty"`

	Date time.Time `json:"date"`
	Type string    `json:"type"`
}

// usedLotV1 is a part of a lot that a transaction took its shares from.
type usedLotV1 struct {
	OpenDate     time.Time `json:"openDate"`
	CostPerShare float64   `json:"costPerShare"`
	Quantity     float64   `json:"quantity"`
}

const (
	instrumentsFile    = "instruments.json"
	priceHistoryFile   = "price_history.json"
	fxRatesFile        = "fx_rates.json"
	importProfilesFile = "import_profiles.json"
	categoryRulesFile  = "category_rules.json"
)

type instrumentV1 struct {
	ID                   uint   `json:"id"`
	InstrumentProviderID uint   `json:"instrumentProviderId"`
	Symbol               string `json:"symbol"`
	Name                 string `json:"name"`
	Currency             string `json:"currency"`
	Notes                string `json:"notes,omitempty"`
	Type                 string `json:"type,omitempty"`     // backups of v0.11.4 and older lack it
	Exchange             string `json:"exchange,omitempty"` // backups of v0.11.4 and older lack it
}

// splitsFile holds all splits, deleted ones included. A backup of an older etna lacks it and has no splits.
const splitsFile = "splits.json"

// splitV1 is a stock split: From old shares of the instrument become To new shares on Date (time.DateOnly, UTC).
type splitV1 struct {
	InstrumentID uint    `json:"instrumentId"`
	Date         string  `json:"date"`
	From         float64 `json:"from"`
	To           float64 `json:"to"`
	Source       string  `json:"source"`
	Deleted      bool    `json:"deleted,omitempty"`
}

type priceRecordV1 struct {
	Symbol string    `json:"symbol"`
	Time   time.Time `json:"time"`
	Open   float64   `json:"open"`
	High   float64   `json:"high"`
	Low    float64   `json:"low"`
	Close  float64   `json:"close"`
	Volume float64   `json:"volume"`
	// Price is the legacy single-value field used by pre-OHLCV backups (schema 1.0.0).
	// Newer backups carry full OHLCV instead; see hasOHLCV.
	Price *float64 `json:"price,omitempty"`
}

// hasOHLCV reports whether the record carries a real OHLCV candle (any leg non-zero).
// Pre-OHLCV backups carry only a legacy single "price" value and no OHLCV: those records
// are not imported, leaving the series empty so the financial-backfill job can refill them
// with real OHLCV candles from the provider. See importPriceHistory.
func (p priceRecordV1) hasOHLCV() bool {
	return p.Open != 0 || p.High != 0 || p.Low != 0 || p.Close != 0 || p.Volume != 0
}

type fxRateRecordV1 struct {
	Main      string    `json:"main"`
	Secondary string    `json:"secondary"`
	Time      time.Time `json:"time"`
	Rate      float64   `json:"rate"`
}

type importProfileV1 struct {
	ID                uint   `json:"id"`
	Name              string `json:"name"`
	CsvSeparator      string `json:"csvSeparator"`
	SkipRows          int    `json:"skipRows"`
	DateColumn        string `json:"dateColumn"`
	DateFormat        string `json:"dateFormat"`
	DescriptionColumn string `json:"descriptionColumn"`
	AmountColumn      string `json:"amountColumn"`
	AmountMode        string `json:"amountMode"`
	CreditColumn      string `json:"creditColumn"`
	DebitColumn       string `json:"debitColumn"`
}

// categoryPatternsV1 holds the patterns of a category. In an older backup it is a rule group: a category can have several.
type categoryPatternsV1 struct {
	ID         uint                `json:"id,omitempty"`       // only in older backups
	Priority   int                 `json:"position,omitempty"` // only in older backups
	CategoryID uint                `json:"categoryId"`
	Patterns   []categoryPatternV1 `json:"patterns"`
}

type categoryPatternV1 struct {
	Pattern string `json:"pattern"`
	IsRegex bool   `json:"isRegex"`
}

const caseStudiesFile = "case_studies.json"

type caseStudyV1 struct {
	ID                   uint            `json:"id"`
	ToolType             string          `json:"toolType"`
	Name                 string          `json:"name"`
	Description          string          `json:"description"`
	ExpectedAnnualReturn float64         `json:"expectedAnnualReturn"`
	Params               json.RawMessage `json:"params"`
	AttachmentID         *uint           `json:"attachmentId,omitempty"`
}

const schedulesFile = "task_schedules.json"

type scheduleV1 struct {
	TaskName       string `json:"taskName"`
	CronExpression string `json:"cronExpression"`
	Enabled        bool   `json:"enabled"`
}

const (
	attachmentsFile = "attachments.json"
	attachmentsDir  = "attachments/"
)

type attachmentV1 struct {
	ID           uint   `json:"id"`
	OriginalName string `json:"originalName"`
	MimeType     string `json:"mimeType"`
	FileSize     int64  `json:"fileSize"`
	ZipPath      string `json:"zipPath"`
}

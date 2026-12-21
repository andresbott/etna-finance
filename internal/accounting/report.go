package accounting

import (
	"context"
	"errors"
	"fmt"
	"math"
	"time"

	"golang.org/x/text/currency"
)

type CategoryReport struct {
	Income   []CategoryReportItem
	Expenses []CategoryReportItem
}
type CategoryReportItem struct {
	ID          uint
	ParentID    uint
	Name        string
	Description string
	Icon        string
	Values      map[currency.Unit]CategoryReportValues
}

type CategoryReportValues struct {
	Value float64
	Count uint
}

// TODO there should be another report that converts transactions to the target currency, so that instead of
// having one report per currency we only have one with the main currency, this currently depends on having a way
// to capture currency conversion values over time + calculating the conversion at the time of the transaction not at the
// time of generating the report

// ReportInOutByCategory generates a tree report of all incomes and expenses by grouped categories during the selected time frame.
func (store *Store) ReportInOutByCategory(ctx context.Context, startDate, endDate time.Time) (CategoryReport, error) {
	report := CategoryReport{}
	incomeReport, err := store.getCategoryReport(ctx, startDate, endDate, IncomeCategory)
	if err != nil {
		return report, err
	}
	report.Income = incomeReport

	expenseReport, err := store.getCategoryReport(ctx, startDate, endDate, ExpenseCategory)
	if err != nil {
		return report, err
	}
	report.Expenses = expenseReport
	return report, nil
}

// getCategoryReport generates a flat list of report entries, where every entry is one category + the associated report value.
func (store *Store) getCategoryReport(ctx context.Context, startDate, endDate time.Time, catType CategoryType) ([]CategoryReportItem, error) {
	categories, err := store.getCategoryChildren(ctx, catType)
	if err != nil {
		return nil, err
	}
	entryTypes := mustCategory2EntryTypes(catType)
	reportItems := make([]CategoryReportItem, len(categories)+1)

	accounts, err := store.ListAccounts(ctx)
	if err != nil {
		return nil, err
	}
	currencyAccounts := getAccountIDsCurrencyMap(accounts)

	// iterate over all categories
	i := 0
	for _, item := range categories {
		values := map[currency.Unit]CategoryReportValues{}
		for curr, accountIDs := range currencyAccounts {
			opts := sumEntriesOpts{
				startDate:   startDate,
				endDate:     endDate,
				categoryIDs: item.childrenIDs,
				accountIDs:  accountIDs,
				entryTypes:  entryTypes,
			}
			sum, err := store.sumEntries(ctx, opts)
			if err != nil {
				if !errors.Is(err, ErrEntryNotFound) {
					return nil, err
				}
			}
			values[curr] = CategoryReportValues{
				Value: math.Abs(sum.Sum),
				Count: sum.Count,
			}

		}

		reportItems[i] = CategoryReportItem{
			ID:          item.ID,
			ParentID:    item.ParentID,
			Name:        item.Name,
			Description: item.Description,
			Icon:        item.Icon,
			Values:      values,
		}
		i++
	}

	// find entries without category (assigned to category 0)
	values := map[currency.Unit]CategoryReportValues{}
	for curr, accountIDs := range currencyAccounts {
		opts := sumEntriesOpts{
			startDate:   startDate,
			endDate:     endDate,
			categoryIDs: []uint{0},
			accountIDs:  accountIDs,
			entryTypes:  entryTypes,
		}
		sum, err := store.sumEntries(ctx, opts)
		if err != nil {
			if !errors.Is(err, ErrEntryNotFound) {
				return nil, err
			}
		}
		values[curr] = CategoryReportValues{
			Value: math.Abs(sum.Sum),
			Count: sum.Count,
		}
	}

	reportItems[i] = CategoryReportItem{
		ID:          0,
		ParentID:    0,
		Name:        "unclassified",
		Description: "entries without any category",
		Values:      values,
	}

	return reportItems, nil
}

// mustCategory2EntryTypes is an internal function to convert category types into entry types
// note that it will panic on wrong category type.
func mustCategory2EntryTypes(catType CategoryType) []entryType {
	switch catType {
	case IncomeCategory:
		return []entryType{incomeEntry, stockVestIncomeEntry}
	case ExpenseCategory:
		return []entryType{expenseEntry}
	default:
		panic("wrong category type")
	}
}

// getAccountIDsCurrencyMap takes a list of accounts and organizes them per currency.
func getAccountIDsCurrencyMap(in []Account) map[currency.Unit][]uint {
	accountsByCurrency := make(map[currency.Unit][]uint)
	for _, got := range in {
		account := got
		accountsByCurrency[account.Currency] = append(accountsByCurrency[account.Currency], account.ID)
	}
	return accountsByCurrency
}

// AccountBalance is the balance of an account at a point in time, in the account's own currency and in the
// main currency.
type AccountBalance struct {
	Date time.Time
	// NativeBalance is the balance in the account's own currency.
	NativeBalance float64
	// MainCurrencyBalance is the balance converted to the main currency at the FX rate of Date. It equals
	// NativeBalance when the account uses the main currency or no main currency is configured.
	MainCurrencyBalance float64
	// HasUnconvertedAmounts is true when an FX rate (or, for investment accounts, a price) was missing, so
	// some amounts are included unconverted (or, without a price, left out).
	HasUnconvertedAmounts bool
	// EntryCount is the number of entries summed for this step; the first step counts every entry up to Date.
	// Investment accounts are valued from positions and leave it at 0.
	EntryCount uint
}

// entry types used when calling sum entries for balance purposes
// balanceEntryTypes lists entry types that affect cash balance.
// Position entries (stockBuyEntry, stockSellEntry) are no longer in db_entries — they are tracked via db_trades.
var balanceEntryTypes = []entryType{incomeEntry, expenseEntry, transferInEntry, transferOutEntry, stockCashOutEntry, stockCashInEntry, revaluationEntry}

// AccountBalanceSingle get the balance of a single account on a given point in time.
func (store *Store) AccountBalanceSingle(ctx context.Context, accountID uint, endDate time.Time) (AccountBalance, error) {
	// NOTE: it is intentional to call AccountBalance with modified props, this is done to align the behavior
	// of a caller using the same props on AccountBalance instead of AccountBalanceSingle.
	// in this sense, AccountBalanceSingle is just a convenience wrapper
	got, err := store.AccountBalance(ctx, accountID, 0, time.Time{}, endDate)
	if err != nil {
		return AccountBalance{}, err
	}
	return got[0], nil
}

// AccountBalance returns a slice of AccountBalance, with N steps of balance spread between the start and the end date
// this allows to generate balance graphs.
// If zero or 1 steps are selected, a slice with size 1 is returned that contains the balance at end date.
// For cash-like accounts, the implementation sums delta entries for every step.
// For investment/restricted-stock accounts, it reconstructs position market value at each step.
// Every step carries the balance in the account's own currency and in the main currency; the main-currency
// value uses the FX rate at the step's end date. If no FX rate is available for a step, the unconverted value
// is used and AccountBalance.HasUnconvertedAmounts is set to true.
func (store *Store) AccountBalance(ctx context.Context, accountID uint, steps int, startDate, endDate time.Time) ([]AccountBalance, error) {
	if endDate.Before(startDate) {
		return nil, errors.New("end date must be after start date")
	}
	account, err := store.GetAccount(ctx, accountID)
	if err != nil {
		return nil, err
	}
	accountCurrency := account.Currency.String()

	// Investment and restricted-stock accounts: use market-value-based calculation
	if isInvestmentType(account.Type) {
		return store.investmentBalanceSteps(ctx, accountID, accountCurrency, steps, startDate, endDate)
	}

	// Cash-like accounts: accumulate balance in original currency, convert total at each step's FX rate
	return store.cashBalanceSteps(ctx, accountID, accountCurrency, steps, startDate, endDate)
}

// investmentBalanceSteps calculates market-value-based balance for investment accounts
// at each step date, using the same step-splitting logic as the cash-flow methods.
func (store *Store) investmentBalanceSteps(ctx context.Context, accountID uint, accountCurrency string, steps int, startDate, endDate time.Time) ([]AccountBalance, error) {
	dates := store.computeStepDates(steps, startDate, endDate)

	results := make([]AccountBalance, len(dates))
	for i, date := range dates {
		value, err := store.investmentValueAtDate(ctx, accountID, accountCurrency, date)
		if err != nil {
			return nil, err
		}
		value.Date = toDate(date)
		results[i] = value
	}
	return results, nil
}

// computeStepDates returns the list of step end-dates for a balance report, matching
// the same logic used by the cash-flow methods.
func (store *Store) computeStepDates(steps int, startDate, endDate time.Time) []time.Time {
	if steps <= 1 {
		return []time.Time{endDate}
	}

	if startDate.IsZero() {
		// One step per day, ending at endDate
		start := toDate(endDate).AddDate(0, 0, -1*(steps-1))
		stepDuration := time.Hour * 24
		dates := make([]time.Time, steps)
		for i := range steps {
			dateFrom := start.Add(time.Duration(i) * stepDuration)
			dateTo := dateFrom.Add(stepDuration).Add(-time.Nanosecond)
			if i == steps-1 {
				dateTo = endOfDay(endDate)
			}
			dates[i] = dateTo
		}
		return dates
	}

	// Equal steps between startDate and endDate
	startDate = toDate(startDate)
	dates := []time.Time{endOfDay(startDate)}

	advancedStart := startDate.Add(24 * time.Hour)
	if !endDate.After(advancedStart) {
		return dates
	}

	daysInRange := int(endDate.Sub(advancedStart).Hours() / 24)
	if daysInRange <= 0 {
		daysInRange = 1
	}
	stepCount := min(steps-1, daysInRange)
	stepDuration := endDate.Sub(advancedStart) / time.Duration(stepCount)

	for i := range stepCount {
		dateFrom := advancedStart.Add(time.Duration(i) * stepDuration)
		dateTo := dateFrom.Add(stepDuration).Add(-time.Nanosecond)
		if i == stepCount-1 {
			dateTo = endOfDay(endDate)
		}
		dates = append(dates, dateTo)
	}
	return dates
}

// convertAmount converts an amount from one currency to another using the FX rate at time t. Rates are
// stored against the main currency with the convention "main/X" (e.g. "CHF/USD" = how many USD per 1 CHF),
// so an amount in X converts to the main currency as amount / rate, and a conversion between two
// non-main currencies goes through the main currency.
// Returns the original amount and unconverted=false when there is nothing to convert: same currency,
// or no market data or main currency configured. Returns the original amount and unconverted=true when
// a needed rate is missing or zero.
func (store *Store) convertAmount(ctx context.Context, amount float64, from, to string, t time.Time) (float64, bool) {
	if from == to || store.marketData == nil || store.mainCurrency == "" {
		return amount, false
	}
	// The market store (timeseries) rejects non-UTC times. t may be in a non-UTC zone
	// (e.g. the report handler's default time.Now()); .UTC() preserves the instant while
	// satisfying that contract.
	t = t.UTC()

	inMain := amount
	if from != store.mainCurrency {
		rate, ok := store.mainCurrencyRate(ctx, from, t)
		if !ok {
			return amount, true
		}
		inMain = amount / rate
	}
	if to == store.mainCurrency {
		return inMain, false
	}
	rate, ok := store.mainCurrencyRate(ctx, to, t)
	if !ok {
		return amount, true
	}
	return inMain * rate, false
}

// mainCurrencyRate returns the "main/secondary" FX rate at time t, or false when it is missing or zero.
func (store *Store) mainCurrencyRate(ctx context.Context, secondary string, t time.Time) (float64, bool) {
	rate, found, err := store.marketData.RateAt(ctx, store.mainCurrency, secondary, t)
	if err != nil || !found || rate == 0 {
		return 0, false
	}
	return rate, true
}

// cashBalanceSteps calculates cash-flow-based balance for cash-like accounts at each step date.
// At each step it accumulates the raw balance in the account's original currency, then converts
// the entire balance to main currency using the FX rate at that step's date, and returns both. This
// correctly reflects FX movements on the full balance, not just on each delta.
func (store *Store) cashBalanceSteps(ctx context.Context, accountID uint, accountCurrency string, steps int, startDate, endDate time.Time) ([]AccountBalance, error) {
	dates := store.computeStepDates(steps, startDate, endDate)

	var rawBalance float64 // cumulative balance in original currency
	var results []AccountBalance
	prevDateTo := time.Time{}

	for i, dateTo := range dates {
		dateFrom := prevDateTo
		if i == 0 {
			dateFrom = time.Time{} // first step: sum all entries from beginning of time
		}

		opts := sumEntriesOpts{
			startDate:  dateFrom,
			endDate:    dateTo,
			accountIDs: []uint{accountID},
			entryTypes: balanceEntryTypes,
		}

		sum, err := store.sumBalanceEntries(ctx, opts)
		if err != nil {
			return nil, err
		}

		rawBalance += sum.Sum // accumulate in original currency
		// Convert the entire balance at this step's FX rate
		converted, unconverted := store.convertAmount(ctx, rawBalance, accountCurrency, store.mainCurrency, dateTo)

		results = append(results, AccountBalance{
			Date:                  toDate(dateTo),
			NativeBalance:         rawBalance,
			MainCurrencyBalance:   converted,
			HasUnconvertedAmounts: unconverted,
			EntryCount:            sum.Count,
		})

		prevDateTo = dateTo
	}

	return results, nil
}

// investmentValueAtDate calculates the total market value of an investment/restricted-stock
// account at a given date. It reconstructs positions from lots and disposals, then multiplies
// by the instrument price at that date, converting to the account currency and to the main currency.
// The returned AccountBalance has no Date set. HasUnconvertedAmounts is true if any position could
// not be fully converted (missing price or FX rate).
func (store *Store) investmentValueAtDate(ctx context.Context, accountID uint, accountCurrency string, date time.Time) (AccountBalance, error) {
	if store.marketData == nil {
		return AccountBalance{HasUnconvertedAmounts: true}, nil
	}
	positions, err := store.positionsAtDate(ctx, accountID, date)
	if err != nil {
		return AccountBalance{}, err
	}

	var total AccountBalance
	for instrumentID, quantity := range positions {
		value := store.positionValue(ctx, instrumentID, quantity, accountCurrency, date)
		total.NativeBalance += value.NativeBalance
		total.MainCurrencyBalance += value.MainCurrencyBalance
		total.HasUnconvertedAmounts = total.HasUnconvertedAmounts || value.HasUnconvertedAmounts
	}
	return total, nil
}

// positionsAtDate returns how many shares of each instrument an account held at a given date, in today's shares, as the
// prices of the market data are. It takes the lots opened until then, and subtracts the disposals until then.
func (store *Store) positionsAtDate(ctx context.Context, accountID uint, date time.Time) (map[uint]float64, error) {
	beforeDate := endOfDay(date)
	now := time.Now()
	lots, err := store.ListLots(ctx, ListLotsOpts{
		AccountID:  accountID,
		BeforeDate: &beforeDate,
	})
	if err != nil {
		return nil, fmt.Errorf("failed to list lots: %w", err)
	}
	instrumentIDs := make([]uint, len(lots))
	for i, lot := range lots {
		instrumentIDs[i] = lot.InstrumentID
	}
	splits, err := store.loadSplits(ctx, instrumentIDs...)
	if err != nil {
		return nil, err
	}

	positions := map[uint]float64{}
	for _, lot := range lots {
		// Skip lots that were fully closed before the target date
		if lot.ClosedDate != nil && !lot.ClosedDate.After(date) {
			continue
		}
		var disposals []dbLotDisposal
		if err := store.db.WithContext(ctx).
			Where("lot_id = ? AND date <= ?", lot.ID, beforeDate).
			Find(&disposals).Error; err != nil {
			return nil, fmt.Errorf("failed to query disposals: %w", err)
		}
		var disposedQty float64
		for _, d := range disposals {
			disposedQty += d.Quantity
		}
		if quantity := lot.OriginalQty - disposedQty; quantity > 0 {
			positions[lot.InstrumentID] += quantity * splitFactorBetween(splits[lot.InstrumentID], lot.OpenDate, now)
		}
	}
	return positions, nil
}

// positionValue returns the market value of shares at a given date, in the account currency and in the main currency.
// Without a price, the value is 0 and HasUnconvertedAmounts is true.
func (store *Store) positionValue(ctx context.Context, instrumentID uint, quantity float64, accountCurrency string, date time.Time) AccountBalance {
	inst, err := store.marketData.GetInstrument(ctx, instrumentID)
	if err != nil {
		return AccountBalance{HasUnconvertedAmounts: true}
	}
	// .UTC() satisfies the UTC-only contract of the market data without shifting the instant
	// (date may be in a non-UTC zone from the handler's default time.Now()).
	price, found, err := store.marketData.PriceAt(ctx, inst.Symbol, endOfDay(date).UTC())
	if err != nil || !found {
		return AccountBalance{HasUnconvertedAmounts: true}
	}

	value := quantity * price
	native, nativeUnconverted := store.convertAmount(ctx, value, inst.Currency.String(), accountCurrency, date)
	converted, unconverted := store.convertAmount(ctx, value, inst.Currency.String(), store.mainCurrency, date)
	return AccountBalance{
		NativeBalance:         native,
		MainCurrencyBalance:   converted,
		HasUnconvertedAmounts: nativeUnconverted || unconverted,
	}
}

// MonthlyIncome is the income of one calendar month, in the main currency.
type MonthlyIncome struct {
	// Month is the first day of the month, at 00:00 UTC.
	Month time.Time
	// Amount is the sum of the income entries of the month, converted to the main currency at the date of each entry.
	Amount float64
	// HasUnconvertedAmounts is true when an FX rate was missing, so some amounts are included unconverted.
	HasUnconvertedAmounts bool
}

// incomeRow is one income entry with the date of its transaction.
type incomeRow struct {
	ID            uint
	Amount        float64
	AccountID     uint
	TransactionID uint
	EntryType     entryType
	Date          time.Time
}

// MonthlyIncome returns the income per calendar month that the range touches, in order and zero-filled. The income
// is the sum of the income and RSU vest entries of the given accounts, between startDate and the end of the day of
// endDate. Every entry is converted to the main currency at the date of its transaction.
func (store *Store) MonthlyIncome(ctx context.Context, accountIDs []uint, startDate, endDate time.Time) ([]MonthlyIncome, error) {
	if endDate.Before(startDate) {
		return nil, errors.New("end date must be after start date")
	}
	currencies := make(map[uint]string, len(accountIDs))
	for _, id := range accountIDs {
		account, err := store.GetAccount(ctx, id)
		if err != nil {
			return nil, err
		}
		currencies[id] = account.Currency.String()
	}

	months := monthsBetween(startDate, endDate)
	if len(accountIDs) == 0 {
		return months, nil
	}
	rows, err := store.incomeRows(ctx, accountIDs, startDate, endOfDay(endDate))
	if err != nil {
		return nil, err
	}
	store.addIncomeToMonths(ctx, months, rows, currencies)
	return months, nil
}

// monthsBetween returns a zero-valued MonthlyIncome for every calendar month that the range touches.
func monthsBetween(startDate, endDate time.Time) []MonthlyIncome {
	first := time.Date(startDate.Year(), startDate.Month(), 1, 0, 0, 0, 0, time.UTC)
	last := time.Date(endDate.Year(), endDate.Month(), 1, 0, 0, 0, 0, time.UTC)
	var months []MonthlyIncome
	for m := first; !m.After(last); m = m.AddDate(0, 1, 0) {
		months = append(months, MonthlyIncome{Month: m})
	}
	return months
}

// incomeRows loads the income entries of the accounts in the date range.
func (store *Store) incomeRows(ctx context.Context, accountIDs []uint, startDate, endDate time.Time) ([]incomeRow, error) {
	var rows []incomeRow
	err := store.db.WithContext(ctx).Table("db_entries").
		Select("db_entries.id, db_entries.amount, db_entries.account_id, db_entries.transaction_id, db_entries.entry_type, db_transactions.date").
		Joins("JOIN db_transactions ON db_transactions.id = db_entries.transaction_id").
		Where("db_transactions.date BETWEEN ? AND ?", startDate, endDate).
		Where("db_entries.account_id IN (?)", accountIDs).
		Where("db_entries.entry_type IN (?)", mustCategory2EntryTypes(IncomeCategory)).
		Scan(&rows).Error
	if err != nil {
		return nil, fmt.Errorf("failed to query income entries: %w", err)
	}
	return rows, nil
}

// addIncomeToMonths converts every row to the main currency and adds it to the month of its date.
func (store *Store) addIncomeToMonths(ctx context.Context, months []MonthlyIncome, rows []incomeRow, currencies map[uint]string) {
	if len(months) == 0 {
		return
	}
	for _, row := range rows {
		date := row.Date.UTC()
		idx := (date.Year()-months[0].Month.Year())*12 + int(date.Month()) - int(months[0].Month.Month())
		if idx < 0 || idx >= len(months) {
			continue
		}
		from := currencies[row.AccountID]
		if row.EntryType == stockVestIncomeEntry {
			from = store.vestCurrency(ctx, row.TransactionID, from)
		}
		amount, unconverted := store.convertAmount(ctx, row.Amount, from, store.mainCurrency, date)
		months[idx].Amount += amount
		months[idx].HasUnconvertedAmounts = months[idx].HasUnconvertedAmounts || unconverted
	}
}

// vestCurrency returns the currency of a vest income entry. The entry holds the vesting price times the quantity, so
// it is in the currency of the instrument, whatever the currency of the account. fallback is used when the
// instrument cannot be found.
func (store *Store) vestCurrency(ctx context.Context, transactionID uint, fallback string) string {
	var trade dbTrade
	if err := store.db.WithContext(ctx).Where("transaction_id = ?", transactionID).Limit(1).Find(&trade).Error; err != nil || trade.ID == 0 {
		return fallback
	}
	instrument, err := store.GetInstrument(ctx, trade.InstrumentID)
	if err != nil {
		return fallback
	}
	return instrument.Currency.String()
}

// isInvestmentType returns true for account types that hold positions valued at market price.
func isInvestmentType(t AccountType) bool {
	return t == InvestmentAccountType || t == RestrictedStockAccountType
}

// endOfDay returns a time.Time on the last nanosecond of the day for the provided input time.
func endOfDay(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day()+1, 0, 0, 0, 0, t.Location()).Add(-time.Nanosecond)
}

// toDate returns the first second of the day for the provided input time.
func toDate(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, t.Location())
}

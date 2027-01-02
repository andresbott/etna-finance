package backup

import (
	"archive/zip"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/go-bumbu/tempo"
	"golang.org/x/text/currency"
	"gorm.io/gorm"

	"github.com/andresbott/etna/internal/accounting"
	"github.com/andresbott/etna/internal/csvimport"
	"github.com/andresbott/etna/internal/filestore"
	"github.com/andresbott/etna/internal/marketdata"
	"github.com/andresbott/etna/internal/taskrunner"
	"github.com/andresbott/etna/internal/toolsdata"
)

// Import replaces the data of all stores with the backup in the zip file. It either restores everything or
// changes nothing: it checks the whole backup before the first change, runs all changes in one database
// transaction, and removes the old attachment files only after the commit.
//
// The error is ErrInvalidBackup when the backup file is the cause, and not the server.
//
// An old attachment file that cannot be removed is only logged, because the data is restored by then. An
// attachment in the backup that does not have its original size is restored and logged. The logger is optional.
func Import(ctx context.Context, stores Stores, file string, logger *slog.Logger) error {
	if err := stores.validate(); err != nil {
		return err
	}
	if logger == nil {
		logger = slog.New(slog.DiscardHandler)
	}
	release, err := acquire(ctx)
	if err != nil {
		return err
	}
	defer release()

	zipPath, err := checkZip(file)
	if err != nil {
		return err
	}
	r, err := zip.OpenReader(zipPath)
	if err != nil {
		return readError(fmt.Errorf("failed to open zip: %w", err))
	}
	defer func() {
		_ = r.Close()
	}()

	data, err := loadBackup(r.File)
	if err != nil {
		return readError(err)
	}
	return restore(ctx, stores, r.File, data, logger)
}

// restore writes the attachment files of the backup as new files, replaces the rows of all stores in one
// transaction, and removes the old files. When it fails, also with a panic, it removes the new files.
func restore(ctx context.Context, stores Stores, files []*zip.File, data backupData, logger *slog.Logger) (err error) {
	var staged []stagedAttachment
	committed := false
	defer func() {
		if !committed && len(staged) > 0 {
			err = errors.Join(err, stores.Files.RemoveFiles(stagedPaths(staged)))
		}
	}()

	// This reads every attachment of the backup before the first change of the data
	staged, err = stageAttachments(stores.Files, files, data.attachments, logger)
	if err != nil {
		return err
	}

	var oldFiles []string
	var dropped map[uint][]csvimport.CategoryPattern
	err = inTransaction(ctx, stores.DB, func(tx *gorm.DB) error {
		var err error
		oldFiles, dropped, err = replaceData(ctx, tx, stores, data, staged)
		return err
	})
	if err != nil {
		return err
	}
	committed = true

	if len(dropped) > 0 {
		logger.Warn("the restore left out the category rules of categories that are not in the backup",
			slog.String("component", "backup"),
			slog.Any("patterns", csvimport.DescribePatterns(dropped)),
		)
	}
	if err := removeOldFiles(stores.Files, oldFiles, stagedPaths(staged)); err != nil {
		logger.Warn("the restore is complete, but some old attachment files could not be removed",
			slog.String("component", "backup"),
			slog.String("error", err.Error()),
		)
	}
	return nil
}

// inTransaction runs fn in a transaction that is closed in every case when inTransaction returns.
func inTransaction(ctx context.Context, db *gorm.DB, fn func(tx *gorm.DB) error) error {
	return db.WithContext(ctx).Connection(func(conn *gorm.DB) error {
		committing := false
		err := conn.Transaction(func(tx *gorm.DB) error {
			err := fn(tx)
			committing = err == nil
			return err
		})
		if err != nil && committing {
			// SQLite can keep a transaction open when its commit fails, for example while another process
			// reads the database. database/sql takes it for closed and reuses the connection, which would
			// block all other writes. The error of the rollback says that the transaction is closed already.
			_, _ = conn.Statement.ConnPool.ExecContext(context.WithoutCancel(ctx), "ROLLBACK")
		}
		return err
	})
}

// replaceData deletes the rows of all stores and creates those of the backup, all in tx. It returns the
// storage paths of the old attachment files, which it does not touch, and the patterns that importData dropped.
func replaceData(ctx context.Context, tx *gorm.DB, stores Stores, data backupData, staged []stagedAttachment) (oldFiles []string, dropped map[uint][]csvimport.CategoryPattern, err error) {
	// The first statement must be a write, so this wipe comes before withTx, which reads. In SQLite, a
	// transaction that starts with a read fails at its first write after another connection has committed.
	if err := stores.CSVImport.WithTx(tx).WipeData(ctx); err != nil {
		return nil, nil, err
	}
	bound, err := stores.withTx(tx)
	if err != nil {
		return nil, nil, err
	}
	oldFiles, err = wipeOtherStores(ctx, bound)
	if err != nil {
		return nil, nil, err
	}
	dropped, err = importData(ctx, bound, data, staged)
	return oldFiles, dropped, contentError(err)
}

// wipeOtherStores deletes the rows of all stores but the csv import store. It returns the storage paths of
// the attachment files.
func wipeOtherStores(ctx context.Context, stores Stores) ([]string, error) {
	if err := stores.Accounting.WipeData(ctx); err != nil {
		return nil, err
	}
	if err := stores.MarketData.WipeData(ctx); err != nil {
		return nil, err
	}
	if stores.ToolsData != nil {
		if err := stores.ToolsData.WipeData(ctx); err != nil {
			return nil, err
		}
	}
	if stores.Schedules != nil {
		if err := stores.Schedules.WipeData(ctx); err != nil {
			return nil, err
		}
	}
	if stores.PaperTrading != nil {
		if err := stores.PaperTrading.WipeData(ctx); err != nil {
			return nil, err
		}
	}
	if stores.Files == nil {
		return nil, nil
	}
	return stores.Files.WipeRows(ctx)
}

// importData creates the rows of the backup in the empty stores. It returns the patterns that importCategoryPatterns
// dropped.
func importData(ctx context.Context, stores Stores, data backupData, staged []stagedAttachment) (map[uint][]csvimport.CategoryPattern, error) {
	profilesMap, err := importProfiles(ctx, stores.CSVImport, data.importProfiles)
	if err != nil {
		return nil, err
	}
	providersMap, err := importAccountProviders(ctx, stores.Accounting, data.providers)
	if err != nil {
		return nil, err
	}
	m := importMaps{}
	m.accounts, err = importAccounts(ctx, stores.Accounting, data.accounts, providersMap, profilesMap)
	if err != nil {
		return nil, err
	}
	m.income, err = importCategories(ctx, stores.Accounting, data.incomeCategories, accounting.IncomeCategory)
	if err != nil {
		return nil, err
	}
	m.expense, err = importCategories(ctx, stores.Accounting, data.expenseCategories, accounting.ExpenseCategory)
	if err != nil {
		return nil, err
	}
	m.instruments, err = importInstruments(ctx, stores.MarketData, data.instruments)
	if err != nil {
		return nil, err
	}
	m.attachments, err = importAttachments(ctx, stores.Files, staged)
	if err != nil {
		return nil, err
	}
	m.deletedAccounts, m.deletedInstruments, err = importPlaceholders(ctx, stores, data.transactions, data.scenarios, m)
	if err != nil {
		return nil, err
	}
	// The store converts the shares of the stock transactions with the splits, so they come first
	if err := importSplits(ctx, stores.MarketData, data.splits, m); err != nil {
		return nil, err
	}
	if err := importTransactions(ctx, stores.Accounting, data.transactions, splitTable(data.splits), m); err != nil {
		return nil, err
	}
	if err := importPriceHistory(ctx, stores.MarketData, data.priceHistory); err != nil {
		return nil, err
	}
	if err := importEPSHistory(ctx, stores.MarketData, data.epsHistory); err != nil {
		return nil, err
	}
	if err := importFXRates(ctx, stores.MarketData, data.fxRates); err != nil {
		return nil, err
	}
	dropped, err := importCategoryPatterns(ctx, stores.CSVImport, data.categoryRules, m.income, m.expense)
	if err != nil {
		return nil, err
	}
	if err := importCaseStudies(ctx, stores.ToolsData, data.caseStudies, m.attachments, m.accounts); err != nil {
		return nil, err
	}
	if err := importPaperTrading(ctx, stores.PaperTrading, data.scenarios, m); err != nil {
		return nil, err
	}
	if err := importSettings(ctx, stores.Settings, data.settings); err != nil {
		return nil, err
	}
	return dropped, importSchedules(ctx, stores.Schedules, data.schedules)
}

func importSchedules(ctx context.Context, schStore *taskrunner.ScheduleStore, schedules []scheduleV1) error {
	if schStore == nil {
		return nil
	}
	for _, sch := range schedules {
		if _, err := schStore.UpsertByTaskName(ctx, sch.TaskName, sch.CronExpression, sch.Enabled); err != nil {
			return fmt.Errorf("failed to create schedule for task %q: %w", sch.TaskName, err)
		}
	}
	return nil
}

func importAccountProviders(ctx context.Context, store *accounting.Store, providers []accountProviderV1) (map[uint]uint, error) {
	// map the provider id from the zip to the one created in the DB
	providersMap := map[uint]uint{}
	for _, provider := range providers {
		item := accounting.AccountProvider{Name: provider.Name, Description: provider.Description, Icon: provider.Icon}
		prID, err := store.RestoreAccountProvider(ctx, item)
		if err != nil {
			return nil, fmt.Errorf("failed to create account provider: %w", err)
		}
		providersMap[provider.ID] = prID
	}
	return providersMap, nil
}

func importAccounts(ctx context.Context, store *accounting.Store, accounts []accountV1, providersMap, profilesMap map[uint]uint) (map[uint]uint, error) {
	// map the accountIds from the zip to the one created in the DB
	accountsMap := map[uint]uint{}
	for _, account := range accounts {
		item := accounting.Account{Name: account.Name, Description: account.Description, Icon: account.Icon, Notes: account.Notes, Favorite: account.Favorite}
		item.AccountProviderID = providersMap[account.AccountProviderID]
		if account.ImportProfileID != 0 {
			item.ImportProfileID = profilesMap[account.ImportProfileID]
		}

		cur, err := currency.ParseISO(account.Currency)
		if err != nil {
			return nil, invalidBackup(fmt.Errorf("failed to parse currency %s: %w", account.Currency, err))
		}
		item.Currency = cur

		t := parseAccountType(account.Type)
		if t == accounting.UnknownAccountType {
			return nil, invalidBackup(fmt.Errorf("unable to parse account type, got unexpected %s", account.Type))
		}
		item.Type = t

		accID, err := store.RestoreAccount(ctx, item)
		if err != nil {
			return nil, fmt.Errorf("failed to create account: %w", err)
		}
		accountsMap[account.ID] = accID
	}
	return accountsMap, nil
}

func parseAccountType(in string) accounting.AccountType {
	switch in {
	case "Cash":
		return accounting.CashAccountType
	case "Checkin":
		return accounting.CheckinAccountType
	case "Savings":
		return accounting.SavingsAccountType
	case "Investment":
		return accounting.InvestmentAccountType
	case "RestrictedStock", "Unvested":
		return accounting.RestrictedStockAccountType
	case "Lent":
		return accounting.LentAccountType
	case "Pension":
		return accounting.PensionAccountType
	case "PrepaidExpense":
		return accounting.PrepaidExpenseAccountType
	default:
		return accounting.UnknownAccountType
	}
}

func importCategories(ctx context.Context, store *accounting.Store, categories []categoryV1, t accounting.CategoryType) (map[uint]uint, error) {
	categoriesMap := map[uint]uint{}
	if err := createCategoriesRecursive(ctx, store, categories, 0, t, &categoriesMap); err != nil {
		return nil, err
	}
	return categoriesMap, nil
}

// Recursive function to create categories.
func createCategoriesRecursive(ctx context.Context, store *accounting.Store, categories []categoryV1, parentID uint, t accounting.CategoryType, categoriesMap *map[uint]uint) error {
	for _, cat := range categories {
		if cat.ParentID == parentID {
			data := accounting.CategoryData{
				Name:        cat.Name,
				Description: cat.Description,
				Icon:        cat.Icon,
				Type:        t,
			}

			newParent := uint(0)
			if parentID != 0 {
				newParent = (*categoriesMap)[parentID]
			}

			newID, err := store.RestoreCategory(ctx, data, newParent)
			if err != nil {
				return err
			}
			(*categoriesMap)[cat.ID] = newID

			if err := createCategoriesRecursive(ctx, store, categories, cat.ID, t, categoriesMap); err != nil {
				return err
			}
		}
	}
	return nil
}

type importMaps struct {
	accounts    map[uint]uint
	income      map[uint]uint
	expense     map[uint]uint
	instruments map[uint]uint
	attachments map[uint]uint

	// the placeholders for the accounts and instruments that only stock transactions still know
	deletedAccounts    map[uint]uint
	deletedInstruments map[uint]uint
}

// stockAccount returns the new ID of an account of a stock transaction.
func (m importMaps) stockAccount(id uint) uint {
	if newID, ok := m.accounts[id]; ok {
		return newID
	}
	return m.deletedAccounts[id]
}

// instrument returns the new ID of an instrument of a stock transaction.
func (m importMaps) instrument(id uint) uint {
	if newID, ok := m.instruments[id]; ok {
		return newID
	}
	return m.deletedInstruments[id]
}

// importPlaceholders creates a deleted account and a deleted instrument for each one that a stock transaction has,
// but the backup lacks: the user has deleted it, and etna keeps its transactions. Each lost ID has its own
// placeholder, because transactions with the same one share their lots. The paper trades of a deleted instrument need
// one too.
func importPlaceholders(ctx context.Context, stores Stores, txs []TransactionV1, scenarios []scenarioV1, m importMaps) (accounts, instruments map[uint]uint, err error) {
	accounts, instruments = map[uint]uint{}, map[uint]uint{}
	for _, tx := range txs {
		from, to := shareAccounts(tx)
		if from == 0 && to == 0 {
			continue
		}
		for _, id := range []uint{from, to, tx.CashAccountID} {
			if err := addPlaceholder(ctx, id, m.accounts, accounts, stores.Accounting.CreateDeletedAccount); err != nil {
				return nil, nil, fmt.Errorf("failed to create the deleted account %d: %w", id, err)
			}
		}
		if err := addPlaceholder(ctx, tx.InstrumentID, m.instruments, instruments, stores.MarketData.CreateDeletedInstrument); err != nil {
			return nil, nil, fmt.Errorf("failed to create the deleted instrument %d: %w", tx.InstrumentID, err)
		}
	}
	if stores.PaperTrading == nil {
		return accounts, instruments, nil
	}
	for _, sc := range scenarios {
		for _, t := range sc.Trades {
			if err := addPlaceholder(ctx, t.InstrumentID, m.instruments, instruments, stores.MarketData.CreateDeletedInstrument); err != nil {
				return nil, nil, fmt.Errorf("failed to create the deleted instrument %d: %w", t.InstrumentID, err)
			}
		}
	}
	return accounts, instruments, nil
}

// addPlaceholder adds the ID to the placeholders, unless it is 0 or known already.
func addPlaceholder(ctx context.Context, id uint, known, placeholders map[uint]uint, create func(context.Context) (uint, error)) error {
	if id == 0 || known[id] != 0 || placeholders[id] != 0 {
		return nil
	}
	newID, err := create(ctx)
	if err != nil {
		return err
	}
	placeholders[id] = newID
	return nil
}

// v1LacksAccount reports whether a transaction has lost an account it needs. The import skips such a
// transaction, like the export does.
func v1LacksAccount(tx TransactionV1) bool {
	switch tx.Type {
	case txTypeIncome, txTypeExpense:
		return tx.AccountID == 0
	case txTypeTransfer:
		return tx.OriginAccountID == 0 || tx.TargetAccountID == 0
	default:
		return false
	}
}

func v1ToBasicTx(tx TransactionV1, m importMaps, attID *uint) (accounting.Transaction, error) {
	switch tx.Type {
	case txTypeIncome:
		return accounting.Income{
			Description: tx.Description, Notes: tx.Notes, Amount: tx.Amount,
			AccountID: m.accounts[tx.AccountID], CategoryID: m.income[tx.CategoryID],
			Date: tx.Date, AttachmentID: attID,
		}, nil
	case txTypeExpense:
		return accounting.Expense{
			Description: tx.Description, Notes: tx.Notes, Amount: tx.Amount,
			AccountID: m.accounts[tx.AccountID], CategoryID: m.expense[tx.CategoryID],
			Date: tx.Date, AttachmentID: attID,
		}, nil
	case txTypeTransfer:
		return accounting.Transfer{
			Description: tx.Description, Notes: tx.Notes,
			OriginAmount: tx.OriginAmount, TargetAmount: tx.TargetAmount,
			OriginAccountID: m.accounts[tx.OriginAccountID], TargetAccountID: m.accounts[tx.TargetAccountID],
			Date: tx.Date, AttachmentID: attID,
		}, nil
	case txTypeStockBuy:
		return accounting.StockBuy{
			Description: tx.Description, Notes: tx.Notes, Date: tx.Date,
			InvestmentAccountID: m.stockAccount(tx.InvestmentAccountID), CashAccountID: m.stockAccount(tx.CashAccountID),
			InstrumentID: m.instrument(tx.InstrumentID), Quantity: tx.Quantity,
			TotalAmount: tx.TotalAmount, StockAmount: tx.StockAmount, AttachmentID: attID,
		}, nil
	case txTypeStockSell:
		return accounting.StockSell{
			Description: tx.Description, Notes: tx.Notes, Date: tx.Date,
			InvestmentAccountID: m.stockAccount(tx.InvestmentAccountID), CashAccountID: m.stockAccount(tx.CashAccountID),
			InstrumentID: m.instrument(tx.InstrumentID), Quantity: tx.Quantity,
			PricePerShare: tx.PricePerShare, TotalAmount: tx.TotalAmount, Fees: tx.Fees, AttachmentID: attID,
		}, nil
	case txTypeStockGrant:
		return accounting.StockGrant{
			Description: tx.Description, Notes: tx.Notes, Date: tx.Date,
			AccountID: m.stockAccount(tx.AccountID), InstrumentID: m.instrument(tx.InstrumentID),
			Quantity: tx.Quantity, FairMarketValue: tx.FairMarketValue, AttachmentID: attID,
		}, nil
	case txTypeStockTransfer:
		return accounting.StockTransfer{
			Description: tx.Description, Notes: tx.Notes, Date: tx.Date,
			SourceAccountID: m.stockAccount(tx.SourceAccountID), TargetAccountID: m.stockAccount(tx.TargetAccountID),
			InstrumentID: m.instrument(tx.InstrumentID), Quantity: tx.Quantity, AttachmentID: attID,
		}, nil
	case txTypeStockVest:
		return accounting.StockVest{
			Description: tx.Description, Notes: tx.Notes, Date: tx.Date,
			SourceAccountID: m.stockAccount(tx.SourceAccountID), TargetAccountID: m.stockAccount(tx.TargetAccountID),
			InstrumentID: m.instrument(tx.InstrumentID), Quantity: tx.Quantity, VestingPrice: tx.VestingPrice,
			CategoryID: m.income[tx.CategoryID], AttachmentID: attID,
		}, nil
	case txTypeStockForfeit:
		return accounting.StockForfeit{
			Description: tx.Description, Notes: tx.Notes, Date: tx.Date,
			AccountID: m.stockAccount(tx.AccountID), InstrumentID: m.instrument(tx.InstrumentID),
			Quantity: tx.Quantity, AttachmentID: attID,
		}, nil
	case txTypeBalanceStatus:
		return accounting.BalanceStatus{
			Description: tx.Description, Notes: tx.Notes, Date: tx.Date,
			Amount: tx.Amount, AccountID: m.accounts[tx.AccountID], AttachmentID: attID,
		}, nil
	case txTypeRevaluation:
		return accounting.Revaluation{
			Description: tx.Description, Notes: tx.Notes, Date: tx.Date,
			Amount: tx.Amount, Balance: tx.Balance, AccountID: m.accounts[tx.AccountID], AttachmentID: attID,
		}, nil
	default:
		return nil, unknownTxTypeError(tx)
	}
}

// importTransactions creates the transactions. splits are the active splits of the backup, see splitTable.
func importTransactions(ctx context.Context, store *accounting.Store, txs []TransactionV1, splits map[uint][]accounting.Split, m importMaps) error {
	ordered, _ := orderTransactions(txs, splits) // loadBackup has refused a backup with missing shares
	for _, tx := range ordered {
		var remappedAttID *uint
		if tx.AttachmentID != nil {
			if newID, ok := m.attachments[*tx.AttachmentID]; ok {
				remappedAttID = &newID
			}
		}

		item, err := v1ToBasicTx(tx, m, remappedAttID)
		if err != nil {
			return err
		}
		newTxID, err := store.RestoreTransaction(ctx, item, usedLots(tx))
		if err != nil {
			return fmt.Errorf("failed to create transaction %d: %w", tx.ID, err)
		}
		if remappedAttID != nil {
			if err := store.SetAttachmentID(ctx, newTxID, remappedAttID); err != nil {
				return fmt.Errorf("failed to set attachment ID on transaction %d: %w", newTxID, err)
			}
		}
	}
	return nil
}

// checkZip validates that the given path is a zip file
// and returns its absolute path.
func checkZip(path string) (string, error) {
	absPath, err := filepath.Abs(path)
	if err != nil {
		return "", fmt.Errorf("failed to get absolute path: %w", err)
	}

	info, err := os.Stat(absPath)
	if err != nil {
		if os.IsNotExist(err) {
			return "", fmt.Errorf("path does not exist: %s", absPath)
		}
		return "", fmt.Errorf("failed to stat path: %w", err)
	}

	if info.IsDir() {
		return "", fmt.Errorf("path is a directory, not a file: %s", absPath)
	}

	if filepath.Ext(absPath) != ".zip" {
		return "", fmt.Errorf("path is not a zip file: %s", absPath)
	}

	return absPath, nil
}

func importInstruments(ctx context.Context, mdStore *marketdata.Store, instruments []instrumentV1) (map[uint]uint, error) {
	instrumentsMap := map[uint]uint{}
	for _, inst := range instruments {
		cur, err := currency.ParseISO(inst.Currency)
		if err != nil {
			return nil, invalidBackup(fmt.Errorf("failed to parse currency %s: %w", inst.Currency, err))
		}
		item := marketdata.Instrument{
			// InstrumentProviderID is copied verbatim: there is no instrument-provider
			// table to remap against (the field is currently unused / always 0).
			InstrumentProviderID: inst.InstrumentProviderID,
			Symbol:               inst.Symbol,
			Name:                 inst.Name,
			Currency:             cur,
			Notes:                inst.Notes,
			Type:                 inst.Type,
			Exchange:             inst.Exchange,
		}
		newID, err := mdStore.RestoreInstrument(ctx, item)
		if err != nil {
			return nil, fmt.Errorf("failed to create instrument: %w", err)
		}
		instrumentsMap[inst.ID] = newID
	}
	return instrumentsMap, nil
}

// importSplits creates the splits, deleted ones included, with the new instrument IDs. A split of an instrument that the
// backup lacks belongs to a deleted instrument: it gets the placeholder of its transactions. Without transactions it
// changes nothing, so it is left out.
func importSplits(ctx context.Context, mdStore *marketdata.Store, splits []splitV1, m importMaps) error {
	for _, sp := range splits {
		instrumentID := m.instrument(sp.InstrumentID)
		if instrumentID == 0 {
			continue
		}
		date, err := sp.day()
		if err != nil {
			return invalidBackup(fmt.Errorf("failed to parse the date of a split: %w", err))
		}
		_, err = mdStore.RestoreSplit(ctx, marketdata.Split{
			InstrumentID: instrumentID, Date: date, From: sp.From, To: sp.To,
			Source: marketdata.SplitSource(sp.Source), Deleted: sp.Deleted,
		})
		if err != nil {
			return fmt.Errorf("failed to create the split of instrument %d on %s: %w", sp.InstrumentID, sp.Date, err)
		}
	}
	return nil
}

func importPriceHistory(ctx context.Context, mdStore *marketdata.Store, records []priceRecordV1) error {
	// Pre-OHLCV backups carry a single legacy "price" value rather than a candle. We do not
	// synthesize flat candles from those: instead we skip them, leaving the series empty so the
	// financial-backfill job refills the window with real OHLCV from the provider. (Backfill only
	// reaches ~1 year, so legacy history older than that is intentionally dropped in this migration.)
	bySymbol := map[string][]marketdata.PricePoint{}
	var skippedLegacy int
	for _, rec := range records {
		if !rec.hasOHLCV() {
			skippedLegacy++
			continue
		}
		bySymbol[rec.Symbol] = append(bySymbol[rec.Symbol], marketdata.PricePoint{
			Time:   rec.Time,
			Open:   rec.Open,
			High:   rec.High,
			Low:    rec.Low,
			Close:  rec.Close,
			Volume: rec.Volume,
		})
	}
	if skippedLegacy > 0 {
		tempo.Info(ctx, fmt.Sprintf("backup restore: skipped %d legacy price-only record(s) without OHLCV; run the financial-backfill task to refill candles", skippedLegacy))
	}
	for symbol, points := range bySymbol {
		// The prices of a deleted instrument stay, so the series can exist without an instrument
		if err := mdStore.RegisterInstrument(ctx, symbol); err != nil {
			return fmt.Errorf("failed to register the prices of %s: %w", symbol, err)
		}
		if err := mdStore.IngestPricesBulk(ctx, symbol, points); err != nil {
			return fmt.Errorf("failed to ingest prices for %s: %w", symbol, err)
		}
	}
	return nil
}

func importFXRates(ctx context.Context, mdStore *marketdata.Store, records []fxRateRecordV1) error {
	type pair struct{ main, secondary string }
	byPair := map[pair][]marketdata.RatePoint{}
	for _, rec := range records {
		key := pair{rec.Main, rec.Secondary}
		byPair[key] = append(byPair[key], marketdata.RatePoint{
			Time: rec.Time,
			Rate: rec.Rate,
		})
	}
	for p, points := range byPair {
		// FX pairs have no instrument table — the series is the pair — so define it explicitly
		// before ingesting (ingest no longer auto-registers).
		if err := mdStore.RegisterPair(ctx, p.main, p.secondary); err != nil {
			return fmt.Errorf("failed to register FX pair %s/%s: %w", p.main, p.secondary, err)
		}
		if err := mdStore.IngestRatesBulk(ctx, p.main, p.secondary, points); err != nil {
			return fmt.Errorf("failed to ingest FX rates for %s/%s: %w", p.main, p.secondary, err)
		}
	}
	return nil
}

func importProfiles(ctx context.Context, csvStore *csvimport.Store, profiles []importProfileV1) (map[uint]uint, error) {
	profilesMap := map[uint]uint{}
	for _, p := range profiles {
		item := csvimport.ImportProfile{
			Name:              p.Name,
			CsvSeparator:      p.CsvSeparator,
			SkipRows:          p.SkipRows,
			DateColumn:        p.DateColumn,
			DateFormat:        p.DateFormat,
			DescriptionColumn: p.DescriptionColumn,
			AmountColumn:      p.AmountColumn,
			AmountMode:        p.AmountMode,
			CreditColumn:      p.CreditColumn,
			DebitColumn:       p.DebitColumn,
		}
		newID, err := csvStore.CreateProfile(ctx, item)
		if err != nil {
			return nil, fmt.Errorf("failed to create import profile: %w", err)
		}
		profilesMap[p.ID] = newID
	}
	return profilesMap, nil
}

func importCaseStudies(ctx context.Context, tdStore *toolsdata.Store, studies []caseStudyV1, attachmentsMap, accountsMap map[uint]uint) error {
	if tdStore == nil {
		return nil
	}
	for _, s := range studies {
		params := s.Params
		if s.ToolType == taxSimulatorToolType {
			params = remapTaxAccountIDs(params, accountsMap)
		}
		created, err := tdStore.Create(ctx, toolsdata.CaseStudy{
			ToolType:             s.ToolType,
			Name:                 s.Name,
			Description:          s.Description,
			ExpectedAnnualReturn: s.ExpectedAnnualReturn,
			Params:               params,
		})
		if err != nil {
			return fmt.Errorf("failed to create case study: %w", err)
		}
		// Create does not persist the attachment link; set it separately with the
		// remapped attachment ID (mirrors the toolsdata handler).
		if s.AttachmentID != nil {
			if newID, ok := attachmentsMap[*s.AttachmentID]; ok {
				if err := tdStore.SetAttachmentID(ctx, created.ToolType, created.ID, &newID); err != nil {
					return fmt.Errorf("failed to set case study attachment: %w", err)
				}
			}
		}
	}
	return nil
}

// taxSimulatorToolType is the tool type of the tax entries; their params name accounts by ID.
const taxSimulatorToolType = "tax-simulator"

// remapTaxAccountIDs rewrites the "accountIds" of the params of a tax entry to the IDs the restore
// gave the accounts, and drops IDs without an account. Params it cannot read stay as they are: the
// web UI reads them with defaults, so an unreadable entry is no reason to fail the whole restore.
func remapTaxAccountIDs(params json.RawMessage, accountsMap map[uint]uint) json.RawMessage {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(params, &fields); err != nil {
		return params
	}
	raw, ok := fields["accountIds"]
	if !ok {
		return params
	}
	var ids []uint
	if err := json.Unmarshal(raw, &ids); err != nil {
		return params
	}
	remapped := make([]uint, 0, len(ids))
	for _, id := range ids {
		if newID, found := accountsMap[id]; found {
			remapped = append(remapped, newID)
		}
	}
	encodedIDs, err := json.Marshal(remapped)
	if err != nil {
		return params
	}
	fields["accountIds"] = encodedIDs
	out, err := json.Marshal(fields)
	if err != nil {
		return params
	}
	return out
}

// importCategoryPatterns restores the patterns of the categories that the backup has. It merges the rule groups of an older
// backup by their priority. It returns the patterns of all other categories, by the category ID in the backup.
func importCategoryPatterns(ctx context.Context, csvStore *csvimport.Store, items []categoryPatternsV1, incomeMap, expenseMap map[uint]uint) (map[uint][]csvimport.CategoryPattern, error) {
	slices.SortStableFunc(items, func(a, b categoryPatternsV1) int {
		return cmp.Or(cmp.Compare(a.Priority, b.Priority), cmp.Compare(a.ID, b.ID))
	})
	patterns, dropped := map[uint][]csvimport.CategoryPattern{}, map[uint][]csvimport.CategoryPattern{}
	for _, item := range items {
		target, id := patterns, cmp.Or(incomeMap[item.CategoryID], expenseMap[item.CategoryID])
		if id == 0 {
			target, id = dropped, item.CategoryID
		}
		for _, p := range item.Patterns {
			target[id] = append(target[id], csvimport.CategoryPattern(p))
		}
	}
	for _, id := range slices.Sorted(maps.Keys(patterns)) {
		if err := csvStore.SetCategoryPatterns(ctx, id, patterns[id]); err != nil {
			return nil, fmt.Errorf("failed to restore category patterns: %w", err)
		}
	}
	return dropped, nil
}

// stagedAttachment is an attachment of the backup whose file is written, but not yet in the database.
type stagedAttachment struct {
	id   uint // the ID in the backup
	file filestore.StoredFile
}

func stagedPaths(staged []stagedAttachment) []string {
	paths := make([]string, len(staged))
	for i, att := range staged {
		paths[i] = att.file.StoragePath
	}
	return paths
}

// stageAttachments writes the attachments of the backup as new files. It also returns the files written
// before an error, so that the caller can remove them. Without a file store there are no attachments. A file
// of another size than in the list is only logged: the export has already reported it.
func stageAttachments(fileStore *filestore.Store, files []*zip.File, attachments []attachmentV1, logger *slog.Logger) ([]stagedAttachment, error) {
	if fileStore == nil {
		return nil, nil
	}
	var staged []stagedAttachment
	now := time.Now()
	limit := max(maxAttachmentSize, fileStore.MaxSize())
	for _, att := range attachments {
		content, err := readEntry(files, att.ZipPath, limit)
		if err != nil {
			return staged, readError(fmt.Errorf("failed to read attachment %d from zip: %w", att.ID, err))
		}
		if size := int64(len(content)); size != att.FileSize {
			logger.Warn("an attachment in the backup does not have its original size",
				slog.String("component", "backup"),
				slog.Uint64("id", uint64(att.ID)),
				slog.String("name", att.OriginalName),
				slog.Int64("bytes", size),
				slog.Int64("expected_bytes", att.FileSize),
			)
		}
		file, err := fileStore.RestoreFile(now, content, att.OriginalName, att.MimeType)
		if err != nil {
			return staged, contentError(fmt.Errorf("failed to write attachment %d: %w", att.ID, err))
		}
		staged = append(staged, stagedAttachment{id: att.ID, file: file})
	}
	return staged, nil
}

// importAttachments creates the rows of the staged attachments and maps their IDs in the backup to the new ones.
func importAttachments(ctx context.Context, fileStore *filestore.Store, staged []stagedAttachment) (map[uint]uint, error) {
	attachmentsMap := map[uint]uint{}
	for _, att := range staged {
		newID, err := fileStore.AddRecord(ctx, att.file)
		if err != nil {
			return nil, fmt.Errorf("failed to create attachment %d: %w", att.id, err)
		}
		attachmentsMap[att.id] = newID
	}
	return attachmentsMap, nil
}

// removeOldFiles removes the attachment files from before the restore. A row of a deleted attachment stays
// in the database without its file, so a new file can have the same name: keep all new files.
func removeOldFiles(fileStore *filestore.Store, oldFiles, newFiles []string) error {
	oldFiles = slices.DeleteFunc(oldFiles, func(path string) bool { return slices.Contains(newFiles, path) })
	if len(oldFiles) == 0 {
		return nil
	}
	return fileStore.RemoveFiles(oldFiles)
}

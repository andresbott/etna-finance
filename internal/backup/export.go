// Package backup writes all data of etna to a zip file and restores it.
package backup

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"gorm.io/gorm"

	"github.com/andresbott/etna/internal/accounting"
	"github.com/andresbott/etna/internal/csvimport"
	"github.com/andresbott/etna/internal/filestore"
	"github.com/andresbott/etna/internal/marketdata"
	"github.com/andresbott/etna/internal/taskrunner"
	"github.com/andresbott/etna/internal/toolsdata"
)

const timeFormat = "2006-01-02_15-04-05"

func verifyZipPath(zipFile string) error {
	if !strings.HasSuffix(strings.ToLower(zipFile), ".zip") {
		return errors.New("invalid file extension: must be a .zip file")
	}

	dir := filepath.Dir(zipFile)
	if _, err := os.Stat(dir); os.IsNotExist(err) {
		return errors.New("directory does not exist: " + dir)
	}

	if _, err := os.Stat(zipFile); err == nil {
		return errors.New("file already exists: " + zipFile)
	} else if !os.IsNotExist(err) {
		return err
	}
	return nil
}

// ExportToFile writes a backup of all stores to zipFile. An *IncompleteError means that the zip exists, but some
// attachments are missing or damaged, or it cannot be restored. After any other error there is no zip. The export reads the
// database in one transaction, so the backup is not a mix of the states before and after a concurrent change.
// It waits while another backup or a restore runs.
func ExportToFile(ctx context.Context, stores Stores, zipFile string) error {
	release, err := acquire(ctx)
	if err != nil {
		return err
	}
	defer release()

	err = verifyZipPath(zipFile)
	if err != nil {
		return err
	}
	return export(ctx, stores, zipFile)
}

func export(ctx context.Context, stores Stores, fullPath string) error {
	if err := stores.validate(); err != nil {
		return err
	}

	var incomplete IncompleteError
	err := writeZipFile(fullPath, func(zw *zipWriter) error {
		return inTransaction(ctx, stores.DB, func(tx *gorm.DB) error {
			bound, err := stores.withTx(tx)
			if err != nil {
				return err
			}
			incomplete, err = writeBackup(ctx, zw, bound)
			return err
		})
	})
	if err != nil {
		return err
	}
	if len(incomplete.Missing) > 0 || len(incomplete.MissingShares) > 0 {
		incomplete.ZipFile = fullPath
		return &incomplete
	}
	return nil
}

// writeBackup writes all entries of the backup into the zip and returns what is missing, without the zip file.
func writeBackup(ctx context.Context, zw *zipWriter, stores Stores) (IncompleteError, error) {
	err := writeMeta(zw, time.Now())
	if err != nil {
		return IncompleteError{}, err
	}

	err = writeAccountProviders(ctx, zw, stores.Accounting)
	if err != nil {
		return IncompleteError{}, err
	}

	err = writeAccounts(ctx, zw, stores.Accounting)
	if err != nil {
		return IncompleteError{}, err
	}

	err = writeCategories(ctx, zw, stores.Accounting)
	if err != nil {
		return IncompleteError{}, err
	}

	txs, err := writeTransactions(ctx, zw, stores.Accounting)
	if err != nil {
		return IncompleteError{}, err
	}

	caseStudyAttachments, err := writeCaseStudies(ctx, zw, stores.ToolsData)
	if err != nil {
		return IncompleteError{}, err
	}
	attachments := append(transactionAttachments(txs), caseStudyAttachments...)

	missing, err := writeAttachments(ctx, zw, stores.Files, attachments)
	if err != nil {
		return IncompleteError{}, err
	}

	err = writePaperTrading(ctx, zw, stores.PaperTrading)
	if err != nil {
		return IncompleteError{}, err
	}

	err = writeInstruments(ctx, zw, stores.MarketData)
	if err != nil {
		return IncompleteError{}, err
	}

	splits, err := writeSplits(ctx, zw, stores.MarketData)
	if err != nil {
		return IncompleteError{}, err
	}

	err = writePriceHistory(ctx, zw, stores.MarketData)
	if err != nil {
		return IncompleteError{}, err
	}

	err = writeEPSHistory(ctx, zw, stores.MarketData)
	if err != nil {
		return IncompleteError{}, err
	}

	err = writeFXRates(ctx, zw, stores.MarketData)
	if err != nil {
		return IncompleteError{}, err
	}

	err = writeImportProfiles(ctx, zw, stores.CSVImport)
	if err != nil {
		return IncompleteError{}, err
	}

	err = writeCategoryPatterns(ctx, zw, stores.CSVImport)
	if err != nil {
		return IncompleteError{}, err
	}

	err = writeSchedules(ctx, zw, stores.Schedules)
	if err != nil {
		return IncompleteError{}, err
	}

	err = writeSettings(ctx, zw, stores.Settings)
	if err != nil {
		return IncompleteError{}, err
	}

	_, missingShares := orderTransactions(txs, splitTable(splits))
	return IncompleteError{Missing: missing, MissingShares: missingShares}, nil
}

func writeSchedules(ctx context.Context, zw *zipWriter, schStore *taskrunner.ScheduleStore) error {
	if schStore == nil {
		return zw.writeJSONFile(schedulesFile, []scheduleV1{})
	}
	schedules, err := schStore.List(ctx)
	if err != nil {
		return err
	}
	jsonData := make([]scheduleV1, len(schedules))
	for i, sch := range schedules {
		jsonData[i] = scheduleV1{
			TaskName:       sch.TaskName,
			CronExpression: sch.CronExpression,
			Enabled:        sch.Enabled,
		}
	}
	return zw.writeJSONFile(schedulesFile, jsonData)
}

func writeMeta(zw *zipWriter, timestamp time.Time) error {
	meta := metaInfoV1{
		Version: SchemaV1,
		Date:    timestamp.Format(timeFormat),
	}
	return zw.writeJSONFile(metaInfoFile, meta)
}

func writeAccountProviders(ctx context.Context, zw *zipWriter, store *accounting.Store) error {
	providers, err := store.ListAccountsProvider(ctx, false)
	if err != nil {
		return err
	}
	jsonData := make([]accountProviderV1, len(providers))
	for i, provider := range providers {
		jsonData[i] = accountProviderV1{
			ID:          provider.ID,
			Name:        provider.Name,
			Description: provider.Description,
			Icon:        provider.Icon,
		}
	}
	return zw.writeJSONFile(accountProviderFile, jsonData)
}

func writeAccounts(ctx context.Context, zw *zipWriter, store *accounting.Store) error {
	accounts, err := store.ListAccounts(ctx)
	if err != nil {
		return err
	}
	jsonData := make([]accountV1, len(accounts))
	for i, acc := range accounts {
		jsonData[i] = accountV1{
			ID:                acc.ID,
			AccountProviderID: acc.AccountProviderID,
			Name:              acc.Name,
			Description:       acc.Description,
			Icon:              acc.Icon,
			Notes:             acc.Notes,
			Currency:          acc.Currency.String(),
			Type:              acc.Type.String(),
			ImportProfileID:   acc.ImportProfileID,
			Favorite:          acc.Favorite,
		}
	}
	return zw.writeJSONFile(accountsFile, jsonData)
}

func writeCategories(ctx context.Context, zw *zipWriter, store *accounting.Store) error {
	incomes, err := store.ListDescendantCategories(ctx, 0, -1, accounting.IncomeCategory)
	if err != nil {
		return err
	}
	jsonData := make([]categoryV1, len(incomes))
	for i, income := range incomes {
		jsonData[i] = categoryV1{
			ID:          income.ID,
			ParentID:    income.ParentID,
			Name:        income.Name,
			Description: income.Description,
			Icon:        income.Icon,
		}
	}
	if err := zw.writeJSONFile(incomeCategoriesFile, jsonData); err != nil {
		return err
	}

	expenses, err := store.ListDescendantCategories(ctx, 0, -1, accounting.ExpenseCategory)
	if err != nil {
		return err
	}
	jsonData = make([]categoryV1, len(expenses))
	for i, exp := range expenses {
		jsonData[i] = categoryV1{
			ID:          exp.ID,
			ParentID:    exp.ParentID,
			Name:        exp.Name,
			Description: exp.Description,
			Icon:        exp.Icon,
		}
	}
	return zw.writeJSONFile(expenseCategoriesFile, jsonData)
}

func dataFuture() time.Time {
	// Parse the string based on the provided layout
	parsedTime, err := time.Parse("2006-01-02", "3000-01-01")
	if err != nil {
		panic(fmt.Errorf("unable to parse time: %w", err))
	}
	return parsedTime
}

var entriesLimit = 100

// lacksAccount reports whether a transaction has lost an account it needs. The export skips such a
// transaction, because a restore cannot create it.
func lacksAccount(tx accounting.Transaction) bool {
	switch item := tx.(type) {
	case accounting.Transfer:
		return item.OriginAccountID == 0 || item.TargetAccountID == 0
	case accounting.Income:
		return item.AccountID == 0
	case accounting.Expense:
		return item.AccountID == 0
	default:
		return false
	}
}

// txToV1 returns the backup format of a transaction. An unknown type is an error: to leave the
// transaction out would lose it without a message.
func txToV1(tx accounting.Transaction) (TransactionV1, error) {
	switch item := tx.(type) {
	case accounting.Transfer:
		return TransactionV1{
			ID: item.ID, Description: item.Description, Notes: item.Notes,
			OriginAmount: item.OriginAmount, OriginAccountID: item.OriginAccountID,
			TargetAmount: item.TargetAmount, TargetAccountID: item.TargetAccountID,
			Date: item.Date, Type: txTypeTransfer, AttachmentID: item.AttachmentID,
		}, nil
	case accounting.Income:
		return TransactionV1{
			ID: item.ID, Description: item.Description, Notes: item.Notes,
			Amount: item.Amount, AccountID: item.AccountID, CategoryID: item.CategoryID,
			Date: item.Date, Type: txTypeIncome, AttachmentID: item.AttachmentID,
		}, nil
	case accounting.Expense:
		return TransactionV1{
			ID: item.ID, Description: item.Description, Notes: item.Notes,
			Amount: item.Amount, AccountID: item.AccountID, CategoryID: item.CategoryID,
			Date: item.Date, Type: txTypeExpense, AttachmentID: item.AttachmentID,
		}, nil
	case accounting.StockBuy:
		return TransactionV1{
			ID: item.ID, Description: item.Description, Notes: item.Notes,
			InstrumentID: item.InstrumentID, Quantity: item.Quantity,
			TotalAmount: item.TotalAmount, StockAmount: item.StockAmount,
			InvestmentAccountID: item.InvestmentAccountID, CashAccountID: item.CashAccountID,
			Date: item.Date, Type: txTypeStockBuy, AttachmentID: item.AttachmentID,
		}, nil
	case accounting.StockSell:
		return TransactionV1{
			ID: item.ID, Description: item.Description, Notes: item.Notes,
			InstrumentID: item.InstrumentID, Quantity: item.Quantity,
			PricePerShare: item.PricePerShare, TotalAmount: item.TotalAmount, Fees: item.Fees,
			InvestmentAccountID: item.InvestmentAccountID, CashAccountID: item.CashAccountID,
			Date: item.Date, Type: txTypeStockSell, AttachmentID: item.AttachmentID,
		}, nil
	case accounting.StockGrant:
		return TransactionV1{
			ID: item.ID, Description: item.Description, Notes: item.Notes,
			AccountID: item.AccountID, InstrumentID: item.InstrumentID,
			Quantity: item.Quantity, FairMarketValue: item.FairMarketValue,
			Date: item.Date, Type: txTypeStockGrant, AttachmentID: item.AttachmentID,
		}, nil
	case accounting.StockTransfer:
		return TransactionV1{
			ID: item.ID, Description: item.Description, Notes: item.Notes,
			SourceAccountID: item.SourceAccountID, TargetAccountID: item.TargetAccountID,
			InstrumentID: item.InstrumentID, Quantity: item.Quantity,
			Date: item.Date, Type: txTypeStockTransfer, AttachmentID: item.AttachmentID,
		}, nil
	case accounting.StockVest:
		return TransactionV1{
			ID: item.ID, Description: item.Description, Notes: item.Notes,
			SourceAccountID: item.SourceAccountID, TargetAccountID: item.TargetAccountID,
			InstrumentID: item.InstrumentID, Quantity: item.Quantity,
			VestingPrice: item.VestingPrice, CategoryID: item.CategoryID,
			Date: item.Date, Type: txTypeStockVest, AttachmentID: item.AttachmentID,
		}, nil
	case accounting.StockForfeit:
		return TransactionV1{
			ID: item.ID, Description: item.Description, Notes: item.Notes,
			AccountID: item.AccountID, InstrumentID: item.InstrumentID, Quantity: item.Quantity,
			Date: item.Date, Type: txTypeStockForfeit, AttachmentID: item.AttachmentID,
		}, nil
	case accounting.BalanceStatus:
		return TransactionV1{
			ID: item.ID, Description: item.Description, Notes: item.Notes,
			Amount: item.Amount, AccountID: item.AccountID,
			Date: item.Date, Type: txTypeBalanceStatus, AttachmentID: item.AttachmentID,
		}, nil
	case accounting.Revaluation:
		return TransactionV1{
			ID: item.ID, Description: item.Description, Notes: item.Notes,
			Amount: item.Amount, Balance: item.Balance, AccountID: item.AccountID,
			Date: item.Date, Type: txTypeRevaluation, AttachmentID: item.AttachmentID,
		}, nil
	case accounting.EmptyTransaction:
		return TransactionV1{}, fmt.Errorf("transaction %d has the unknown type %d", item.ID, item.Type)
	default:
		return TransactionV1{}, fmt.Errorf("unknown transaction type %T", tx)
	}
}

func writeTransactions(ctx context.Context, zw *zipWriter, store *accounting.Store) ([]TransactionV1, error) {
	jsonData := []TransactionV1{}
	// No filter on the types: it would hide a transaction of an unknown type
	opts := accounting.ListOpts{
		EndDate: dataFuture(),
		Limit:   entriesLimit,
		Page:    1,
	}

	for {
		transactions, _, err := store.ListTransactions(ctx, opts)
		if err != nil {
			return nil, fmt.Errorf("failed to list transactions (page %d): %w", opts.Page, err)
		}

		if len(transactions) == 0 {
			break
		}

		for _, tx := range transactions {
			if lacksAccount(tx) {
				continue
			}
			v1, err := txToV1(tx)
			if err != nil {
				return nil, err
			}
			jsonData = append(jsonData, v1)
		}
		opts.Page++

		if len(transactions) < opts.Limit {
			break
		}
	}
	if err := addShareSources(ctx, store, jsonData); err != nil {
		return nil, err
	}
	return jsonData, zw.writeJSONFile(transactionsFile, jsonData)
}

func transactionAttachments(txs []TransactionV1) []attachmentRef {
	var attachments []attachmentRef
	for _, tx := range txs {
		if tx.AttachmentID != nil {
			attachments = append(attachments, attachmentRef{
				id:    *tx.AttachmentID,
				entry: fmt.Sprintf("transaction %d (%s, %q)", tx.ID, tx.Date.Format(time.DateOnly), tx.Description),
			})
		}
	}
	return attachments
}

func writeInstruments(ctx context.Context, zw *zipWriter, mdStore *marketdata.Store) error {
	instruments, err := mdStore.ListInstruments(ctx)
	if err != nil {
		return err
	}
	jsonData := make([]instrumentV1, len(instruments))
	for i, inst := range instruments {
		jsonData[i] = instrumentV1{
			ID:                   inst.ID,
			InstrumentProviderID: inst.InstrumentProviderID,
			Symbol:               inst.Symbol,
			Name:                 inst.Name,
			Currency:             inst.Currency.String(),
			Notes:                inst.Notes,
			Type:                 inst.Type,
			Exchange:             inst.Exchange,
		}
	}
	return zw.writeJSONFile(instrumentsFile, jsonData)
}

// writeSplits writes all splits, deleted ones included, and returns them.
func writeSplits(ctx context.Context, zw *zipWriter, mdStore *marketdata.Store) ([]splitV1, error) {
	splits, err := mdStore.ListAllSplits(ctx)
	if err != nil {
		return nil, err
	}
	jsonData := make([]splitV1, len(splits))
	for i, sp := range splits {
		jsonData[i] = splitV1{
			InstrumentID: sp.InstrumentID,
			Date:         sp.Date.UTC().Format(time.DateOnly),
			From:         sp.From,
			To:           sp.To,
			Source:       string(sp.Source),
			Deleted:      sp.Deleted,
		}
	}
	return jsonData, zw.writeJSONFile(splitsFile, jsonData)
}

func writePriceHistory(ctx context.Context, zw *zipWriter, mdStore *marketdata.Store) error {
	symbols, err := mdStore.ListPriceSymbols(ctx)
	if err != nil {
		return err
	}
	var jsonData []priceRecordV1
	for _, symbol := range symbols {
		records, err := mdStore.PriceHistory(ctx, symbol, time.Time{}, time.Time{})
		if err != nil {
			return fmt.Errorf("failed to get price history for %s: %w", symbol, err)
		}
		for _, rec := range records {
			jsonData = append(jsonData, priceRecordV1{
				Symbol: rec.Symbol,
				Time:   rec.Time,
				Open:   rec.Open,
				High:   rec.High,
				Low:    rec.Low,
				Close:  rec.Close,
				Volume: rec.Volume,
			})
		}
	}
	if jsonData == nil {
		jsonData = []priceRecordV1{}
	}
	return zw.writeJSONFile(priceHistoryFile, jsonData)
}

func writeFXRates(ctx context.Context, zw *zipWriter, mdStore *marketdata.Store) error {
	pairs, err := mdStore.ListFXPairsDetailed(ctx)
	if err != nil {
		return err
	}
	var jsonData []fxRateRecordV1
	for _, pair := range pairs {
		records, err := mdStore.RateHistory(ctx, pair.Main, pair.Secondary, time.Time{}, time.Time{})
		if err != nil {
			return fmt.Errorf("failed to get FX history for %s/%s: %w", pair.Main, pair.Secondary, err)
		}
		for _, rec := range records {
			jsonData = append(jsonData, fxRateRecordV1{
				Main:      rec.Main,
				Secondary: rec.Secondary,
				Time:      rec.Time,
				Rate:      rec.Rate,
			})
		}
	}
	if jsonData == nil {
		jsonData = []fxRateRecordV1{}
	}
	return zw.writeJSONFile(fxRatesFile, jsonData)
}

func writeImportProfiles(ctx context.Context, zw *zipWriter, csvStore *csvimport.Store) error {
	profiles, err := csvStore.ListProfiles(ctx)
	if err != nil {
		return err
	}
	jsonData := make([]importProfileV1, len(profiles))
	for i, p := range profiles {
		jsonData[i] = importProfileV1{
			ID:                p.ID,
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
	}
	return zw.writeJSONFile(importProfilesFile, jsonData)
}

func writeCategoryPatterns(ctx context.Context, zw *zipWriter, csvStore *csvimport.Store) error {
	patterns, err := csvStore.ListCategoryPatterns(ctx)
	if err != nil {
		return err
	}
	jsonData := make([]categoryPatternsV1, 0, len(patterns))
	for _, id := range slices.Sorted(maps.Keys(patterns)) {
		item := categoryPatternsV1{CategoryID: id}
		for _, p := range patterns[id] {
			item.Patterns = append(item.Patterns, categoryPatternV1(p))
		}
		jsonData = append(jsonData, item)
	}
	return zw.writeJSONFile(categoryRulesFile, jsonData)
}

// writeCaseStudies writes the case studies file and returns the attachments of
// the case studies so their binaries get exported too.
func writeCaseStudies(ctx context.Context, zw *zipWriter, tdStore *toolsdata.Store) ([]attachmentRef, error) {
	if tdStore == nil {
		return nil, zw.writeJSONFile(caseStudiesFile, []caseStudyV1{})
	}
	studies, err := tdStore.ListAll(ctx)
	if err != nil {
		return nil, err
	}
	jsonData := make([]caseStudyV1, len(studies))
	var attachments []attachmentRef
	for i, cs := range studies {
		jsonData[i] = caseStudyV1{
			ID:                   cs.ID,
			ToolType:             cs.ToolType,
			Name:                 cs.Name,
			Description:          cs.Description,
			ExpectedAnnualReturn: cs.ExpectedAnnualReturn,
			Params:               cs.Params,
			AttachmentID:         cs.AttachmentID,
		}
		if cs.AttachmentID != nil {
			attachments = append(attachments, attachmentRef{
				id:    *cs.AttachmentID,
				entry: fmt.Sprintf("case study %d (%s, %q)", cs.ID, cs.ToolType, cs.Name),
			})
		}
	}
	return attachments, zw.writeJSONFile(caseStudiesFile, jsonData)
}

// attachmentRef is an attachment to export and the entry it belongs to.
type attachmentRef struct {
	id    uint
	entry string // names the transaction or case study in messages
}

// writeAttachments writes the files of the attachments and their list. It returns the attachments that are
// missing or have the wrong size, once for each entry that has them.
func writeAttachments(ctx context.Context, zw *zipWriter, fileStore *filestore.Store, refs []attachmentRef) ([]MissingAttachment, error) {
	manifest := []attachmentV1{}
	var missing []MissingAttachment
	results := map[uint]*MissingAttachment{} // nil for a complete attachment
	for _, ref := range refs {
		lost, done := results[ref.id]
		if !done {
			var item *attachmentV1
			var err error
			item, lost, err = writeAttachment(ctx, zw, fileStore, ref.id)
			if err != nil {
				return nil, fmt.Errorf("failed to write attachment %d: %w", ref.id, err)
			}
			if item != nil {
				manifest = append(manifest, *item)
			}
			results[ref.id] = lost
		}
		if lost != nil {
			m := *lost
			m.Entry = ref.entry
			missing = append(missing, m)
		}
	}
	return missing, zw.writeJSONFile(attachmentsFile, manifest)
}

// writeAttachment writes the file of one attachment and returns its list item, or nil when the record or the
// file cannot be read. In that case, and for a file that does not have the stored size, it also returns a
// MissingAttachment without an Entry. It returns an error when the database or the zip fails.
func writeAttachment(ctx context.Context, zw *zipWriter, fileStore *filestore.Store, id uint) (*attachmentV1, *MissingAttachment, error) {
	if fileStore == nil {
		return nil, &MissingAttachment{ID: id, Reason: errors.New("attachments are not configured")}, nil
	}
	att, err := fileStore.Get(ctx, id)
	if errors.Is(err, filestore.ErrNotFound) {
		return nil, &MissingAttachment{ID: id, Reason: err}, nil
	}
	if err != nil {
		return nil, nil, err
	}

	filePath, err := fileStore.GetFilePath(ctx, id)
	if errors.Is(err, filestore.ErrPathTraversal) {
		return nil, &MissingAttachment{ID: id, OriginalName: att.OriginalName, Reason: err}, nil
	}
	if err != nil {
		return nil, nil, err
	}
	content, err := os.ReadFile(filePath) //nolint:gosec // path from trusted filestore
	if err != nil {
		return nil, &MissingAttachment{ID: id, OriginalName: att.OriginalName, Reason: err}, nil //nolint:nilerr // the caller gets the error in MissingAttachment.Reason: a file that cannot be read does not stop the backup
	}

	zipPath := fmt.Sprintf("%s%d%s", attachmentsDir, att.ID, attachmentMimeToExt(att.MimeType))
	if err := zw.writeBinaryFile(zipPath, content); err != nil {
		return nil, nil, err
	}
	var damaged *MissingAttachment
	if size := int64(len(content)); size != att.FileSize {
		damaged = &MissingAttachment{
			ID: id, OriginalName: att.OriginalName,
			Reason: fmt.Errorf("the file has %d bytes instead of %d, and the backup contains it like this", size, att.FileSize),
		}
	}
	return &attachmentV1{
		ID:           att.ID,
		OriginalName: att.OriginalName,
		MimeType:     att.MimeType,
		FileSize:     att.FileSize,
		ZipPath:      zipPath,
	}, damaged, nil
}

func attachmentMimeToExt(mime string) string {
	switch mime {
	case "image/jpeg":
		return ".jpg"
	case "image/png":
		return ".png"
	case "image/webp":
		return ".webp"
	case "application/pdf":
		return ".pdf"
	default:
		return ".bin"
	}
}

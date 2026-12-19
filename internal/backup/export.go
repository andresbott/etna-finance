package backup

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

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

func ExportToFile(ctx context.Context, store *accounting.Store, mdStore *marketdata.Store, csvStore *csvimport.Store, fileStore *filestore.Store, tdStore *toolsdata.Store, schStore *taskrunner.ScheduleStore, zipFile string) error {
	err := verifyZipPath(zipFile)
	if err != nil {
		return err
	}
	return export(ctx, store, mdStore, csvStore, fileStore, tdStore, schStore, zipFile)
}

func export(ctx context.Context, store *accounting.Store, mdStore *marketdata.Store, csvStore *csvimport.Store, fileStore *filestore.Store, tdStore *toolsdata.Store, schStore *taskrunner.ScheduleStore, fullPath string) error {
	if store == nil {
		return errors.New("finance store was not initialized")
	}

	return writeZipFile(fullPath, func(zw *zipWriter) error {
		return writeBackup(ctx, zw, store, mdStore, csvStore, fileStore, tdStore, schStore)
	})
}

// writeBackup writes all entries of the backup into the zip.
func writeBackup(ctx context.Context, zw *zipWriter, store *accounting.Store, mdStore *marketdata.Store, csvStore *csvimport.Store, fileStore *filestore.Store, tdStore *toolsdata.Store, schStore *taskrunner.ScheduleStore) error {
	err := writeMeta(zw, time.Now())
	if err != nil {
		return err
	}

	err = writeAccountProviders(ctx, zw, store)
	if err != nil {
		return err
	}

	err = writeAccounts(ctx, zw, store)
	if err != nil {
		return err
	}

	err = writeCategories(ctx, zw, store)
	if err != nil {
		return err
	}

	attachmentIDs, err := writeTransactions(ctx, zw, store)
	if err != nil {
		return err
	}

	caseStudyAttIDs, err := writeCaseStudies(ctx, zw, tdStore)
	if err != nil {
		return err
	}
	attachmentIDs = append(attachmentIDs, caseStudyAttIDs...)

	err = writeAttachments(ctx, zw, fileStore, attachmentIDs)
	if err != nil {
		return err
	}

	err = writeInstruments(ctx, zw, mdStore)
	if err != nil {
		return err
	}

	err = writePriceHistory(ctx, zw, mdStore)
	if err != nil {
		return err
	}

	err = writeFXRates(ctx, zw, mdStore)
	if err != nil {
		return err
	}

	err = writeImportProfiles(ctx, zw, csvStore)
	if err != nil {
		return err
	}

	err = writeCategoryRules(ctx, zw, csvStore)
	if err != nil {
		return err
	}

	err = writeSchedules(ctx, zw, schStore)
	if err != nil {
		return err
	}

	return nil
}

func writeSchedules(ctx context.Context, zw *zipWriter, schStore *taskrunner.ScheduleStore) error {
	if schStore == nil {
		return zw.writeJsonFile(schedulesFile, []scheduleV1{})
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
	return zw.writeJsonFile(schedulesFile, jsonData)
}

func writeMeta(zw *zipWriter, timestamp time.Time) error {
	meta := metaInfoV1{
		Version: SchemaV1,
		Date:    timestamp.Format(timeFormat),
	}
	return zw.writeJsonFile(metaInfoFile, meta)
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
	return zw.writeJsonFile(accountProviderFile, jsonData)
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
	return zw.writeJsonFile(accountsFile, jsonData)
}

func writeCategories(ctx context.Context, zw *zipWriter, store *accounting.Store) error {
	incomes, err := store.ListDescendantCategories(ctx, 0, -1, accounting.IncomeCategory)
	if err != nil {
		return err
	}
	jsonData := make([]categoryV1, len(incomes))
	for i, income := range incomes {
		jsonData[i] = categoryV1{
			ID:          income.Id,
			ParentId:    income.ParentId,
			Name:        income.Name,
			Description: income.Description,
			Icon:        income.Icon,
		}
	}
	if err := zw.writeJsonFile(incomeCategoriesFile, jsonData); err != nil {
		return err
	}

	expenses, err := store.ListDescendantCategories(ctx, 0, -1, accounting.ExpenseCategory)
	if err != nil {
		return err
	}
	jsonData = make([]categoryV1, len(expenses))
	for i, exp := range expenses {
		jsonData[i] = categoryV1{
			ID:          exp.Id,
			ParentId:    exp.ParentId,
			Name:        exp.Name,
			Description: exp.Description,
			Icon:        exp.Icon,
		}
	}
	return zw.writeJsonFile(expenseCategoriesFile, jsonData)
}

func dataFuture() time.Time {
	// Parse the string based on the provided layout
	parsedTime, err := time.Parse("2006-01-02", "3000-01-01")
	if err != nil {
		panic(fmt.Errorf("unable to parse time: %v", err))
	}
	return parsedTime
}

var entriesLimit = 100

func txToV1(tx accounting.Transaction) (TransactionV1, bool) {
	switch item := tx.(type) {
	case accounting.Transfer:
		if item.OriginAccountID == 0 || item.TargetAccountID == 0 {
			return TransactionV1{}, false
		}
		return TransactionV1{
			Id: item.Id, Description: item.Description, Notes: item.Notes,
			OriginAmount: item.OriginAmount, OriginAccountID: item.OriginAccountID,
			TargetAmount: item.TargetAmount, TargetAccountID: item.TargetAccountID,
			Date: item.Date, Type: txTypeTransfer, AttachmentID: item.AttachmentID,
		}, true
	case accounting.Income:
		if item.AccountID == 0 {
			return TransactionV1{}, false
		}
		return TransactionV1{
			Id: item.Id, Description: item.Description, Notes: item.Notes,
			Amount: item.Amount, AccountID: item.AccountID, CategoryID: item.CategoryID,
			Date: item.Date, Type: txTypeIncome, AttachmentID: item.AttachmentID,
		}, true
	case accounting.Expense:
		if item.AccountID == 0 {
			return TransactionV1{}, false
		}
		return TransactionV1{
			Id: item.Id, Description: item.Description, Notes: item.Notes,
			Amount: item.Amount, AccountID: item.AccountID, CategoryID: item.CategoryID,
			Date: item.Date, Type: txTypeExpense, AttachmentID: item.AttachmentID,
		}, true
	case accounting.StockBuy:
		return TransactionV1{
			Id: item.Id, Description: item.Description, Notes: item.Notes,
			InstrumentID: item.InstrumentID, Quantity: item.Quantity,
			TotalAmount: item.TotalAmount, StockAmount: item.StockAmount,
			InvestmentAccountID: item.InvestmentAccountID, CashAccountID: item.CashAccountID,
			Date: item.Date, Type: txTypeStockBuy, AttachmentID: item.AttachmentID,
		}, true
	case accounting.StockSell:
		return TransactionV1{
			Id: item.Id, Description: item.Description, Notes: item.Notes,
			InstrumentID: item.InstrumentID, Quantity: item.Quantity,
			PricePerShare: item.PricePerShare, TotalAmount: item.TotalAmount, Fees: item.Fees,
			InvestmentAccountID: item.InvestmentAccountID, CashAccountID: item.CashAccountID,
			Date: item.Date, Type: txTypeStockSell, AttachmentID: item.AttachmentID,
		}, true
	case accounting.StockGrant:
		return TransactionV1{
			Id: item.Id, Description: item.Description, Notes: item.Notes,
			AccountID: item.AccountID, InstrumentID: item.InstrumentID,
			Quantity: item.Quantity, FairMarketValue: item.FairMarketValue,
			Date: item.Date, Type: txTypeStockGrant, AttachmentID: item.AttachmentID,
		}, true
	case accounting.StockTransfer:
		return TransactionV1{
			Id: item.Id, Description: item.Description, Notes: item.Notes,
			SourceAccountID: item.SourceAccountID, TargetAccountID: item.TargetAccountID,
			InstrumentID: item.InstrumentID, Quantity: item.Quantity,
			Date: item.Date, Type: txTypeStockTransfer, AttachmentID: item.AttachmentID,
		}, true
	case accounting.StockVest:
		return TransactionV1{
			Id: item.Id, Description: item.Description, Notes: item.Notes,
			SourceAccountID: item.SourceAccountID, TargetAccountID: item.TargetAccountID,
			InstrumentID: item.InstrumentID, Quantity: item.Quantity,
			VestingPrice: item.VestingPrice, CategoryID: item.CategoryID,
			Date: item.Date, Type: txTypeStockVest, AttachmentID: item.AttachmentID,
		}, true
	case accounting.StockForfeit:
		return TransactionV1{
			Id: item.Id, Description: item.Description, Notes: item.Notes,
			AccountID: item.AccountID, InstrumentID: item.InstrumentID, Quantity: item.Quantity,
			Date: item.Date, Type: txTypeStockForfeit, AttachmentID: item.AttachmentID,
		}, true
	case accounting.BalanceStatus:
		return TransactionV1{
			Id: item.Id, Description: item.Description, Notes: item.Notes,
			Amount: item.Amount, AccountID: item.AccountID,
			Date: item.Date, Type: txTypeBalanceStatus, AttachmentID: item.AttachmentID,
		}, true
	case accounting.Revaluation:
		return TransactionV1{
			Id: item.Id, Description: item.Description, Notes: item.Notes,
			Amount: item.Amount, Balance: item.Balance, AccountID: item.AccountID,
			Date: item.Date, Type: txTypeRevaluation, AttachmentID: item.AttachmentID,
		}, true
	default:
		return TransactionV1{}, false
	}
}

func writeTransactions(ctx context.Context, zw *zipWriter, store *accounting.Store) ([]uint, error) {
	jsonData := []TransactionV1{}
	opts := accounting.ListOpts{
		EndDate: dataFuture(),
		Types: []accounting.TxType{
			accounting.ExpenseTransaction,
			accounting.IncomeTransaction,
			accounting.TransferTransaction,
			accounting.StockBuyTransaction,
			accounting.StockSellTransaction,
			accounting.StockGrantTransaction,
			accounting.StockTransferTransaction,
			accounting.StockVestTransaction,
			accounting.StockForfeitTransaction,
			accounting.BalanceStatusTransaction,
			accounting.RevaluationTransaction,
		},
		Limit: entriesLimit,
		Page:  1,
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
			if v1, ok := txToV1(tx); ok {
				jsonData = append(jsonData, v1)
			}
		}
		opts.Page++

		if len(transactions) < opts.Limit {
			break
		}
	}
	seen := map[uint]bool{}
	var attachmentIDs []uint
	for _, tx := range jsonData {
		if tx.AttachmentID != nil && !seen[*tx.AttachmentID] {
			seen[*tx.AttachmentID] = true
			attachmentIDs = append(attachmentIDs, *tx.AttachmentID)
		}
	}

	if err := zw.writeJsonFile(transactionsFile, jsonData); err != nil {
		return nil, err
	}
	return attachmentIDs, nil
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
		}
	}
	return zw.writeJsonFile(instrumentsFile, jsonData)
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
	return zw.writeJsonFile(priceHistoryFile, jsonData)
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
	return zw.writeJsonFile(fxRatesFile, jsonData)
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
	return zw.writeJsonFile(importProfilesFile, jsonData)
}

func writeCategoryRules(ctx context.Context, zw *zipWriter, csvStore *csvimport.Store) error {
	groups, err := csvStore.ListCategoryRuleGroups(ctx)
	if err != nil {
		return err
	}
	jsonData := make([]categoryRuleGroupV1, len(groups))
	for i, g := range groups {
		patterns := make([]categoryRulePatternV1, len(g.Patterns))
		for j, p := range g.Patterns {
			patterns[j] = categoryRulePatternV1{
				ID:      p.ID,
				Pattern: p.Pattern,
				IsRegex: p.IsRegex,
			}
		}
		jsonData[i] = categoryRuleGroupV1{
			ID:         g.ID,
			Name:       g.Name,
			CategoryID: g.CategoryID,
			Priority:   g.Priority,
			Patterns:   patterns,
		}
	}
	return zw.writeJsonFile(categoryRulesFile, jsonData)
}

// writeCaseStudies writes the case studies file and returns the IDs of any
// attachments referenced by case studies so their binaries get exported too.
func writeCaseStudies(ctx context.Context, zw *zipWriter, tdStore *toolsdata.Store) ([]uint, error) {
	if tdStore == nil {
		return nil, zw.writeJsonFile(caseStudiesFile, []caseStudyV1{})
	}
	studies, err := tdStore.ListAll(ctx)
	if err != nil {
		return nil, err
	}
	jsonData := make([]caseStudyV1, len(studies))
	var attachmentIDs []uint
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
			attachmentIDs = append(attachmentIDs, *cs.AttachmentID)
		}
	}
	return attachmentIDs, zw.writeJsonFile(caseStudiesFile, jsonData)
}

func writeAttachments(ctx context.Context, zw *zipWriter, fileStore *filestore.Store, attachmentIDs []uint) error {
	if fileStore == nil || len(attachmentIDs) == 0 {
		return zw.writeJsonFile(attachmentsFile, []attachmentV1{})
	}

	var manifest []attachmentV1
	for _, id := range attachmentIDs {
		att, err := fileStore.Get(ctx, id)
		if err != nil {
			continue // skip missing attachments
		}

		filePath, err := fileStore.GetFilePath(ctx, id)
		if err != nil {
			continue
		}

		content, err := os.ReadFile(filePath) //nolint:gosec // path from trusted filestore
		if err != nil {
			continue
		}

		ext := attachmentMimeToExt(att.MimeType)
		zipPath := fmt.Sprintf("%s%d%s", attachmentsDir, att.Id, ext)

		if err := zw.writeBinaryFile(zipPath, content); err != nil {
			return fmt.Errorf("failed to write attachment %d: %w", id, err)
		}

		manifest = append(manifest, attachmentV1{
			ID:           att.Id,
			OriginalName: att.OriginalName,
			MimeType:     att.MimeType,
			FileSize:     att.FileSize,
			ZipPath:      zipPath,
		})
	}

	if manifest == nil {
		manifest = []attachmentV1{}
	}
	return zw.writeJsonFile(attachmentsFile, manifest)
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

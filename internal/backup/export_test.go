package backup

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/glebarez/sqlite"
	"github.com/google/go-cmp/cmp"
	"github.com/google/go-cmp/cmp/cmpopts"
	"golang.org/x/text/currency"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"github.com/andresbott/etna/internal/accounting"
	"github.com/andresbott/etna/internal/csvimport"
	"github.com/andresbott/etna/internal/filestore"
	"github.com/andresbott/etna/internal/marketdata"
	"github.com/andresbott/etna/internal/toolsdata"
)

func TestExport(t *testing.T) {
	db, err := gorm.Open(sqlite.Open("file:exportDb?mode=memory&cache=shared"), &gorm.Config{
		Logger: logger.Discard,
	})
	if err != nil {
		t.Fatalf("unable to connect to sqlite: %v", err)
	}
	mdStore, err := marketdata.NewStore(db)
	if err != nil {
		t.Fatalf("unable to create marketdata store: %v", err)
	}
	store, err := accounting.NewStore(db, testMarketData(mdStore))
	if err != nil {
		t.Fatalf("unable to connect to finance: %v", err)
	}
	csvStore, err := csvimport.NewStore(db)
	if err != nil {
		t.Fatalf("unable to create csvimport store: %v", err)
	}
	tdStore, err := toolsdata.NewStore(db)
	if err != nil {
		t.Fatalf("unable to create toolsdata store: %v", err)
	}
	fileStore, err := filestore.New(db, filepath.Join(t.TempDir(), "attachments"), 10*1024*1024)
	if err != nil {
		t.Fatalf("unable to create filestore: %v", err)
	}
	sampleData(t, store, mdStore, csvStore, fileStore, tdStore)

	// set tx list size to 2 to force pagination
	defer func(limit int) { entriesLimit = limit }(entriesLimit)
	entriesLimit = 2

	tmpdir := t.TempDir()
	target := filepath.Join(tmpdir, "backup.zip")
	err = export(t.Context(), Stores{DB: db, Accounting: store, MarketData: mdStore, AccountingMarketData: testMarketData, CSVImport: csvStore, Files: fileStore, ToolsData: tdStore}, target)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// To update the sample data, copy the target file with copyFile here.

	// read back data written into the zip
	got, err := readFromZip(target)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	want := backupPayload{
		Meta: metaInfoV1{
			Version: SchemaV1,
		},
		Providers: []accountProviderV1{
			{ID: 1, Name: "p1", Description: "d1", Icon: "bank"},
			{ID: 2, Name: "p2", Description: "d2"},
		},
		Accounts: []accountV1{
			{ID: 1, AccountProviderID: 1, Name: "acc1", Description: "dacc1", Icon: "wallet", Currency: "EUR", Type: "Cash"},
			{ID: 2, AccountProviderID: 1, Name: "acc2", Description: "dacc2", Currency: "USD", Type: "Checkin"},
			{ID: 3, AccountProviderID: 1, Name: "acc3", Description: "dacc3", Currency: "CHF", Type: "Savings"},
			{ID: 4, AccountProviderID: 2, Name: "acc4", Description: "dacc4", Currency: "EUR", Type: "Checkin"},
			{ID: 5, AccountProviderID: 1, Name: "invest1", Description: "dinvest1", Currency: "USD", Type: "Investment"},
			{ID: 6, AccountProviderID: 1, Name: "rsu1", Description: "drsu1", Currency: "USD", Type: "RestrictedStock"},
		},
		IncomeCategories: []categoryV1{
			{ID: 1, ParentID: 0, Name: "in1", Description: "din1", Icon: "income-icon"},
			{ID: 2, ParentID: 1, Name: "in2", Description: "din2"},
			{ID: 4, ParentID: 0, Name: "in3", Description: "din3"},
		},
		ExpenseCategories: []categoryV1{
			{ID: 3, ParentID: 0, Name: "ex1", Description: "dex1", Icon: "expense-icon"},
		},
		Transactions: []TransactionV1{
			{ID: 1, Description: "i1", Amount: 12.5, AccountID: 1, CategoryID: 1, Date: getDate("2022-01-20"), Type: txTypeIncome, AttachmentID: uintPtr(1)},
			{ID: 2, Description: "e1", Amount: 22.6, AccountID: 1, CategoryID: 3, Date: getDate("2022-01-19"), Type: txTypeExpense},
			{ID: 3, Description: "tr1", OriginAmount: 36.6, OriginAccountID: 1, TargetAmount: 1.5, TargetAccountID: 2, Date: getDate("2022-01-18"), Type: txTypeTransfer},
			{ID: 4, Description: "i1", Amount: 10.5, AccountID: 4, CategoryID: 0, Date: getDate("2022-01-17"), Type: txTypeIncome},
			{ID: 7, Description: "forfeit1", AccountID: 6, InstrumentID: 1, Quantity: 10, Date: getDate("2022-01-12"), Type: txTypeStockForfeit, StockOrder: 4, Lots: []usedLotV1{{OpenDate: getDate("2022-01-10"), CostPerShare: 150, Quantity: 10}}},
			{ID: 6, Description: "vest1", SourceAccountID: 6, TargetAccountID: 5, InstrumentID: 1, Quantity: 60, VestingPrice: 180.0, CategoryID: 1, Date: getDate("2022-01-11"), Type: txTypeStockVest, StockOrder: 3, Lots: []usedLotV1{{OpenDate: getDate("2022-01-10"), CostPerShare: 150, Quantity: 60}}},
			{ID: 5, Description: "grant1", AccountID: 6, InstrumentID: 1, Quantity: 100, FairMarketValue: 150.0, Date: getDate("2022-01-10"), Type: txTypeStockGrant, StockOrder: 1},
			{ID: 8, Description: "bs1", Amount: 500.0, AccountID: 1, Date: getDate("2022-01-09"), Type: txTypeBalanceStatus},
		},
		Instruments: []instrumentV1{
			{ID: 1, Symbol: "AAPL", Name: "Apple Inc", Currency: "USD", Type: "stock", Exchange: "NASDAQ"},
		},
		Splits: []splitV1{
			{InstrumentID: 1, Date: "2021-01-04", From: 1, To: 4, Source: "manual"},
		},
		PriceHistory: []priceRecordV1{
			{Symbol: "AAPL", Time: getDate("2024-01-15"), Open: 184.0, High: 187.0, Low: 183.5, Close: 185.5, Volume: 1000000},
			{Symbol: "AAPL", Time: getDate("2024-01-16"), Open: 185.0, High: 188.0, Low: 184.5, Close: 186.0, Volume: 1100000},
		},
		EPSHistory: []epsRecordV1{
			{Symbol: "AAPL", Time: getDate("2020-12-31"), Basic: ptr(1.68), Diluted: ptr(1.65)}, // not adjusted for the split
		},
		FXRates: []fxRateRecordV1{
			{Main: "USD", Secondary: "EUR", Time: getDate("2024-01-15"), Rate: 0.92},
		},
		ImportProfiles: []importProfileV1{
			{ID: 1, Name: "bank-csv", CsvSeparator: ",", DateColumn: "Date", DateFormat: "2006-01-02", DescriptionColumn: "Description", AmountColumn: "Amount", AmountMode: "single"},
		},
		CategoryRules: []categoryPatternsV1{
			{CategoryID: 3, Patterns: []categoryPatternV1{{Pattern: "grocery"}}},
		},
		CaseStudies: []caseStudyV1{
			{ID: 1, ToolType: "buy_vs_rent", Name: "test-case", Description: "test desc", ExpectedAnnualReturn: 7.5, Params: json.RawMessage(`{"key":"value"}`)},
		},
		Attachments: []attachmentV1{
			{ID: 1, OriginalName: "receipt.jpg", MimeType: "image/jpeg", FileSize: 54, ZipPath: "attachments/1.jpg"},
		},
	}

	sortCategories := func(a, b categoryV1) bool { return a.ID < b.ID }
	if diff := cmp.Diff(want, got,
		cmpopts.IgnoreFields(metaInfoV1{}, "Date"),
		cmpopts.SortSlices(sortCategories),
		cmpopts.SortSlices(func(a, b instrumentV1) bool { return a.ID < b.ID }),
		cmpopts.SortSlices(func(a, b priceRecordV1) bool { return a.Time.Before(b.Time) }),
		cmpopts.SortSlices(func(a, b fxRateRecordV1) bool { return a.Main < b.Main }),
		cmpopts.SortSlices(func(a, b importProfileV1) bool { return a.ID < b.ID }),
		cmpopts.SortSlices(func(a, b categoryPatternsV1) bool { return a.CategoryID < b.CategoryID }),
		cmpopts.SortSlices(func(a, b caseStudyV1) bool { return a.ID < b.ID }),
		cmpopts.IgnoreFields(caseStudyV1{}, "Params"),
		cmpopts.SortSlices(func(a, b attachmentV1) bool { return a.ID < b.ID }),
	); diff != "" {
		t.Errorf("unexpected result (-want +got):\n%s", diff)
	}
}

// copyFile copies the generated backup file into the test folder;
// this is used when we make changes to the backup file structure and want to extend the test-data
//
//nolint:unused // to be used when updating test cases
func copyFile(source string) {
	dst := "backup.zip"

	srcFile, _ := os.Open(source) //nolint:gosec // only test case
	defer func() {
		_ = srcFile.Close()
	}()

	dstFile, _ := os.Create(dst)
	defer func() {
		_ = dstFile.Close()
	}()
	_, _ = io.Copy(dstFile, srcFile)
}

func uintPtr(v uint) *uint { return &v }

type backupPayload struct {
	Meta              metaInfoV1
	Providers         []accountProviderV1
	Accounts          []accountV1
	IncomeCategories  []categoryV1
	ExpenseCategories []categoryV1
	Transactions      []TransactionV1
	Instruments       []instrumentV1
	Splits            []splitV1
	PriceHistory      []priceRecordV1
	EPSHistory        []epsRecordV1
	FXRates           []fxRateRecordV1
	ImportProfiles    []importProfileV1
	CategoryRules     []categoryPatternsV1
	CaseStudies       []caseStudyV1
	Attachments       []attachmentV1
}

func unmarshalJSON[T any](data []byte) (T, error) {
	var result T
	if err := json.Unmarshal(data, &result); err != nil {
		return result, fmt.Errorf("failed to unmarshal json: %w", err)
	}
	return result, nil
}

func readZipEntry(f *zip.File) ([]byte, error) {
	rc, err := f.Open()
	if err != nil {
		return nil, fmt.Errorf("failed to open file %s: %w", f.Name, err)
	}
	defer func() {
		_ = rc.Close()
	}()
	data, err := io.ReadAll(rc)
	if err != nil {
		return nil, fmt.Errorf("failed to read file %s: %w", f.Name, err)
	}
	return data, nil
}

func readFromZip(zipPath string) (backupPayload, error) {
	payload := backupPayload{}
	r, err := zip.OpenReader(zipPath)
	if err != nil {
		return payload, fmt.Errorf("failed to open zip: %w", err)
	}
	defer func() {
		_ = r.Close()
	}()

	for _, f := range r.File {
		data, err := readZipEntry(f)
		if err != nil {
			return payload, err
		}

		switch f.Name {
		case metaInfoFile:
			payload.Meta, err = unmarshalJSON[metaInfoV1](data)
		case accountProviderFile:
			payload.Providers, err = unmarshalJSON[[]accountProviderV1](data)
		case accountsFile:
			payload.Accounts, err = unmarshalJSON[[]accountV1](data)
		case expenseCategoriesFile:
			payload.ExpenseCategories, err = unmarshalJSON[[]categoryV1](data)
		case incomeCategoriesFile:
			payload.IncomeCategories, err = unmarshalJSON[[]categoryV1](data)
		case transactionsFile:
			payload.Transactions, err = unmarshalJSON[[]TransactionV1](data)
		case instrumentsFile:
			payload.Instruments, err = unmarshalJSON[[]instrumentV1](data)
		case splitsFile:
			payload.Splits, err = unmarshalJSON[[]splitV1](data)
		case priceHistoryFile:
			payload.PriceHistory, err = unmarshalJSON[[]priceRecordV1](data)
		case epsHistoryFile:
			payload.EPSHistory, err = unmarshalJSON[[]epsRecordV1](data)
		case fxRatesFile:
			payload.FXRates, err = unmarshalJSON[[]fxRateRecordV1](data)
		case importProfilesFile:
			payload.ImportProfiles, err = unmarshalJSON[[]importProfileV1](data)
		case categoryRulesFile:
			payload.CategoryRules, err = unmarshalJSON[[]categoryPatternsV1](data)
		case caseStudiesFile:
			payload.CaseStudies, err = unmarshalJSON[[]caseStudyV1](data)
		case attachmentsFile:
			payload.Attachments, err = unmarshalJSON[[]attachmentV1](data)
		}
		if err != nil {
			return payload, err
		}
	}
	return payload, nil
}

func sampleData(t *testing.T, store *accounting.Store, mdStore *marketdata.Store, csvStore *csvimport.Store, fileStore *filestore.Store, tdStore *toolsdata.Store) {
	t.Helper()
	// =========================================
	// create accounts providers
	// =========================================

	accProviderID, err := store.CreateAccountProvider(t.Context(), accounting.AccountProvider{Name: "p1", Description: "d1", Icon: "bank"})
	if err != nil {
		t.Fatalf("error creating provider 1: %v", err)
	}
	accProviderID2, err := store.CreateAccountProvider(t.Context(), accounting.AccountProvider{Name: "p2", Description: "d2"})
	if err != nil {
		t.Fatalf("error creating provider 1: %v", err)
	}
	// =========================================
	// create accounts
	// =========================================
	Accs := []accounting.Account{
		{AccountProviderID: accProviderID, Name: "acc1", Description: "dacc1", Icon: "wallet", Currency: currency.EUR, Type: accounting.CashAccountType},
		{AccountProviderID: accProviderID, Name: "acc2", Description: "dacc2", Currency: currency.USD, Type: accounting.CheckinAccountType},
		{AccountProviderID: accProviderID, Name: "acc3", Description: "dacc3", Currency: currency.CHF, Type: accounting.SavingsAccountType},
	}
	for _, acc := range Accs {
		_, err = store.CreateAccount(t.Context(), acc)
		if err != nil {
			t.Fatalf("error creating account 1: %v", err)
		}
	}

	acc := accounting.Account{AccountProviderID: accProviderID2, Name: "acc4", Description: "dacc4", Currency: currency.EUR, Type: accounting.CheckinAccountType}
	_, err = store.CreateAccount(t.Context(), acc)
	if err != nil {
		t.Fatalf("error creating account 1: %v", err)
	}

	// investment and restricted stock accounts for vest/forfeit tests
	investAcc := accounting.Account{AccountProviderID: accProviderID, Name: "invest1", Description: "dinvest1", Currency: currency.USD, Type: accounting.InvestmentAccountType}
	investAccID, err := store.CreateAccount(t.Context(), investAcc)
	if err != nil {
		t.Fatalf("error creating investment account: %v", err)
	}
	rsAcc := accounting.Account{AccountProviderID: accProviderID, Name: "rsu1", Description: "drsu1", Currency: currency.USD, Type: accounting.RestrictedStockAccountType}
	rsAccID, err := store.CreateAccount(t.Context(), rsAcc)
	if err != nil {
		t.Fatalf("error creating restricted stock account: %v", err)
	}

	// =========================================
	// create categories
	// =========================================

	in1, err := store.CreateCategory(t.Context(), accounting.CategoryData{Name: "in1", Description: "din1", Icon: "income-icon", Type: accounting.IncomeCategory}, 0)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	// income children1
	_, err = store.CreateCategory(t.Context(), accounting.CategoryData{Name: "in2", Description: "din2", Type: accounting.IncomeCategory}, in1)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	// expense
	ex1, err := store.CreateCategory(t.Context(), accounting.CategoryData{Name: "ex1", Description: "dex1", Icon: "expense-icon", Type: accounting.ExpenseCategory}, 0)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// tenant 2
	_, err = store.CreateCategory(t.Context(), accounting.CategoryData{Name: "in3", Description: "din3", Type: accounting.IncomeCategory}, 0)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// =========================================
	// Create Transactions
	// =========================================

	t1 := accounting.Income{Description: "i1", Amount: 12.5, AccountID: 1, CategoryID: in1, Date: getDate("2022-01-20")}
	_, err = store.CreateTransaction(t.Context(), t1)
	if err != nil {
		t.Fatalf("error creating transaction: %v", err)
	}

	t2 := accounting.Expense{Description: "e1", Amount: 22.6, AccountID: 1, CategoryID: ex1, Date: getDate("2022-01-19")}
	_, err = store.CreateTransaction(t.Context(), t2)
	if err != nil {
		t.Fatalf("error creating transaction: %v", err)
	}
	tr1 := accounting.Transfer{Description: "tr1", OriginAmount: 36.6, OriginAccountID: 1, TargetAmount: 1.5, TargetAccountID: 2, Date: getDate("2022-01-18")}
	_, err = store.CreateTransaction(t.Context(), tr1)
	if err != nil {
		t.Fatalf("error creating transaction: %v", err)
	}

	t3 := accounting.Income{Description: "i1", Amount: 10.5, AccountID: 4, CategoryID: 0, Date: getDate("2022-01-17")}
	_, err = store.CreateTransaction(t.Context(), t3)
	if err != nil {
		t.Fatalf("error creating transaction: %v", err)
	}

	sampleExtraData(t, store, mdStore, csvStore, fileStore, tdStore, ex1)
	sampleStockAndBalanceData(t, store, rsAccID, investAccID, in1)
}

func sampleStockAndBalanceData(t *testing.T, store *accounting.Store, rsAccID, investAccID, incomeCatID uint) {
	t.Helper()

	// stock grant → vest → forfeit (instrument AAPL = id 1 created by sampleExtraData)
	_, err := store.CreateTransaction(t.Context(), accounting.StockGrant{
		Description: "grant1", AccountID: rsAccID, InstrumentID: 1,
		Quantity: 100, FairMarketValue: 150.0, Date: getDate("2022-01-10"),
	})
	if err != nil {
		t.Fatalf("error creating stock grant: %v", err)
	}

	// look up lot created by grant to use in vest/forfeit
	lots, err := store.ListLots(t.Context(), accounting.ListLotsOpts{AccountID: rsAccID, InstrumentID: 1})
	if err != nil {
		t.Fatalf("error listing lots: %v", err)
	}
	if len(lots) != 1 {
		t.Fatalf("expected 1 lot, got %d", len(lots))
	}
	lotID := lots[0].ID

	_, err = store.CreateTransaction(t.Context(), accounting.StockVest{
		Description: "vest1", SourceAccountID: rsAccID, TargetAccountID: investAccID,
		InstrumentID: 1, VestingPrice: 180.0, CategoryID: incomeCatID,
		Date:          getDate("2022-01-11"),
		LotSelections: []accounting.LotSelection{{LotID: lotID, Quantity: 60}},
	})
	if err != nil {
		t.Fatalf("error creating stock vest: %v", err)
	}

	// re-list lots for forfeit (after vest, remaining quantity is 40)
	lots, err = store.ListLots(t.Context(), accounting.ListLotsOpts{AccountID: rsAccID, InstrumentID: 1})
	if err != nil {
		t.Fatalf("error listing lots after vest: %v", err)
	}
	var forfeitLotID uint
	for _, l := range lots {
		if l.Quantity > 0 {
			forfeitLotID = l.ID
			break
		}
	}

	_, err = store.CreateTransaction(t.Context(), accounting.StockForfeit{
		Description: "forfeit1", AccountID: rsAccID, InstrumentID: 1,
		Date:          getDate("2022-01-12"),
		LotSelections: []accounting.LotSelection{{LotID: forfeitLotID, Quantity: 10}},
	})
	if err != nil {
		t.Fatalf("error creating stock forfeit: %v", err)
	}

	_, err = store.CreateTransaction(t.Context(), accounting.BalanceStatus{
		Description: "bs1", Amount: 500.0, AccountID: 1, Date: getDate("2022-01-09"),
	})
	if err != nil {
		t.Fatalf("error creating balance status: %v", err)
	}
}

func sampleExtraData(t *testing.T, store *accounting.Store, mdStore *marketdata.Store, csvStore *csvimport.Store, fileStore *filestore.Store, tdStore *toolsdata.Store, expenseCategoryID uint) {
	t.Helper()

	_, err := mdStore.CreateInstrument(t.Context(), marketdata.Instrument{
		Symbol: "AAPL", Name: "Apple Inc", Currency: currency.USD, Type: "stock", Exchange: "NASDAQ",
	})
	if err != nil {
		t.Fatalf("error creating instrument: %v", err)
	}

	// The split is older than all stock transactions, so it changes none of them
	if _, err := mdStore.CreateSplit(t.Context(), marketdata.Split{InstrumentID: 1, Date: getDate("2021-01-04"), From: 1, To: 4}); err != nil {
		t.Fatalf("error creating split: %v", err)
	}

	err = mdStore.IngestPrice(t.Context(), "AAPL", marketdata.PricePoint{Time: getDate("2024-01-15"), Open: 184.0, High: 187.0, Low: 183.5, Close: 185.5, Volume: 1000000})
	if err != nil {
		t.Fatalf("error ingesting price: %v", err)
	}
	err = mdStore.IngestPrice(t.Context(), "AAPL", marketdata.PricePoint{Time: getDate("2024-01-16"), Open: 185.0, High: 188.0, Low: 184.5, Close: 186.0, Volume: 1100000})
	if err != nil {
		t.Fatalf("error ingesting price: %v", err)
	}

	err = mdStore.IngestEPS(t.Context(), "AAPL", marketdata.EPSPoint{Time: getDate("2020-12-31"), Basic: 1.68, Diluted: 1.65})
	if err != nil {
		t.Fatalf("error ingesting EPS: %v", err)
	}

	if err := mdStore.RegisterPair(t.Context(), "USD", "EUR"); err != nil {
		t.Fatalf("error registering FX pair: %v", err)
	}
	err = mdStore.IngestRate(t.Context(), "USD", "EUR", getDate("2024-01-15"), 0.92)
	if err != nil {
		t.Fatalf("error ingesting FX rate: %v", err)
	}

	_, err = csvStore.CreateProfile(t.Context(), csvimport.ImportProfile{
		Name: "bank-csv", CsvSeparator: ",", DateColumn: "Date",
		DateFormat: "2006-01-02", DescriptionColumn: "Description",
		AmountColumn: "Amount", AmountMode: "single",
	})
	if err != nil {
		t.Fatalf("error creating import profile: %v", err)
	}

	err = csvStore.SetCategoryPatterns(t.Context(), expenseCategoryID, []csvimport.CategoryPattern{{Pattern: "grocery"}})
	if err != nil {
		t.Fatalf("error setting category patterns: %v", err)
	}

	_, err = tdStore.Create(t.Context(), toolsdata.CaseStudy{
		ToolType:             "buy_vs_rent",
		Name:                 "test-case",
		Description:          "test desc",
		ExpectedAnnualReturn: 7.5,
		Params:               json.RawMessage(`{"key":"value"}`),
	})
	if err != nil {
		t.Fatalf("error creating case study: %v", err)
	}

	// =========================================
	// Attach a file to the first transaction
	// =========================================
	if fileStore != nil {
		jpegContent := append([]byte{0xFF, 0xD8, 0xFF, 0xE0}, bytes.Repeat([]byte{0x00}, 50)...)
		attID, err := fileStore.SaveRaw(t.Context(), getDate("2022-01-20"), jpegContent, "receipt.jpg", "image/jpeg")
		if err != nil {
			t.Fatalf("error saving attachment: %v", err)
		}
		err = store.SetAttachmentID(t.Context(), 1, &attID)
		if err != nil {
			t.Fatalf("error setting attachment ID: %v", err)
		}
	}
}

func TestRoundTrip(t *testing.T) {
	// Source DB
	db1, err := gorm.Open(sqlite.Open("file:rtSource?mode=memory&cache=shared"), &gorm.Config{Logger: logger.Discard})
	if err != nil {
		t.Fatal(err)
	}
	mdStore1, err := marketdata.NewStore(db1)
	if err != nil {
		t.Fatal(err)
	}
	store1, err := accounting.NewStore(db1, testMarketData(mdStore1))
	if err != nil {
		t.Fatal(err)
	}
	csvStore1, err := csvimport.NewStore(db1)
	if err != nil {
		t.Fatal(err)
	}
	tdStore1, err := toolsdata.NewStore(db1)
	if err != nil {
		t.Fatal(err)
	}
	fileStore1, err := filestore.New(db1, filepath.Join(t.TempDir(), "att1"), 10*1024*1024)
	if err != nil {
		t.Fatal(err)
	}
	sampleData(t, store1, mdStore1, csvStore1, fileStore1, tdStore1)

	// Export 1
	tmpdir := t.TempDir()
	target1 := filepath.Join(tmpdir, "export1.zip")
	err = export(t.Context(), Stores{DB: db1, Accounting: store1, MarketData: mdStore1, AccountingMarketData: testMarketData, CSVImport: csvStore1, Files: fileStore1, ToolsData: tdStore1}, target1)
	if err != nil {
		t.Fatalf("export1 failed: %v", err)
	}

	// Destination DB
	db2, err := gorm.Open(sqlite.Open("file:rtDest?mode=memory&cache=shared"), &gorm.Config{Logger: logger.Discard})
	if err != nil {
		t.Fatal(err)
	}
	mdStore2, err := marketdata.NewStore(db2)
	if err != nil {
		t.Fatal(err)
	}
	store2, err := accounting.NewStore(db2, testMarketData(mdStore2))
	if err != nil {
		t.Fatal(err)
	}
	csvStore2, err := csvimport.NewStore(db2)
	if err != nil {
		t.Fatal(err)
	}
	tdStore2, err := toolsdata.NewStore(db2)
	if err != nil {
		t.Fatal(err)
	}
	fileStore2, err := filestore.New(db2, filepath.Join(t.TempDir(), "att2"), 10*1024*1024)
	if err != nil {
		t.Fatal(err)
	}

	// Import
	err = Import(t.Context(), Stores{DB: db2, Accounting: store2, MarketData: mdStore2, AccountingMarketData: testMarketData, CSVImport: csvStore2, Files: fileStore2, ToolsData: tdStore2}, target1, nil)
	if err != nil {
		t.Fatalf("import failed: %v", err)
	}

	// Export 2
	target2 := filepath.Join(tmpdir, "export2.zip")
	err = export(t.Context(), Stores{DB: db2, Accounting: store2, MarketData: mdStore2, AccountingMarketData: testMarketData, CSVImport: csvStore2, Files: fileStore2, ToolsData: tdStore2}, target2)
	if err != nil {
		t.Fatalf("export2 failed: %v", err)
	}

	// Compare
	got1, err := readFromZip(target1)
	if err != nil {
		t.Fatalf("readFromZip1 failed: %v", err)
	}
	got2, err := readFromZip(target2)
	if err != nil {
		t.Fatalf("readFromZip2 failed: %v", err)
	}

	// IDs will differ, so ignore all ID fields
	if diff := cmp.Diff(got1, got2,
		cmpopts.IgnoreFields(metaInfoV1{}, "Date"),
		cmpopts.IgnoreFields(accountProviderV1{}, "ID"),
		cmpopts.IgnoreFields(accountV1{}, "ID", "AccountProviderID", "ImportProfileID"),
		cmpopts.IgnoreFields(categoryV1{}, "ID", "ParentID"),
		cmpopts.IgnoreFields(TransactionV1{}, "ID", "AccountID", "CategoryID", "OriginAccountID", "TargetAccountID", "InvestmentAccountID", "CashAccountID", "SourceAccountID", "InstrumentID", "AttachmentID"),
		cmpopts.IgnoreFields(instrumentV1{}, "ID", "InstrumentProviderID"),
		cmpopts.IgnoreFields(splitV1{}, "InstrumentID"),
		cmpopts.IgnoreFields(importProfileV1{}, "ID"),
		cmpopts.IgnoreFields(categoryPatternsV1{}, "CategoryID"),
		cmpopts.SortSlices(func(a, b accountProviderV1) bool { return a.Name < b.Name }),
		cmpopts.SortSlices(func(a, b accountV1) bool { return a.Name < b.Name }),
		cmpopts.SortSlices(func(a, b categoryV1) bool { return a.Name < b.Name }),
		cmpopts.SortSlices(func(a, b TransactionV1) bool { return a.Date.Before(b.Date) }),
		cmpopts.SortSlices(func(a, b instrumentV1) bool { return a.Symbol < b.Symbol }),
		cmpopts.SortSlices(func(a, b priceRecordV1) bool { return a.Time.Before(b.Time) }),
		cmpopts.SortSlices(func(a, b fxRateRecordV1) bool { return a.Main < b.Main }),
		cmpopts.SortSlices(func(a, b importProfileV1) bool { return a.Name < b.Name }),
		cmpopts.IgnoreFields(caseStudyV1{}, "ID"),
		cmpopts.SortSlices(func(a, b caseStudyV1) bool { return a.Name < b.Name }),
		cmpopts.IgnoreFields(attachmentV1{}, "ID", "ZipPath"),
		cmpopts.SortSlices(func(a, b attachmentV1) bool { return a.OriginalName < b.OriginalName }),
	); diff != "" {
		t.Errorf("round-trip mismatch (-first +second):\n%s", diff)
	}
}

// The export writes all splits, deleted ones included, with their source.
func TestExport_Splits(t *testing.T) {
	s := newScheduleTestStores(t, "file:exportSplits?mode=memory&cache=shared")
	ctx := t.Context()
	first, err := s.marketdata.CreateInstrument(ctx, marketdata.Instrument{Symbol: "AAA", Name: "A", Currency: currency.USD})
	if err != nil {
		t.Fatal(err)
	}
	second, err := s.marketdata.CreateInstrument(ctx, marketdata.Instrument{Symbol: "BBB", Name: "B", Currency: currency.USD})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.marketdata.CreateSplit(ctx, marketdata.Split{InstrumentID: first, Date: getDate("2021-06-01"), From: 1, To: 10}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.marketdata.UpsertImportedSplits(ctx, second, []marketdata.Split{
		{Date: getDate("2020-03-02"), From: 10, To: 1},
		{Date: getDate("2022-07-18"), From: 1, To: 20},
	}); err != nil {
		t.Fatal(err)
	}
	splits, err := s.marketdata.ListSplits(ctx, second)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.marketdata.DeleteSplit(ctx, splits[0].ID); err != nil {
		t.Fatal(err)
	}

	target := filepath.Join(t.TempDir(), "backup.zip")
	if err := export(ctx, s.stores(), target); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	got, err := readFromZip(target)
	if err != nil {
		t.Fatal(err)
	}
	want := []splitV1{
		{InstrumentID: first, Date: "2021-06-01", From: 1, To: 10, Source: "manual"},
		{InstrumentID: second, Date: "2020-03-02", From: 10, To: 1, Source: "import", Deleted: true},
		{InstrumentID: second, Date: "2022-07-18", From: 1, To: 20, Source: "import"},
	}
	if diff := cmp.Diff(want, got.Splits); diff != "" {
		t.Errorf("unexpected splits (-want +got):\n%s", diff)
	}
}

func getDate(timeStr string) time.Time {
	// Parse the string based on the provided layout
	parsedTime, err := time.Parse("2006-01-02", timeStr)
	if err != nil {
		panic(fmt.Errorf("unable to parse time: %w", err))
	}
	return parsedTime
}

package backup

import (
	"archive/zip"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/andresbott/etna/internal/marketdata"
)

// maxJSONEntrySize limits the unpacked size of one JSON entry, so a damaged backup cannot fill the memory.
const maxJSONEntrySize = 256 << 20

// maxAttachmentSize limits the size of one attachment. A larger limit of the file store counts instead. A smaller
// one does not: the user can lower it after an upload, and the export writes such a file nevertheless.
const maxAttachmentSize = 256 << 20

var (
	errNotInZip      = errors.New("not found in zip")
	errEntryTooLarge = errors.New("entry too large")
)

// backupData holds the decoded JSON entries of a backup.
type backupData struct {
	providers         []accountProviderV1
	accounts          []accountV1
	incomeCategories  []categoryV1
	expenseCategories []categoryV1
	transactions      []TransactionV1
	instruments       []instrumentV1
	priceHistory      []priceRecordV1
	fxRates           []fxRateRecordV1
	importProfiles    []importProfileV1
	categoryRules     []categoryPatternsV1
	caseStudies       []caseStudyV1
	schedules         []scheduleV1
	attachments       []attachmentV1
	splits            []splitV1
	scenarios         []scenarioV1
	epsHistory        []epsRecordV1
	settings          *settingsV1 // nil for none
}

// loadBackup decodes all JSON entries of a backup and checks them, without any change to the data of the
// app. Old backups have no attachments, case studies, schedules, splits, paper trading scenarios, EPS values or settings, so
// only these entries may be absent, and only if the zip has no unknown entry. It does not read the attachment files.
func loadBackup(files []*zip.File) (backupData, error) {
	var meta metaInfoV1
	if err := decodeEntry(files, metaInfoFile, &meta); err != nil {
		return backupData{}, err
	}
	if meta.Version != SchemaV1 {
		return backupData{}, fmt.Errorf("unsupported backup schema: %s", meta.Version)
	}

	var data backupData
	known := []string{metaInfoFile}
	var absent []string
	for _, entry := range []struct {
		name     string
		target   any
		optional bool
	}{
		{accountProviderFile, &data.providers, false},
		{accountsFile, &data.accounts, false},
		{incomeCategoriesFile, &data.incomeCategories, false},
		{expenseCategoriesFile, &data.expenseCategories, false},
		{transactionsFile, &data.transactions, false},
		{instrumentsFile, &data.instruments, false},
		{priceHistoryFile, &data.priceHistory, false},
		{fxRatesFile, &data.fxRates, false},
		{importProfilesFile, &data.importProfiles, false},
		{categoryRulesFile, &data.categoryRules, false},
		{caseStudiesFile, &data.caseStudies, true},
		{schedulesFile, &data.schedules, true},
		{attachmentsFile, &data.attachments, true},
		{splitsFile, &data.splits, true},
		{paperTradingFile, &data.scenarios, true},
		{epsHistoryFile, &data.epsHistory, true},
		{settingsFile, &data.settings, true},
	} {
		known = append(known, entry.name)
		err := decodeEntry(files, entry.name, entry.target)
		if entry.optional && errors.Is(err, errNotInZip) {
			absent = append(absent, entry.name)
			continue
		}
		if err != nil {
			return backupData{}, err
		}
	}

	if slices.Contains(absent, attachmentsFile) {
		if err := checkNoAttachmentRefs(data); err != nil {
			return backupData{}, err
		}
	}
	for _, att := range data.attachments {
		known = append(known, att.ZipPath)
	}
	if err := checkAbsentEntries(files, known, absent); err != nil {
		return backupData{}, err
	}
	if err := checkContent(data); err != nil {
		return backupData{}, err
	}
	return data, nil
}

// checkContent refuses data that the stores cannot have, or that does not fit together.
func checkContent(data backupData) error {
	if err := checkTxTypes(data.transactions); err != nil {
		return err
	}
	if err := checkLots(data.transactions); err != nil {
		return err
	}
	if err := checkSplits(data.splits); err != nil {
		return err
	}
	if err := checkScenarios(data.scenarios); err != nil {
		return err
	}
	if err := checkEPSHistory(data.epsHistory); err != nil {
		return err
	}
	if err := checkSettings(data.settings); err != nil {
		return err
	}
	if _, missing := orderTransactions(data.transactions, splitTable(data.splits)); len(missing) > 0 {
		return fmt.Errorf("not enough lots: %s", joinStrings(missing))
	}
	for _, categories := range [][]categoryV1{data.incomeCategories, data.expenseCategories} {
		if err := checkCategoryIDs(categories); err != nil {
			return err
		}
	}
	return nil
}

// checkAbsentEntries refuses a zip that lacks an entry and has an unknown one: that can be the lost entry
// with a damaged name. An unknown entry alone is no error, because a newer etna can add some. The export
// always writes all entries, so a newer backup lacks none.
func checkAbsentEntries(files []*zip.File, known, absent []string) error {
	if len(absent) == 0 {
		return nil
	}
	for _, f := range files {
		isFolder := strings.HasSuffix(f.Name, "/")
		if !isFolder && !slices.Contains(known, f.Name) {
			return fmt.Errorf("%s: %w, but the zip has the unknown entry %q", strings.Join(absent, ", "), errNotInZip, f.Name)
		}
	}
	return nil
}

// checkNoAttachmentRefs refuses a backup that lost its attachment list. Do not call it for a backup with
// a list: the export leaves files that it cannot read out of the list, and such a backup must restore.
func checkNoAttachmentRefs(data backupData) error {
	for _, tx := range data.transactions {
		if tx.AttachmentID != nil {
			return fmt.Errorf("transaction %d has an attachment, but %s is %w", tx.ID, attachmentsFile, errNotInZip)
		}
	}
	for _, study := range data.caseStudies {
		if study.AttachmentID != nil {
			return fmt.Errorf("case study %d has an attachment, but %s is %w", study.ID, attachmentsFile, errNotInZip)
		}
	}
	return nil
}

func checkTxTypes(txs []TransactionV1) error {
	for _, tx := range txs {
		switch tx.Type {
		case txTypeIncome, txTypeExpense, txTypeTransfer, txTypeStockBuy, txTypeStockSell, txTypeStockGrant,
			txTypeStockTransfer, txTypeStockVest, txTypeStockForfeit, txTypeBalanceStatus, txTypeRevaluation:
		default:
			return unknownTxTypeError(tx)
		}
	}
	return nil
}

// checkSplits refuses a split that the store cannot have: a date that is no day, a ratio that is not positive and
// finite or that changes nothing, a source that is not known, or two splits of an instrument on the same day. The export
// always writes the source, so an empty one is damage too.
func checkSplits(splits []splitV1) error {
	type key struct {
		instrumentID uint
		date         string
	}
	seen := map[key]bool{}
	for i, sp := range splits {
		if _, err := sp.day(); err != nil {
			return fmt.Errorf("split %d of instrument %d has the invalid date %q", i+1, sp.InstrumentID, sp.Date)
		}
		if !validRatio(sp.From) || !validRatio(sp.To) || sp.From == sp.To {
			return fmt.Errorf("split %d of instrument %d on %s has the invalid ratio %g to %g", i+1, sp.InstrumentID, sp.Date, sp.From, sp.To)
		}
		switch marketdata.SplitSource(sp.Source) {
		case marketdata.SplitImported, marketdata.SplitManual:
		default:
			return fmt.Errorf("split %d of instrument %d on %s has the unknown source %q", i+1, sp.InstrumentID, sp.Date, sp.Source)
		}
		k := key{sp.InstrumentID, sp.Date}
		if seen[k] {
			return fmt.Errorf("instrument %d has two splits on %s", sp.InstrumentID, sp.Date)
		}
		seen[k] = true
	}
	return nil
}

func validRatio(v float64) bool {
	return v > 0 && !math.IsInf(v, 0) && !math.IsNaN(v)
}

// day returns the date of a split as a UTC day.
func (sp splitV1) day() (time.Time, error) {
	return time.Parse(time.DateOnly, sp.Date)
}

func unknownTxTypeError(tx TransactionV1) error {
	return fmt.Errorf("transaction %d has the unknown type %q", tx.ID, tx.Type)
}

// checkCategoryIDs makes sure that the categories form a tree. The import walks down from the parent 0,
// so without unique IDs other than 0 a category could be its own ancestor, and the import would not end.
func checkCategoryIDs(categories []categoryV1) error {
	seen := map[uint]bool{}
	for _, category := range categories {
		if category.ID == 0 || seen[category.ID] {
			return fmt.Errorf("category %q has the invalid or duplicate ID %d", category.Name, category.ID)
		}
		seen[category.ID] = true
	}
	return nil
}

func decodeEntry(files []*zip.File, name string, target any) error {
	content, err := readEntry(files, name, maxJSONEntrySize)
	if err != nil {
		return err
	}
	// Unknown fields are no error: a later version can add some without a new schema version
	if err := json.Unmarshal(content, target); err != nil {
		return fmt.Errorf("failed to decode %s: %w", name, err)
	}
	return nil
}

// readEntry returns the whole content of a zip entry with at most limit bytes. It checks the size in the
// header before it reads. The header can lie, but the zip reader fails once the content is larger than
// the header says. The zip reader also verifies the checksum, because readEntry reads to the end.
func readEntry(files []*zip.File, name string, limit int64) (content []byte, err error) {
	i := slices.IndexFunc(files, func(f *zip.File) bool { return f.Name == name })
	if i < 0 {
		return nil, fmt.Errorf("%s: %w", name, errNotInZip)
	}
	// Size is negative for a value that is too large for an int64
	if size := files[i].FileInfo().Size(); size < 0 || size > limit {
		return nil, fmt.Errorf("%s: %w: the limit is %d bytes", name, errEntryTooLarge, limit)
	}

	rc, err := files[i].Open()
	if err != nil {
		return nil, fmt.Errorf("failed to open %s: %w", name, err)
	}
	defer func() { err = errors.Join(err, rc.Close()) }()
	content, err = io.ReadAll(rc)
	if err != nil {
		return nil, fmt.Errorf("failed to read %s: %w", name, err)
	}
	return content, nil
}

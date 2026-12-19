package backup

import (
	"archive/zip"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
)

// maxJSONEntrySize limits the unpacked size of one JSON entry, so a damaged backup cannot fill the memory.
const maxJSONEntrySize = 256 << 20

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
	categoryRules     []categoryRuleGroupV1
	caseStudies       []caseStudyV1
	schedules         []scheduleV1
	attachments       []attachmentV1
}

// loadBackup decodes all JSON entries of a backup and checks them, without any change to the data of the
// app. Old backups have no attachments, case studies or schedules, so only these entries may be absent.
// It does not read the attachment files.
func loadBackup(files []*zip.File) (backupData, error) {
	var meta metaInfoV1
	if err := decodeEntry(files, metaInfoFile, &meta); err != nil {
		return backupData{}, err
	}
	if meta.Version != SchemaV1 {
		return backupData{}, fmt.Errorf("unsupported backup schema: %s", meta.Version)
	}

	var data backupData
	for _, entry := range []struct {
		name   string
		target any
	}{
		{accountProviderFile, &data.providers},
		{accountsFile, &data.accounts},
		{incomeCategoriesFile, &data.incomeCategories},
		{expenseCategoriesFile, &data.expenseCategories},
		{transactionsFile, &data.transactions},
		{instrumentsFile, &data.instruments},
		{priceHistoryFile, &data.priceHistory},
		{fxRatesFile, &data.fxRates},
		{importProfilesFile, &data.importProfiles},
		{categoryRulesFile, &data.categoryRules},
	} {
		if err := decodeEntry(files, entry.name, entry.target); err != nil {
			return backupData{}, err
		}
	}

	if _, err := decodeOptionalEntry(files, caseStudiesFile, &data.caseStudies); err != nil {
		return backupData{}, err
	}
	if _, err := decodeOptionalEntry(files, schedulesFile, &data.schedules); err != nil {
		return backupData{}, err
	}
	hasAttachments, err := decodeOptionalEntry(files, attachmentsFile, &data.attachments)
	if err != nil {
		return backupData{}, err
	}

	if !hasAttachments {
		if err := checkNoAttachmentRefs(data); err != nil {
			return backupData{}, err
		}
	}
	if err := checkTxTypes(data.transactions); err != nil {
		return backupData{}, err
	}
	for _, categories := range [][]categoryV1{data.incomeCategories, data.expenseCategories} {
		if err := checkCategoryIDs(categories); err != nil {
			return backupData{}, err
		}
	}
	return data, nil
}

// checkNoAttachmentRefs refuses a backup that lost its attachment list. Do not call it for a backup with
// a list: the export leaves files that it cannot read out of the list, and such a backup must restore.
func checkNoAttachmentRefs(data backupData) error {
	for _, tx := range data.transactions {
		if tx.AttachmentID != nil {
			return fmt.Errorf("transaction %d has an attachment, but %s is %w", tx.Id, attachmentsFile, errNotInZip)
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

func unknownTxTypeError(tx TransactionV1) error {
	return fmt.Errorf("transaction %d has the unknown type %q", tx.Id, tx.Type)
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

// decodeOptionalEntry is decodeEntry for an entry that may be absent. It reports whether the entry exists.
func decodeOptionalEntry(files []*zip.File, name string, target any) (bool, error) {
	err := decodeEntry(files, name, target)
	if errors.Is(err, errNotInZip) {
		return false, nil
	}
	return err == nil, err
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

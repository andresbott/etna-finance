package backup

import (
	"fmt"
	"strings"
	"time"
)

// MissingAttachmentHint tells the user how to get a complete backup again.
const MissingAttachmentHint = "To solve this, put the original file back, or delete the attachment from its transaction or case study. To keep a changed file, upload it again."

// MissingAttachment is an attachment that the export could not read, or whose file does not have the stored
// size. A file of the wrong size is in the zip nevertheless, because the user may have replaced it on purpose.
type MissingAttachment struct {
	ID           uint
	OriginalName string // empty when the database has no record of the attachment
	Entry        string // the transaction or case study with the attachment
	Reason       error
}

func (m MissingAttachment) String() string {
	name := fmt.Sprintf("attachment %d", m.ID)
	if m.OriginalName != "" {
		name = fmt.Sprintf("%s %q", name, m.OriginalName)
	}
	return fmt.Sprintf("%s of %s: %v", name, m.Entry, m.Reason)
}

// MissingSharesHint tells the user how to get a backup that can be restored. The last transaction is the first to delete,
// because etna refuses to delete a transfer whose shares were used later.
const MissingSharesHint = "etna has no purchase or grant for these shares, so their cost is unknown. This happens when a purchase or grant is deleted or changed after its shares were used, or when a sell moves to an account without the shares. To solve this, delete each of these transactions, the last one first. Then enter the missing purchase or grant, or correct it, and enter the transactions again, each in the account that has the shares."

// MissingShares is a transaction that takes more shares from an account than the account had.
type MissingShares struct {
	Transaction TransactionV1
	Available   float64
}

func (m MissingShares) String() string {
	tx := m.Transaction
	return fmt.Sprintf("transaction %d (%s, %s, %q) needs %g shares, but there are only %g",
		tx.ID, tx.Type, tx.Date.Format(time.DateOnly), tx.Description, tx.Quantity, m.Available)
}

// IncompleteError says that ExportToFile wrote the zip file, but something is missing. At least one list has
// items.
//
// With missing attachments the zip can be restored, and their entries then have no attachment. With missing
// shares it cannot be restored.
type IncompleteError struct {
	ZipFile       string
	Missing       []MissingAttachment // one item for each entry with a missing or damaged attachment
	MissingShares []MissingShares
}

func (e *IncompleteError) Error() string {
	var problems []string
	if len(e.MissingShares) > 0 {
		problems = append(problems, fmt.Sprintf("it cannot be restored: %s. %s", joinStrings(e.MissingShares), MissingSharesHint))
	}
	if len(e.Missing) > 0 {
		problems = append(problems, fmt.Sprintf("it is incomplete: %s. %s", joinStrings(e.Missing), MissingAttachmentHint))
	}
	return fmt.Sprintf("the backup %s was written, but %s", e.ZipFile, strings.Join(problems, " Also, "))
}

func joinStrings[T fmt.Stringer](items []T) string {
	texts := make([]string, len(items))
	for i, item := range items {
		texts[i] = item.String()
	}
	return strings.Join(texts, "; ")
}

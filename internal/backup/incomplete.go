package backup

import (
	"fmt"
	"strings"
)

// MissingAttachmentHint tells the user how to get a complete backup again.
const MissingAttachmentHint = "To solve this, put the file back, or delete the attachment from its transaction or case study."

// MissingAttachment is an attachment that the export could not read.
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

// IncompleteError says that ExportToFile wrote the zip file, but without some attachments. The zip can
// be restored; the entries of the missing attachments then have no attachment.
type IncompleteError struct {
	ZipFile string
	Missing []MissingAttachment // never empty; one item for each entry with a missing attachment
}

func (e *IncompleteError) Error() string {
	missing := make([]string, len(e.Missing))
	for i, m := range e.Missing {
		missing[i] = m.String()
	}
	return fmt.Sprintf("the backup %s was written, but it is incomplete: %s. %s",
		e.ZipFile, strings.Join(missing, "; "), MissingAttachmentHint)
}

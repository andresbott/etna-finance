package accounting

import (
	"time"
)

// The functions of this file merge the optional fields of an update into a transaction. A nil field was not sent, so the
// old value stays.

// merge copies a field that was sent.
func merge[T any](dst, sent *T) {
	if sent != nil {
		*dst = *sent
	}
}

// mergeHeader merges the fields that every transaction has. An empty text clears the notes.
func mergeHeader(dstDescription, dstNotes *string, dstDate *time.Time, description, notes *string, date *time.Time) error {
	if description != nil && *description == "" {
		return NewValidationErr("description cannot be empty")
	}
	if date != nil && date.IsZero() {
		return NewValidationErr("date cannot be zero")
	}
	merge(dstDescription, description)
	merge(dstNotes, notes)
	merge(dstDate, date)
	return nil
}

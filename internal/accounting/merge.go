package accounting

import (
	"context"
	"errors"
	"fmt"
	"slices"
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

// mergePositive merges a quantity or an amount that must be above 0.
func mergePositive(dst, sent *float64, name string) error {
	if sent != nil && *sent <= 0 {
		return NewValidationErr(name + " must be positive")
	}
	merge(dst, sent)
	return nil
}

// mergeNotNegative merges an amount that can be 0.
func mergeNotNegative(dst, sent *float64, name string) error {
	if sent != nil && *sent < 0 {
		return NewValidationErr(name + " cannot be negative")
	}
	merge(dst, sent)
	return nil
}

// accountRole describes an account of a stock transaction: its name and the types it can have, for the error texts.
type accountRole struct {
	name      string
	types     []AccountType
	typeNames string
}

func positionAccount(name string) accountRole {
	return accountRole{name: name, types: allowedPositionAccountTypes, typeNames: "Investment or RestrictedStock"}
}

func stockCashAccount() accountRole {
	return accountRole{name: "cash account", types: allowedStockCashAccountTypes, typeNames: "Cash, Checkin, Savings or Lent"}
}

// mergeAccount merges an account. It must exist and have a type of its role. The kind of the transaction, such as "stock
// buy", is for the error text.
func (store *Store) mergeAccount(ctx context.Context, dst, sent *uint, role accountRole, kind string) error {
	if sent == nil {
		return nil
	}
	if *sent == 0 {
		return NewValidationErr(role.name + " is required")
	}
	acc, err := store.GetAccount(ctx, *sent)
	if err != nil {
		return fmt.Errorf("error updating %s: %w", kind, err)
	}
	if !slices.Contains(role.types, acc.Type) {
		return NewValidationErr(role.name + " must be " + role.typeNames)
	}
	*dst = *sent
	return nil
}

// mergeInstrument merges an instrument, which must exist. The kind is for the error text, see mergeAccount.
func (store *Store) mergeInstrument(ctx context.Context, dst, sent *uint, kind string) error {
	if sent == nil {
		return nil
	}
	if *sent == 0 {
		return NewValidationErr("instrument is required")
	}
	if _, err := store.GetInstrument(ctx, *sent); err != nil {
		if errors.Is(err, ErrInstrumentNotFound) {
			return ValidationError("instrument not found")
		}
		return fmt.Errorf("error updating %s: %w", kind, err)
	}
	*dst = *sent
	return nil
}

package marketdata

import (
	"context"
	"errors"
	"fmt"
	"math"
	"time"

	"gorm.io/gorm"

	"github.com/andresbott/etna/internal/marketdata/importer"
)

// SplitSource tells where a split comes from.
type SplitSource string

const (
	// SplitImported is a split that the importer found. The importer may update it.
	SplitImported SplitSource = "import"
	// SplitManual is a split that a user entered or edited. The importer never changes it.
	SplitManual SplitSource = "manual"
)

// Split is a stock split of an instrument: From old shares become To new shares on Date.
// A deleted imported split stays as a tombstone, so the importer does not bring it back.
type Split struct {
	ID           uint
	InstrumentID uint
	Date         time.Time
	From, To     float64
	Source       SplitSource
	Deleted      bool
}

type dbSplit struct {
	ID           uint      `gorm:"primaryKey"`
	InstrumentID uint      `gorm:"uniqueIndex:idx_split_instrument_date"`
	Date         time.Time `gorm:"uniqueIndex:idx_split_instrument_date"`
	From         float64   `gorm:"column:from_shares"`
	To           float64   `gorm:"column:to_shares"`
	Source       string
	Deleted      bool
}

func (dbSplit) TableName() string { return "db_splits" }

func dbToSplit(in dbSplit) Split {
	return Split{
		ID:           in.ID,
		InstrumentID: in.InstrumentID,
		Date:         in.Date.UTC(),
		From:         in.From,
		To:           in.To,
		Source:       SplitSource(in.Source),
		Deleted:      in.Deleted,
	}
}

func splitToDB(in Split) dbSplit {
	return dbSplit{
		ID:           in.ID,
		InstrumentID: in.InstrumentID,
		Date:         utcDay(in.Date),
		From:         in.From,
		To:           in.To,
		Source:       string(in.Source),
		Deleted:      in.Deleted,
	}
}

// utcDay returns the UTC calendar day of t at midnight.
func utcDay(t time.Time) time.Time {
	y, m, d := t.UTC().Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

// ListSplits returns the active splits of an instrument, ordered by date.
func (s *Store) ListSplits(ctx context.Context, instrumentID uint) ([]Split, error) {
	var rows []dbSplit
	if err := s.db.WithContext(ctx).
		Where("instrument_id = ? AND deleted = ?", instrumentID, false).
		Order("date ASC").
		Find(&rows).Error; err != nil {
		return nil, err
	}
	return dbToSplits(rows), nil
}

// ListAllSplits returns all splits of all instruments, deleted ones included. A backup needs them.
func (s *Store) ListAllSplits(ctx context.Context) ([]Split, error) {
	var rows []dbSplit
	if err := s.db.WithContext(ctx).Order("instrument_id ASC, date ASC").Find(&rows).Error; err != nil {
		return nil, err
	}
	return dbToSplits(rows), nil
}

func dbToSplits(rows []dbSplit) []Split {
	out := make([]Split, 0, len(rows))
	for _, r := range rows {
		out = append(out, dbToSplit(r))
	}
	return out
}

// GetSplit returns an active split. It reports found=false for an unknown or deleted ID.
func (s *Store) GetSplit(ctx context.Context, id uint) (Split, bool, error) {
	var row dbSplit
	err := s.db.WithContext(ctx).Where("id = ? AND deleted = ?", id, false).First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return Split{}, false, nil
	}
	if err != nil {
		return Split{}, false, err
	}
	return dbToSplit(row), true, nil
}

// CreateSplit stores a split entered by a user, with the source manual.
func (s *Store) CreateSplit(ctx context.Context, item Split) (uint, error) {
	if err := s.validateSplit(ctx, item, 0); err != nil {
		return 0, err
	}
	item.Source = SplitManual
	item.Deleted = false
	return s.insertSplit(ctx, item)
}

// RestoreSplit stores a split as given, for a backup restore.
func (s *Store) RestoreSplit(ctx context.Context, item Split) (uint, error) {
	return s.insertSplit(ctx, item)
}

func (s *Store) insertSplit(ctx context.Context, item Split) (uint, error) {
	row := splitToDB(item)
	row.ID = 0
	if err := s.db.WithContext(ctx).Create(&row).Error; err != nil {
		return 0, err
	}
	return row.ID, nil
}

// UpdateSplit changes an active split and marks it as manual.
func (s *Store) UpdateSplit(ctx context.Context, id uint, item Split) error {
	var current dbSplit
	err := s.db.WithContext(ctx).Where("id = ? AND deleted = ?", id, false).First(&current).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return fmt.Errorf("split %d: %w", id, ErrRecordNotFound)
	}
	if err != nil {
		return err
	}
	item.InstrumentID = current.InstrumentID
	if err := s.validateSplit(ctx, item, id); err != nil {
		return err
	}
	return s.db.WithContext(ctx).Model(&dbSplit{}).Where("id = ?", id).
		Select("Date", "From", "To", "Source").
		Updates(dbSplit{Date: utcDay(item.Date), From: item.From, To: item.To, Source: string(SplitManual)}).Error
}

// DeleteSplit deletes a split. An imported split stays as a tombstone, a manual one is removed.
func (s *Store) DeleteSplit(ctx context.Context, id uint) error {
	var current dbSplit
	err := s.db.WithContext(ctx).Where("id = ? AND deleted = ?", id, false).First(&current).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return fmt.Errorf("split %d: %w", id, ErrRecordNotFound)
	}
	if err != nil {
		return err
	}
	if SplitSource(current.Source) == SplitImported {
		return s.db.WithContext(ctx).Model(&dbSplit{}).Where("id = ?", id).Update("deleted", true).Error
	}
	return s.db.WithContext(ctx).Delete(&dbSplit{}, id).Error
}

// validateSplit checks a split before it is stored. selfID is the split being updated, or 0.
func (s *Store) validateSplit(ctx context.Context, item Split, selfID uint) error {
	if item.From <= 0 {
		return ValidationError("from must be greater than zero")
	}
	if item.To <= 0 {
		return ValidationError("to must be greater than zero")
	}
	if item.From == item.To {
		return ValidationError("from and to must differ")
	}
	if utcDay(item.Date).After(utcDay(time.Now())) {
		return ValidationError("split date cannot be in the future")
	}
	var count int64
	if err := s.db.WithContext(ctx).Model(&dbInstrument{}).Where("id = ?", item.InstrumentID).Count(&count).Error; err != nil {
		return err
	}
	if count == 0 {
		return ValidationError("instrument does not exist")
	}
	var other dbSplit
	err := s.db.WithContext(ctx).
		Where("instrument_id = ? AND date = ? AND id <> ?", item.InstrumentID, utcDay(item.Date), selfID).
		First(&other).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	if other.Deleted {
		return ValidationError("a deleted split exists on this date and blocks it")
	}
	return ValidationError("a split already exists on this date")
}

// SplitsFromImporter converts the splits found by the importer into the form of UpsertImportedSplits. It drops rows
// with a ratio that is not valid (a non-positive or non-finite side, or From equal to To), because such a row would
// make the split factor zero, infinite or one.
func SplitsFromImporter(instrumentID uint, pts []importer.SplitPoint) []Split {
	out := make([]Split, 0, len(pts))
	for _, p := range pts {
		if !validRatio(p.From) || !validRatio(p.To) || p.From == p.To {
			continue
		}
		out = append(out, Split{InstrumentID: instrumentID, Date: utcDay(p.Date), From: p.From, To: p.To})
	}
	return out
}

func validRatio(v float64) bool {
	return v > 0 && !math.IsInf(v, 0) && !math.IsNaN(v)
}

// UpsertImportedSplits stores the splits found by the importer for an instrument. It adds new dates and updates
// imported rows with a changed ratio. Manual splits and deleted imported ones stay as they are. It reports whether
// anything changed.
func (s *Store) UpsertImportedSplits(ctx context.Context, instrumentID uint, items []Split) (bool, error) {
	changed := false
	for _, item := range items {
		day := utcDay(item.Date)
		var existing dbSplit
		err := s.db.WithContext(ctx).Where("instrument_id = ? AND date = ?", instrumentID, day).First(&existing).Error
		switch {
		case errors.Is(err, gorm.ErrRecordNotFound):
			item.InstrumentID = instrumentID
			item.Source = SplitImported
			item.Deleted = false
			if _, err := s.insertSplit(ctx, item); err != nil {
				return changed, err
			}
			changed = true
		case err != nil:
			return changed, err
		case SplitSource(existing.Source) != SplitImported || existing.Deleted:
			// a user edit or a deletion wins over the import
		case existing.From != item.From || existing.To != item.To:
			if err := s.db.WithContext(ctx).Model(&dbSplit{}).Where("id = ?", existing.ID).
				Select("From", "To").Updates(dbSplit{From: item.From, To: item.To}).Error; err != nil {
				return changed, err
			}
			changed = true
		}
	}
	return changed, nil
}

// factorFromSplits returns the factor that converts a share count of the day "from" into one of the day "to": the
// product of the factors (To / From) of the splits with day(from) < split date <= day(to). Dates compare as UTC
// calendar days. With from after to it is the inverse. Without splits the factor is 1.
func factorFromSplits(splits []Split, from, to time.Time) float64 {
	a, b := utcDay(from), utcDay(to)
	reverse := a.After(b)
	if reverse {
		a, b = b, a
	}
	factor := 1.0
	for _, sp := range splits {
		if sp.Date.After(a) && !sp.Date.After(b) {
			factor *= sp.To / sp.From
		}
	}
	if reverse {
		return 1 / factor
	}
	return factor
}

// splitsBySymbol loads the active splits of the instrument with the symbol. A symbol without an instrument has none.
func (s *Store) splitsBySymbol(ctx context.Context, symbol string) ([]Split, error) {
	id, found, err := s.InstrumentIDBySymbol(ctx, symbol)
	if err != nil || !found {
		return nil, err
	}
	return s.ListSplits(ctx, id)
}

// InstrumentIDBySymbol returns the ID of the instrument with the symbol, and false when there is none.
func (s *Store) InstrumentIDBySymbol(ctx context.Context, symbol string) (uint, bool, error) {
	var row dbInstrument
	err := s.db.WithContext(ctx).Select("id").Where("symbol = ?", symbol).First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return 0, false, nil
	}
	if err != nil {
		return 0, false, err
	}
	return row.ID, true, nil
}

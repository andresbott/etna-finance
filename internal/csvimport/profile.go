package csvimport

import (
	"context"
	"errors"
	"time"

	"gorm.io/gorm"
)

var ErrProfileNotFound = errors.New("import profile not found")

// dbImportProfile is the DB internal representation of an ImportProfile.
type dbImportProfile struct {
	ID                uint   `gorm:"primarykey"`
	Name              string `gorm:"not null"`
	CsvSeparator      string `gorm:"default:','"`
	SkipRows          int    `gorm:"default:0"`
	DateColumn        string `gorm:"not null"`
	DateFormat        string `gorm:"not null"`
	DescriptionColumn string `gorm:"not null"`
	AmountColumn      string `gorm:"not null"`
	AmountMode        string `gorm:"default:'single'"`
	CreditColumn      string
	DebitColumn       string
	CreatedAt         time.Time
	UpdatedAt         time.Time
}

// ImportProfile is the public-facing representation of a CSV import profile.
type ImportProfile struct {
	ID                uint
	Name              string
	CsvSeparator      string
	SkipRows          int
	DateColumn        string
	DateFormat        string
	DescriptionColumn string
	AmountColumn      string
	AmountMode        string
	CreditColumn      string
	DebitColumn       string
	CreatedAt         time.Time
	UpdatedAt         time.Time
}

func dbToProfile(in dbImportProfile) ImportProfile {
	return ImportProfile(in)
}

func (s *Store) CreateProfile(ctx context.Context, p ImportProfile) (uint, error) {
	if p.Name == "" {
		return 0, ValidationError("name cannot be empty")
	}
	if p.DateColumn == "" {
		return 0, ValidationError("date_column cannot be empty")
	}
	if p.DateFormat == "" {
		return 0, ValidationError("date_format cannot be empty")
	}
	if p.DescriptionColumn == "" {
		return 0, ValidationError("description_column cannot be empty")
	}
	amountMode := p.AmountMode
	if amountMode == "" {
		amountMode = "single"
	}
	switch amountMode {
	case "single":
		if p.AmountColumn == "" {
			return 0, ValidationError("amount_column cannot be empty")
		}
	case "split":
		if p.CreditColumn == "" {
			return 0, ValidationError("credit_column cannot be empty")
		}
		if p.DebitColumn == "" {
			return 0, ValidationError("debit_column cannot be empty")
		}
	default:
		return 0, ValidationError("invalid amount_mode: must be 'single' or 'split'")
	}

	csvSep := p.CsvSeparator
	if csvSep == "" {
		csvSep = ","
	}

	row := dbImportProfile{
		Name:              p.Name,
		CsvSeparator:      csvSep,
		SkipRows:          p.SkipRows,
		DateColumn:        p.DateColumn,
		DateFormat:        p.DateFormat,
		DescriptionColumn: p.DescriptionColumn,
		AmountColumn:      p.AmountColumn,
		AmountMode:        amountMode,
		CreditColumn:      p.CreditColumn,
		DebitColumn:       p.DebitColumn,
	}

	d := s.db.WithContext(ctx).Create(&row)
	if d.Error != nil {
		return 0, d.Error
	}
	return row.ID, nil
}

func (s *Store) GetProfile(ctx context.Context, id uint) (ImportProfile, error) {
	var row dbImportProfile
	d := s.db.WithContext(ctx).Where("id = ?", id).First(&row)
	if d.Error != nil {
		if errors.Is(d.Error, gorm.ErrRecordNotFound) {
			return ImportProfile{}, ErrProfileNotFound
		}
		return ImportProfile{}, d.Error
	}
	return dbToProfile(row), nil
}

func (s *Store) ListProfiles(ctx context.Context) ([]ImportProfile, error) {
	var rows []dbImportProfile
	d := s.db.WithContext(ctx).Order("id ASC").Find(&rows)
	if d.Error != nil {
		return nil, d.Error
	}

	profiles := make([]ImportProfile, 0, len(rows))
	for _, row := range rows {
		profiles = append(profiles, dbToProfile(row))
	}
	return profiles, nil
}

func (s *Store) UpdateProfile(ctx context.Context, id uint, p ImportProfile) error {
	if p.Name == "" {
		return ValidationError("name cannot be empty")
	}
	if p.DateColumn == "" {
		return ValidationError("date_column cannot be empty")
	}
	if p.DateFormat == "" {
		return ValidationError("date_format cannot be empty")
	}
	if p.DescriptionColumn == "" {
		return ValidationError("description_column cannot be empty")
	}

	amountMode := p.AmountMode
	if amountMode == "" {
		amountMode = "single"
	}
	switch amountMode {
	case "single":
		if p.AmountColumn == "" {
			return ValidationError("amount_column cannot be empty")
		}
	case "split":
		if p.CreditColumn == "" {
			return ValidationError("credit_column cannot be empty")
		}
		if p.DebitColumn == "" {
			return ValidationError("debit_column cannot be empty")
		}
	default:
		return ValidationError("invalid amount_mode: must be 'single' or 'split'")
	}

	csvSep := p.CsvSeparator
	if csvSep == "" {
		csvSep = ","
	}

	d := s.db.WithContext(ctx).Model(&dbImportProfile{}).Where("id = ?", id).
		Select("Name", "CsvSeparator", "SkipRows", "DateColumn", "DateFormat", "DescriptionColumn", "AmountColumn", "AmountMode", "CreditColumn", "DebitColumn").
		Updates(dbImportProfile{
			Name:              p.Name,
			CsvSeparator:      csvSep,
			SkipRows:          p.SkipRows,
			DateColumn:        p.DateColumn,
			DateFormat:        p.DateFormat,
			DescriptionColumn: p.DescriptionColumn,
			AmountColumn:      p.AmountColumn,
			AmountMode:        amountMode,
			CreditColumn:      p.CreditColumn,
			DebitColumn:       p.DebitColumn,
		})
	if d.Error != nil {
		return d.Error
	}
	if d.RowsAffected == 0 {
		return ErrProfileNotFound
	}
	return nil
}

func (s *Store) DeleteProfile(ctx context.Context, id uint) error {
	d := s.db.WithContext(ctx).Where("id = ?", id).Delete(&dbImportProfile{})
	if d.Error != nil {
		return d.Error
	}
	if d.RowsAffected == 0 {
		return ErrProfileNotFound
	}
	return nil
}

// Package toolsdata stores the saved cases of the financial tools.
package toolsdata

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"gorm.io/gorm"
)

// ValidationError represents a validation error for case study data.
type ValidationError string

func (v ValidationError) Error() string {
	return string(v)
}

var ErrCaseStudyNotFound = errors.New("case study not found")

// dbToolsData is the DB-internal representation of a case study.
type dbToolsData struct {
	ID                   uint   `gorm:"primarykey"`
	ToolType             string `gorm:"uniqueIndex:idx_tool_name;not null"`
	Name                 string `gorm:"uniqueIndex:idx_tool_name;not null"`
	Description          string
	ExpectedAnnualReturn float64
	Params               string // JSON string stored as TEXT in SQLite
	AttachmentID         *uint
	CreatedAt            time.Time
	UpdatedAt            time.Time
}

// CaseStudy is the public-facing representation of a tool case study.
type CaseStudy struct {
	ID                   uint
	ToolType             string
	Name                 string
	Description          string
	ExpectedAnnualReturn float64
	Params               json.RawMessage
	AttachmentID         *uint
	CreatedAt            time.Time
	UpdatedAt            time.Time
}

func dbToCaseStudy(in dbToolsData) CaseStudy {
	params := json.RawMessage(in.Params)
	if len(params) == 0 {
		params = json.RawMessage("{}")
	}
	return CaseStudy{
		ID:                   in.ID,
		ToolType:             in.ToolType,
		Name:                 in.Name,
		Description:          in.Description,
		ExpectedAnnualReturn: in.ExpectedAnnualReturn,
		Params:               params,
		AttachmentID:         in.AttachmentID,
		CreatedAt:            in.CreatedAt,
		UpdatedAt:            in.UpdatedAt,
	}
}

type Store struct {
	db *gorm.DB
}

func NewStore(db *gorm.DB) (*Store, error) {
	if db == nil {
		return nil, errors.New("db cannot be nil")
	}
	err := db.AutoMigrate(&dbToolsData{})
	if err != nil {
		return nil, fmt.Errorf("error running auto migrate: %w", err)
	}
	return &Store{db: db}, nil
}

// WithTx returns a copy of the store that runs its queries in tx. The original store is not changed.
func (s *Store) WithTx(tx *gorm.DB) *Store {
	bound := *s
	bound.db = tx
	return &bound
}

func (s *Store) Create(ctx context.Context, cs CaseStudy) (CaseStudy, error) {
	if cs.ToolType == "" {
		return CaseStudy{}, ValidationError("tool_type cannot be empty")
	}
	if cs.Name == "" {
		return CaseStudy{}, ValidationError("name cannot be empty")
	}

	row := dbToolsData{
		ToolType:             cs.ToolType,
		Name:                 cs.Name,
		Description:          cs.Description,
		ExpectedAnnualReturn: cs.ExpectedAnnualReturn,
		Params:               string(cs.Params),
	}
	d := s.db.WithContext(ctx).Create(&row)
	if d.Error != nil {
		return CaseStudy{}, d.Error
	}
	return dbToCaseStudy(row), nil
}

func (s *Store) Get(ctx context.Context, toolType string, id uint) (CaseStudy, error) {
	var row dbToolsData
	d := s.db.WithContext(ctx).Where("id = ? AND tool_type = ?", id, toolType).First(&row)
	if d.Error != nil {
		if errors.Is(d.Error, gorm.ErrRecordNotFound) {
			return CaseStudy{}, ErrCaseStudyNotFound
		}
		return CaseStudy{}, d.Error
	}
	return dbToCaseStudy(row), nil
}

func (s *Store) List(ctx context.Context, toolType string) ([]CaseStudy, error) {
	var rows []dbToolsData
	d := s.db.WithContext(ctx).Where("tool_type = ?", toolType).Order("id ASC").Find(&rows)
	if d.Error != nil {
		return nil, d.Error
	}
	result := make([]CaseStudy, 0, len(rows))
	for _, row := range rows {
		result = append(result, dbToCaseStudy(row))
	}
	return result, nil
}

func (s *Store) Update(ctx context.Context, toolType string, id uint, cs CaseStudy) (CaseStudy, error) {
	if cs.Name == "" {
		return CaseStudy{}, ValidationError("name cannot be empty")
	}

	d := s.db.WithContext(ctx).Model(&dbToolsData{}).Where("id = ? AND tool_type = ?", id, toolType).
		Select("Name", "Description", "ExpectedAnnualReturn", "Params").
		Updates(dbToolsData{
			Name:                 cs.Name,
			Description:          cs.Description,
			ExpectedAnnualReturn: cs.ExpectedAnnualReturn,
			Params:               string(cs.Params),
		})
	if d.Error != nil {
		return CaseStudy{}, d.Error
	}
	if d.RowsAffected == 0 {
		return CaseStudy{}, ErrCaseStudyNotFound
	}
	return s.Get(ctx, toolType, id)
}

func (s *Store) SetAttachmentID(ctx context.Context, toolType string, id uint, attID *uint) error {
	d := s.db.WithContext(ctx).Model(&dbToolsData{}).Where("id = ? AND tool_type = ?", id, toolType).
		Update("attachment_id", attID)
	if d.Error != nil {
		return d.Error
	}
	if d.RowsAffected == 0 {
		return ErrCaseStudyNotFound
	}
	return nil
}

func (s *Store) Delete(ctx context.Context, toolType string, id uint) error {
	d := s.db.WithContext(ctx).Where("id = ? AND tool_type = ?", id, toolType).Delete(&dbToolsData{})
	if d.Error != nil {
		return d.Error
	}
	if d.RowsAffected == 0 {
		return ErrCaseStudyNotFound
	}
	return nil
}

func (s *Store) ListAll(ctx context.Context) ([]CaseStudy, error) {
	var rows []dbToolsData
	d := s.db.WithContext(ctx).Order("id ASC").Find(&rows)
	if d.Error != nil {
		return nil, d.Error
	}
	result := make([]CaseStudy, 0, len(rows))
	for _, row := range rows {
		result = append(result, dbToCaseStudy(row))
	}
	return result, nil
}

func (s *Store) WipeData(ctx context.Context) error {
	return s.db.WithContext(ctx).Where("1 = 1").Delete(&dbToolsData{}).Error
}

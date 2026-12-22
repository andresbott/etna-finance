// Package papertrading stores scenarios of hypothetical trades on past dates, and values them with the market data. It
// stores no results: each request replays the trades, so a corrected price or a new split shows up at once.
package papertrading

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"gorm.io/gorm"
)

// ValidationError is a problem with the input, with a message for the user.
type ValidationError string

func (v ValidationError) Error() string { return string(v) }

var (
	ErrScenarioNotFound = errors.New("scenario not found")
	ErrTradeNotFound    = errors.New("trade not found")
)

type dbScenario struct {
	ID          uint   `gorm:"primaryKey"`
	Name        string `gorm:"uniqueIndex:idx_paper_scenario_name;not null"`
	Description string
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

func (dbScenario) TableName() string { return "db_paper_scenarios" }

type dbTrade struct {
	ID           uint `gorm:"primaryKey"`
	ScenarioID   uint `gorm:"index:idx_paper_trade_scenario;not null"`
	InstrumentID uint `gorm:"not null"`
	Type         string
	Date         time.Time
	Quantity     float64
	Price        float64
	CreatedAt    time.Time
	UpdatedAt    time.Time
}

func (dbTrade) TableName() string { return "db_paper_trades" }

type Scenario struct {
	ID                   uint
	Name, Description    string
	CreatedAt, UpdatedAt time.Time
}

// ScenarioUpdate holds the fields to change. A nil field stays as it is.
type ScenarioUpdate struct {
	Name, Description *string
}

type Store struct {
	db           *gorm.DB
	market       MarketData
	mainCurrency string
	now          func() time.Time
}

type Option func(*Store)

// WithClock replaces the clock that tells which day today is.
func WithClock(now func() time.Time) Option {
	return func(s *Store) { s.now = now }
}

func NewStore(db *gorm.DB, market MarketData, mainCurrency string, opts ...Option) (*Store, error) {
	if db == nil {
		return nil, errors.New("db cannot be nil")
	}
	if market == nil {
		return nil, errors.New("market data cannot be nil")
	}
	if err := db.AutoMigrate(&dbScenario{}, &dbTrade{}); err != nil {
		return nil, fmt.Errorf("failed to migrate paper trading: %w", err)
	}
	s := &Store{db: db, market: market, mainCurrency: mainCurrency, now: time.Now}
	for _, opt := range opts {
		opt(s)
	}
	return s, nil
}

// WithTx returns a copy of the store that runs its own queries in tx. The market data is not bound to tx.
func (s *Store) WithTx(tx *gorm.DB) *Store {
	bound := *s
	bound.db = tx
	return &bound
}

// today is the calendar day in the location of the clock.
func (s *Store) today() time.Time { return calendarDay(s.now()) }

// latestDay is the last day that is today somewhere on earth. The server does not know the time zone of the user.
func latestDay(now time.Time) time.Time { return calendarDay(now.UTC()).AddDate(0, 0, 1) }

// valueDay is the day on which to value the trades: today, or the day of a later trade of a user whose day began before
// the one of the server.
func (s *Store) valueDay(trades []Trade) time.Time {
	day := s.today()
	for _, t := range trades {
		if t.Date.After(day) {
			day = t.Date
		}
	}
	return day
}

// checkName returns the trimmed name. selfID is the scenario that may have the name already, or 0.
func (s *Store) checkName(ctx context.Context, name string, selfID uint) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return "", ValidationError("the name cannot be empty")
	}
	var count int64
	if err := s.db.WithContext(ctx).Model(&dbScenario{}).Where("name = ? AND id <> ?", name, selfID).Count(&count).Error; err != nil {
		return "", fmt.Errorf("failed to check the scenario name: %w", err)
	}
	if count > 0 {
		return "", ValidationError(fmt.Sprintf("a scenario with the name %q already exists", name))
	}
	return name, nil
}

func (s *Store) CreateScenario(ctx context.Context, name, description string) (Scenario, error) {
	name, err := s.checkName(ctx, name, 0)
	if err != nil {
		return Scenario{}, err
	}
	row := dbScenario{Name: name, Description: description}
	if err := s.db.WithContext(ctx).Create(&row).Error; err != nil {
		return Scenario{}, fmt.Errorf("failed to create scenario: %w", err)
	}
	return Scenario(row), nil
}

func (s *Store) getScenario(ctx context.Context, id uint) (Scenario, error) {
	var row dbScenario
	err := s.db.WithContext(ctx).First(&row, "id = ?", id).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return Scenario{}, ErrScenarioNotFound
	}
	if err != nil {
		return Scenario{}, fmt.Errorf("failed to get scenario %d: %w", id, err)
	}
	return Scenario(row), nil
}

func (s *Store) listScenarios(ctx context.Context) ([]Scenario, error) {
	var rows []dbScenario
	if err := s.db.WithContext(ctx).Order("id").Find(&rows).Error; err != nil {
		return nil, fmt.Errorf("failed to list scenarios: %w", err)
	}
	out := make([]Scenario, len(rows))
	for i, row := range rows {
		out[i] = Scenario(row)
	}
	return out, nil
}

func (s *Store) UpdateScenario(ctx context.Context, id uint, u ScenarioUpdate) (Scenario, error) {
	if _, err := s.getScenario(ctx, id); err != nil {
		return Scenario{}, err
	}
	changes := map[string]any{}
	if u.Name != nil {
		name, err := s.checkName(ctx, *u.Name, id)
		if err != nil {
			return Scenario{}, err
		}
		changes["name"] = name
	}
	if u.Description != nil {
		changes["description"] = *u.Description
	}
	if len(changes) > 0 {
		if err := s.db.WithContext(ctx).Model(&dbScenario{}).Where("id = ?", id).Updates(changes).Error; err != nil {
			return Scenario{}, fmt.Errorf("failed to update scenario %d: %w", id, err)
		}
	}
	return s.getScenario(ctx, id)
}

// DeleteScenario deletes a scenario and its trades.
func (s *Store) DeleteScenario(ctx context.Context, id uint) error {
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		res := tx.Where("id = ?", id).Delete(&dbScenario{})
		if res.Error != nil {
			return fmt.Errorf("failed to delete scenario %d: %w", id, res.Error)
		}
		if res.RowsAffected == 0 {
			return ErrScenarioNotFound
		}
		if err := tx.Where("scenario_id = ?", id).Delete(&dbTrade{}).Error; err != nil {
			return fmt.Errorf("failed to delete the trades of scenario %d: %w", id, err)
		}
		return nil
	})
}

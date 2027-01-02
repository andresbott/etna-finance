// Package appsettings stores the settings that the user can change while etna runs: the optional features and the date
// format.
package appsettings

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// ValidationError says that a setting has a value that is not allowed.
type ValidationError string

func (v ValidationError) Error() string { return string(v) }

// The keys of the features that the data or another feature can require.
const (
	FeatureRsu         = "rsu"
	FeatureInstruments = "investmentInstruments"
)

const (
	reasonRestrictedStock = "there are restricted stock accounts"
	reasonVestOrForfeit   = "there are vest or forfeit transactions"
	reasonInvestment      = "there are investment accounts"
	reasonRsu             = "RSU needs it"
	reasonPaperTrading    = "paper trading needs it"
)

// RequiredError says that a feature cannot be turned off.
type RequiredError struct {
	Feature string
	Reason  string
}

func (e *RequiredError) Error() string {
	return fmt.Sprintf("%s cannot be turned off: %s", e.Feature, e.Reason)
}

// Settings holds the value of every setting.
type Settings struct {
	DateFormat            string
	InvestmentInstruments bool
	Rsu                   bool
	FinancialSimulator    bool
	TaxSimulator          bool
	PaperTrading          bool
	PensionSimulator      bool
	MortgageSimulator     bool
}

// Update holds the settings to change. A nil field stays as it is.
type Update struct {
	DateFormat            *string
	InvestmentInstruments *bool
	Rsu                   *bool
	FinancialSimulator    *bool
	TaxSimulator          *bool
	PaperTrading          *bool
	PensionSimulator      *bool
	MortgageSimulator     *bool
}

// State is what applies now.
type State struct {
	// Settings are the choices of the user, with all required features on.
	Settings Settings
	// Required maps each feature that cannot be turned off now to the reason.
	Required map[string]string
}

// DataUsage says which stored data needs an optional feature.
type DataUsage struct {
	RestrictedStock bool // a restricted stock account exists
	Investment      bool // an investment account exists
	VestOrForfeit   bool // a vest or forfeit transaction exists
}

// DataSource looks up the data that needs an optional feature.
type DataSource interface {
	DataUsage(ctx context.Context) (DataUsage, error)
}

// settingsID is the ID of the only row.
const settingsID = 1

type dbSettings struct {
	ID                    uint `gorm:"primaryKey"`
	DateFormat            string
	InvestmentInstruments bool
	Rsu                   bool
	FinancialSimulator    bool
	TaxSimulator          bool
	PaperTrading          bool
	PensionSimulator      bool
	MortgageSimulator     bool
}

func (dbSettings) TableName() string { return "app_settings" }

func toRow(s Settings) dbSettings {
	return dbSettings{
		ID: settingsID, DateFormat: s.DateFormat, InvestmentInstruments: s.InvestmentInstruments, Rsu: s.Rsu,
		FinancialSimulator: s.FinancialSimulator, TaxSimulator: s.TaxSimulator, PaperTrading: s.PaperTrading,
		PensionSimulator: s.PensionSimulator, MortgageSimulator: s.MortgageSimulator,
	}
}

func fromRow(r dbSettings) Settings {
	return Settings{
		DateFormat: r.DateFormat, InvestmentInstruments: r.InvestmentInstruments, Rsu: r.Rsu,
		FinancialSimulator: r.FinancialSimulator, TaxSimulator: r.TaxSimulator, PaperTrading: r.PaperTrading,
		PensionSimulator: r.PensionSimulator, MortgageSimulator: r.MortgageSimulator,
	}
}

// Store holds the choices of the user in the database. Call Init before the first read.
type Store struct {
	db   *gorm.DB
	data DataSource
}

func NewStore(db *gorm.DB, data DataSource) (*Store, error) {
	if db == nil {
		return nil, errors.New("db cannot be nil")
	}
	if data == nil {
		return nil, errors.New("data source cannot be nil")
	}
	if err := db.AutoMigrate(&dbSettings{}); err != nil {
		return nil, fmt.Errorf("error running auto migrate: %w", err)
	}
	return &Store{db: db, data: data}, nil
}

// WithTx returns a copy of the store that runs its queries in tx. The original store is not changed.
func (s *Store) WithTx(tx *gorm.DB) *Store {
	bound := *s
	bound.db = tx
	return &bound
}

// Init stores the initial settings, unless the database has settings already: then it does not even check them. It reports
// whether it stored them.
func (s *Store) Init(ctx context.Context, initial Settings) (created bool, err error) {
	var stored int64
	if err := s.db.WithContext(ctx).Model(&dbSettings{}).Count(&stored).Error; err != nil {
		return false, err
	}
	if stored > 0 {
		return false, nil
	}
	if err := ValidateDateFormat(initial.DateFormat); err != nil {
		return false, err
	}
	row := toRow(initial)
	res := s.db.WithContext(ctx).Clauses(clause.OnConflict{DoNothing: true}).Create(&row)
	return res.RowsAffected > 0, res.Error
}

// Get returns the settings that apply now.
func (s *Store) Get(ctx context.Context) (State, error) {
	stored, err := s.Export(ctx)
	if err != nil {
		return State{}, err
	}
	usage, err := s.data.DataUsage(ctx)
	if err != nil {
		return State{}, fmt.Errorf("check the data that needs a feature: %w", err)
	}
	return resolve(stored, usage), nil
}

// resolve turns on the required features. RSU comes first, because it requires the instruments.
func resolve(s Settings, usage DataUsage) State {
	required := map[string]string{}
	switch {
	case usage.RestrictedStock:
		required[FeatureRsu] = reasonRestrictedStock
	case usage.VestOrForfeit:
		required[FeatureRsu] = reasonVestOrForfeit
	}
	s.Rsu = s.Rsu || required[FeatureRsu] != ""

	switch {
	case s.Rsu:
		required[FeatureInstruments] = reasonRsu
	case usage.Investment:
		required[FeatureInstruments] = reasonInvestment
	case s.PaperTrading:
		required[FeatureInstruments] = reasonPaperTrading
	}
	s.InvestmentInstruments = s.InvestmentInstruments || required[FeatureInstruments] != ""
	return State{Settings: s, Required: required}
}

// Update changes the given settings and returns the ones that apply then. It changes nothing and returns a
// *RequiredError if it would turn off a required feature.
func (s *Store) Update(ctx context.Context, u Update) (State, error) {
	if u.DateFormat != nil {
		if err := ValidateDateFormat(*u.DateFormat); err != nil {
			return State{}, err
		}
	}
	// Before the transaction: the data source reads with another connection.
	usage, err := s.data.DataUsage(ctx)
	if err != nil {
		return State{}, fmt.Errorf("check the data that needs a feature: %w", err)
	}

	var state State
	err = s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// The write comes first: in SQLite, a transaction that starts with a read can fail at its first write.
		if changes := u.columns(); len(changes) > 0 {
			if err := tx.Model(&dbSettings{}).Where("id = ?", settingsID).Updates(changes).Error; err != nil {
				return err
			}
		}
		stored, err := s.WithTx(tx).Export(ctx)
		if err != nil {
			return err
		}
		state = resolve(stored, usage)
		return u.checkRequired(state.Required)
	})
	if err != nil {
		return State{}, err
	}
	return state, nil
}

// columns returns the new values of the fields that are set.
func (u Update) columns() map[string]any {
	changes := map[string]any{}
	if u.DateFormat != nil {
		changes["DateFormat"] = *u.DateFormat
	}
	for field, value := range map[string]*bool{
		"InvestmentInstruments": u.InvestmentInstruments,
		"Rsu":                   u.Rsu,
		"FinancialSimulator":    u.FinancialSimulator,
		"TaxSimulator":          u.TaxSimulator,
		"PaperTrading":          u.PaperTrading,
		"PensionSimulator":      u.PensionSimulator,
		"MortgageSimulator":     u.MortgageSimulator,
	} {
		if value != nil {
			changes[field] = *value
		}
	}
	return changes
}

func (u Update) checkRequired(required map[string]string) error {
	for _, f := range []struct {
		key   string
		value *bool
	}{{FeatureRsu, u.Rsu}, {FeatureInstruments, u.InvestmentInstruments}} {
		if reason := required[f.key]; reason != "" && f.value != nil && !*f.value {
			return &RequiredError{Feature: f.key, Reason: reason}
		}
	}
	return nil
}

// Export returns the choices of the user, without the features that only the data requires.
func (s *Store) Export(ctx context.Context) (Settings, error) {
	var row dbSettings
	if err := s.db.WithContext(ctx).First(&row, settingsID).Error; err != nil {
		return Settings{}, fmt.Errorf("read the settings: %w", err)
	}
	return fromRow(row), nil
}

// Restore replaces the choices of the user.
func (s *Store) Restore(ctx context.Context, in Settings) error {
	if err := ValidateDateFormat(in.DateFormat); err != nil {
		return err
	}
	row := toRow(in)
	return s.db.WithContext(ctx).Save(&row).Error
}

// dateFormatRegex matches three of the tokens YYYY, YY, MM and DD, with one of - / . between them.
var dateFormatRegex = regexp.MustCompile(`^(YYYY|YY|MM|DD)([-/.](YYYY|YY|MM|DD)){2}$`)

// ValidateDateFormat checks a date format such as YYYY-MM-DD or DD/MM/YY.
func ValidateDateFormat(format string) error {
	if !dateFormatRegex.MatchString(format) {
		return ValidationError(fmt.Sprintf("invalid date format %q: must use tokens YYYY, YY, MM, DD separated by - / or . (e.g. YYYY-MM-DD, DD/MM/YYYY)", format))
	}
	if !strings.Contains(format, "YY") || !strings.Contains(format, "MM") || !strings.Contains(format, "DD") {
		return ValidationError(fmt.Sprintf("invalid date format %q: must contain year (YYYY or YY), month (MM) and day (DD)", format))
	}
	return nil
}

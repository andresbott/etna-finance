package papertrading

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"time"

	"gorm.io/gorm"
)

// CopyRequest describes a copy of a scenario. Replace maps instruments of the scenario to the ones of the copy.
type CopyRequest struct {
	Name, Description string
	Replace           map[uint]uint
}

// MissingRateError means that an amount cannot be converted.
type MissingRateError struct {
	Currency string
	Date     time.Time
}

func (e *MissingRateError) Error() string {
	return fmt.Sprintf("no exchange rate for %s on or before %s", e.Currency, e.Date.Format(time.DateOnly))
}

// CopyScenario creates a scenario with the trades of another one. A buy of a replaced instrument keeps its amount, and a
// sell keeps the fraction of the shares that it sold. Both take the price of the new instrument. It creates nothing when
// a price or a rate is missing.
func (s *Store) CopyScenario(ctx context.Context, id uint, req CopyRequest) (Scenario, error) {
	trades, err := s.ListTrades(ctx, id)
	if err != nil {
		return Scenario{}, err
	}
	name, err := s.checkName(ctx, req.Name, 0)
	if err != nil {
		return Scenario{}, err
	}
	if err := checkReplace(req.Replace, instrumentIDs(trades)); err != nil {
		return Scenario{}, err
	}

	copied := slices.DeleteFunc(slices.Clone(trades), func(t Trade) bool {
		_, replaced := req.Replace[t.InstrumentID]
		return replaced
	})
	l := s.newLoader()
	for _, oldID := range slices.Sorted(maps.Keys(req.Replace)) {
		converted, err := s.replaceInstrument(ctx, l, tradesOf(trades, oldID), oldID, req.Replace[oldID])
		if err != nil {
			return Scenario{}, s.nameOversold(ctx, err)
		}
		copied = append(copied, converted...)
	}
	sortTrades(copied)
	return s.insertScenario(ctx, Scenario{Name: name, Description: req.Description}, copied)
}

// insertScenario stores a new scenario with its trades, which get new IDs in the order of the slice.
func (s *Store) insertScenario(ctx context.Context, sc Scenario, trades []Trade) (Scenario, error) {
	row := dbScenario{Name: sc.Name, Description: sc.Description}
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(&row).Error; err != nil {
			return fmt.Errorf("failed to create scenario: %w", err)
		}
		if len(trades) == 0 {
			return nil
		}
		rows := make([]dbTrade, len(trades))
		for i, t := range trades {
			t.ID, t.ScenarioID = 0, row.ID
			rows[i] = tradeToDB(t)
		}
		if err := tx.CreateInBatches(&rows, 200).Error; err != nil {
			return fmt.Errorf("failed to create the trades of a scenario: %w", err)
		}
		return nil
	})
	return Scenario(row), err
}

func checkReplace(replace map[uint]uint, present []uint) error {
	targets := map[uint]bool{}
	for oldID, newID := range replace {
		if !slices.Contains(present, oldID) {
			return ValidationError("an instrument to replace is not in the scenario")
		}
		if slices.Contains(present, newID) {
			return ValidationError("a new instrument is in the scenario already")
		}
		if targets[newID] {
			return ValidationError("two instruments cannot get the same replacement")
		}
		targets[newID] = true
	}
	return nil
}

// replaceInstrument converts the trades of one instrument into trades of another one.
func (s *Store) replaceInstrument(ctx context.Context, l *loader, trades []Trade, oldID, newID uint) ([]Trade, error) {
	source, err := l.get(ctx, oldID)
	if err != nil {
		return nil, err
	}
	target, err := l.get(ctx, newID)
	if err != nil {
		return nil, err
	}
	if source.deleted || target.deleted {
		return nil, ValidationError("a deleted instrument cannot be replaced or be a replacement")
	}
	fractions, err := sellFractions(trades, source.factor)
	if err != nil {
		return nil, err
	}

	sorted := slices.Clone(trades)
	sortTrades(sorted)
	r := replayer{factor: target.factor} // follows the shares of the new instrument
	out := make([]Trade, len(sorted))
	for i, t := range sorted {
		t.InstrumentID = newID
		if t.Type == Buy {
			amount, err := convertAmount(source, target, t)
			if err != nil {
				return nil, err
			}
			quantity, q, err := fill(target.closes, target.Symbol, amount, t.Date)
			if err != nil {
				return nil, err
			}
			t.Date, t.Quantity, t.Price = q.Date, quantity, q.Value
		} else {
			q, err := quoteFrom(target.closes, target.Symbol, t.Date)
			if err != nil {
				return nil, err
			}
			t.Date, t.Quantity, t.Price = q.Date, fractions[t.ID]*r.held(q.Date), q.Value
		}
		if err := r.apply(t); err != nil {
			return nil, err
		}
		out[i] = t
	}
	return out, nil
}

// convertAmount returns the amount of a trade of source in the currency of target, with the rates of the trade date.
func convertAmount(source, target *marketSeries, t Trade) (float64, error) {
	if source.Currency == target.Currency {
		return t.Amount(), nil
	}
	amount := t.Amount()
	from, found := source.rate(t.Date)
	if !found {
		return 0, &MissingRateError{Currency: source.Currency, Date: t.Date}
	}
	to, found := target.rate(t.Date)
	if !found {
		return 0, &MissingRateError{Currency: target.Currency, Date: t.Date}
	}
	return amount / from.Value * to.Value, nil
}

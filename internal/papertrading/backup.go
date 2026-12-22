package papertrading

import (
	"context"
	"fmt"
	"slices"
	"time"

	"gorm.io/gorm"
)

// ScenarioTrades is a scenario with all of its trades, for a backup.
type ScenarioTrades struct {
	Scenario Scenario
	Trades   []Trade // the oldest first
}

// ValidNumber reports whether a quantity or a price is in the range that the store accepts.
func ValidNumber(v float64) bool { return validNumber(v) }

// ValidDate reports whether a stored trade can have the date.
func ValidDate(date time.Time) bool {
	return !date.Before(oldestDate) && !date.After(latestDay(time.Now()))
}

// Export returns all scenarios, by ID.
func (s *Store) Export(ctx context.Context) ([]ScenarioTrades, error) {
	scenarios, err := s.listScenarios(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]ScenarioTrades, len(scenarios))
	for i, sc := range scenarios {
		trades, err := listTradesOf(ctx, s.db, sc.ID)
		if err != nil {
			return nil, err
		}
		slices.Reverse(trades)
		out[i] = ScenarioTrades{Scenario: sc, Trades: trades}
	}
	return out, nil
}

// Restore creates a scenario of a backup with new IDs. It does not check that the sells have enough shares: a split that
// came later can leave a stored sell without them, and the user must get such a scenario back.
func (s *Store) Restore(ctx context.Context, in ScenarioTrades) error {
	_, err := s.insertScenario(ctx, in.Scenario, in.Trades)
	return err
}

// WipeData deletes all scenarios and trades.
func (s *Store) WipeData(ctx context.Context) error {
	all := s.db.WithContext(ctx).Session(&gorm.Session{AllowGlobalUpdate: true})
	if err := all.Delete(&dbTrade{}).Error; err != nil {
		return fmt.Errorf("failed to delete the paper trades: %w", err)
	}
	if err := all.Delete(&dbScenario{}).Error; err != nil {
		return fmt.Errorf("failed to delete the paper trading scenarios: %w", err)
	}
	return nil
}

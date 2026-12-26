package marketdata

import (
	"context"
	"fmt"
	"time"
)

// Retention is how long each kind of series keeps its records. Maintenance deletes the older ones.
type Retention struct {
	Price time.Duration
	EPS   time.Duration
	FX    time.Duration
}

// DefaultRetention keeps every kind of series for 10 years.
func DefaultRetention() Retention {
	const tenYears = 10 * 365 * 24 * time.Hour
	return Retention{Price: tenYears, EPS: tenYears, FX: tenYears}
}

// Option changes a setting of the store, see NewStore.
type Option func(*Store)

// WithRetention sets how long the series keep their records. NewStore applies it to the existing series too.
func WithRetention(r Retention) Option {
	return func(s *Store) { s.retention = r }
}

// PriceRetentionStart returns the first day whose prices the cleanup keeps completely. The cleanup deletes by time, so
// it can already delete a price of the day before.
func (s *Store) PriceRetentionStart(now time.Time) time.Time {
	return utcDay(now.Add(-s.retention.Price)).AddDate(0, 0, 1)
}

// syncRetention gives every existing series the retention of the store.
func (s *Store) syncRetention(ctx context.Context) error {
	all, err := s.store.ListSeries(ctx)
	if err != nil {
		return fmt.Errorf("list series: %w", err)
	}
	byType := map[string]time.Duration{typePrice: s.retention.Price, typeEPS: s.retention.EPS, typeFX: s.retention.FX}
	for _, series := range all {
		want, known := byType[series.Labels[labelType]]
		if !known || series.Retention == want {
			continue
		}
		// Keep the listed fields and labels: DefineSeries deletes the ones that the definition lacks.
		series.Retention = want
		if err := s.store.DefineSeries(ctx, series); err != nil {
			return fmt.Errorf("set retention of %q: %w", series.Name, err)
		}
	}
	return nil
}

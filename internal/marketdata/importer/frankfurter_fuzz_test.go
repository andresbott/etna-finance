package importer

import (
	"bytes"
	"math"
	"testing"
	"time"
)

// FuzzParseFrankfurterRates checks that every point has a valid rate and its own day inside the range [start, end), in
// ascending order.
func FuzzParseFrankfurterRates(f *testing.F) {
	for _, input := range []string{frankfurterRangeBody, `[]`, `{}`, `[{"date":"x"}]`} {
		f.Add([]byte(input))
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		points, err := parseFrankfurterRates(bytes.NewReader(data), "USD", frankfurterStart, frankfurterEnd)
		if err != nil {
			return
		}
		for i, p := range points {
			if !(p.Rate > 0) || math.IsInf(p.Rate, 0) {
				t.Errorf("point %d has the rate %v", i, p.Rate)
			}
			if p.Time.Before(frankfurterStart) || !p.Time.Before(frankfurterEnd) {
				t.Errorf("point %d is outside the range: %v", i, p.Time)
			}
			if p.Time.Location() != time.UTC || !p.Time.Equal(p.Time.Truncate(24*time.Hour)) {
				t.Errorf("point %d is not at 00:00 UTC: %v", i, p.Time)
			}
			if i > 0 && p.Time.Before(points[i-1].Time) {
				t.Errorf("point %d (%v) is before the one before it", i, p.Time)
			}
		}
	})
}

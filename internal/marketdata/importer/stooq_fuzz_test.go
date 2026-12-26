package importer

import (
	"bytes"
	"math"
	"testing"
	"time"
)

// FuzzParseStooq checks that every point of a parsed file has valid prices and its own day, in ascending order and not
// in the future.
func FuzzParseStooq(f *testing.F) {
	for _, input := range stooqInputs {
		f.Add([]byte(input))
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		file, err := ParseStooq(bytes.NewReader(data), stooqNow)
		if err != nil {
			return
		}
		if len(file.Points) == 0 {
			t.Fatal("a file without an error has no points")
		}
		for i, p := range file.Points {
			for _, price := range []float64{p.Open, p.High, p.Low, p.Close} {
				if !(price > 0) || math.IsInf(price, 0) {
					t.Errorf("point %d has the price %v", i, price)
				}
			}
			if !(p.Volume >= 0) || math.IsInf(p.Volume, 0) {
				t.Errorf("point %d has the volume %v", i, p.Volume)
			}
			if p.Time.Location() != time.UTC || !p.Time.Equal(p.Time.Truncate(24*time.Hour)) {
				t.Errorf("point %d is not at 00:00 UTC: %v", i, p.Time)
			}
			if p.Time.After(stooqNow) {
				t.Errorf("point %d is in the future: %v", i, p.Time)
			}
			if i > 0 && !p.Time.After(file.Points[i-1].Time) {
				t.Errorf("point %d (%v) is not after the one before", i, p.Time)
			}
		}
	})
}

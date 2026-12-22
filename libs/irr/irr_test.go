package irr

import (
	"math"
	"testing"
)

func TestRate(t *testing.T) {
	tests := []struct {
		name  string
		flows []Flow
		want  float64
		found bool
	}{
		{"one year", []Flow{{0, -100}, {1, 110}}, 0.10, true},
		{"half a year", []Flow{{0, -100}, {0.5, 105}}, 0.1025, true},
		{"two payments", []Flow{{0, -1000}, {1, -1000}, {2, 2310}}, 0.10, true},
		{"loss", []Flow{{0, -100}, {1, 90}}, -0.10, true},
		{"only money put in", []Flow{{0, -100}}, 0, false},
		{"nothing comes back", []Flow{{0, -100}, {1, 0}}, 0, false},
		{"two centuries that never pay off", []Flow{{0, -100}, {100, -100}, {150, 1e-9}, {200, -100}}, 0, false},
		{"no flows", nil, 0, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, found := Rate(tc.flows)
			if found != tc.found || math.Abs(got-tc.want) > 1e-6 {
				t.Errorf("got %v, %v, want %v, %v", got, found, tc.want, tc.found)
			}
		})
	}
}

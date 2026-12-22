// Package irr calculates the internal rate of return: the yearly rate at which a series of cash flows is worth nothing
// today.
package irr

import "math"

// Flow is an amount of money at a time. The amount is negative for money put in and positive for money taken out.
type Flow struct {
	Years  float64 // years from the start
	Amount float64
}

// grid holds the rates to look for a sign change between. Flows that change sign more than once can have several rates of
// return; the one closest to 0 is the one that means something.
var grid = []float64{
	-0.9999, -0.99, -0.9, -0.75, -0.5, -0.35, -0.2, -0.1, -0.05, -0.02, 0, 0.02, 0.05, 0.1, 0.2,
	0.35, 0.5, 0.75, 1, 2, 5, 10, 100, 1000,
}

const (
	maxRounds = 200
	precision = 1e-12
)

// Rate returns the internal rate of return as a fraction: 0.1 is 10% a year. The bool is false when no rate makes the
// flows worth zero: when nothing is both put in and taken out, or when almost nothing comes back.
func Rate(flows []Flow) (float64, bool) {
	var in, out bool
	for _, f := range flows {
		in = in || f.Amount < 0
		out = out || f.Amount > 0
	}
	if !in || !out {
		return 0, false
	}

	lo, hi, found := bracket(flows)
	if !found {
		return 0, false
	}
	valueLo := presentValue(flows, lo)
	for range maxRounds {
		if hi-lo <= precision {
			break
		}
		mid := (lo + hi) / 2
		valueMid := presentValue(flows, mid)
		if valueLo*valueMid <= 0 {
			hi = mid
		} else {
			lo, valueLo = mid, valueMid
		}
	}
	return (lo + hi) / 2, true
}

func presentValue(flows []Flow, rate float64) float64 {
	sum := 0.0
	for _, f := range flows {
		sum += f.Amount / math.Pow(1+rate, f.Years)
	}
	return sum
}

// bracket returns the two rates of the grid with the sign change closest to 0 between them.
func bracket(flows []Flow) (lo, hi float64, found bool) {
	best := math.Inf(1)
	for i := range len(grid) - 1 {
		a, b := grid[i], grid[i+1]
		if !(presentValue(flows, a)*presentValue(flows, b) <= 0) { // also skips NaN, from an overflow over many years
			continue
		}
		if distance := math.Min(math.Abs(a), math.Abs(b)); distance < best {
			best, lo, hi, found = distance, a, b, true
		}
	}
	return lo, hi, found
}

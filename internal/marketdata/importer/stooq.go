package importer

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"
)

// ErrStooqFormat is returned (wrapped) by ParseStooq when the input has no usable Stooq data. Test for it with errors.Is.
var ErrStooqFormat = errors.New("not a Stooq daily file")

// StooqRowError is a row of a Stooq file that was skipped.
type StooqRowError struct {
	Line int // 1-based line of the file
	Msg  string
}

// StooqFile is the content of a Stooq daily file. Its prices are adjusted for the splits up to the last day.
type StooqFile struct {
	Ticker string          // of the first valid row, for example ADBE.US
	Points []PricePoint    // sorted by date, at 00:00 UTC
	Errors []StooqRowError // broken rows, in file order
}

const (
	stooqHeader     = "<TICKER>,<PER>,<DATE>,<TIME>,<OPEN>,<HIGH>,<LOW>,<CLOSE>,<VOL>,<OPENINT>"
	stooqColumns    = 10
	stooqDateLayout = "20060102"
	// stooqMaxValue is the limit of a price or a volume. The conversion with real splits cannot overflow below it, but
	// one with an absurd stored split ratio still can.
	stooqMaxValue = 1e18
)

// ParseStooq reads a Stooq daily file. It skips a broken row and reports it. The first row of a repeated date wins, and
// a row dated after the UTC day of now is broken.
func ParseStooq(r io.Reader, now time.Time) (StooqFile, error) {
	// Not encoding/csv: one unclosed quote would swallow all rows after it.
	scanner := bufio.NewScanner(r)
	if !scanner.Scan() {
		if err := scanner.Err(); err != nil {
			return StooqFile{}, stooqReadError(err)
		}
		return StooqFile{}, fmt.Errorf("%w: the file is empty", ErrStooqFormat)
	}
	if scanner.Text() != stooqHeader {
		return StooqFile{}, fmt.Errorf("%w: the first line is not the header", ErrStooqFormat)
	}

	var file StooqFile
	seen := map[time.Time]bool{}
	for line := 2; scanner.Scan(); line++ {
		text := scanner.Text()
		if strings.TrimSpace(text) == "" {
			continue
		}
		ticker, point, err := parseStooqRow(text)
		if err == nil && point.Time.After(now) { // the point is at 00:00 UTC, so a point of today is not after now
			err = errors.New("the date is in the future")
		}
		if err == nil && seen[point.Time] {
			err = errors.New("the date is repeated")
		}
		if err != nil {
			file.Errors = append(file.Errors, StooqRowError{Line: line, Msg: err.Error()})
			continue
		}
		if len(file.Points) == 0 {
			file.Ticker = ticker
		}
		seen[point.Time] = true
		file.Points = append(file.Points, point)
	}
	if err := scanner.Err(); err != nil {
		return StooqFile{}, stooqReadError(err)
	}
	if len(file.Points) == 0 {
		return StooqFile{}, fmt.Errorf("%w: no valid row", ErrStooqFormat)
	}
	slices.SortFunc(file.Points, func(a, b PricePoint) int { return a.Time.Compare(b.Time) })
	return file, nil
}

// stooqReadError returns ErrStooqFormat for a line that is too long, and another error of the reader as it is.
func stooqReadError(err error) error {
	if errors.Is(err, bufio.ErrTooLong) {
		return fmt.Errorf("%w: a line is too long", ErrStooqFormat)
	}
	return err
}

// parseStooqRow reads one line like "ADBE.US,D,20050524,000000,31.46,32.5,31.27,32.42,6500139,0".
func parseStooqRow(text string) (ticker string, point PricePoint, err error) {
	cols := strings.Split(text, ",")
	if len(cols) != stooqColumns {
		return "", PricePoint{}, fmt.Errorf("the row has %d columns, not %d", len(cols), stooqColumns)
	}
	if cols[1] != "D" {
		return "", PricePoint{}, errors.New("the period is not D (daily)")
	}
	day, err := time.Parse(stooqDateLayout, cols[2])
	if err != nil {
		return "", PricePoint{}, errors.New("the date is not a valid YYYYMMDD date")
	}
	var prices [4]float64
	for i, name := range []string{"open", "high", "low", "close"} {
		v, err := strconv.ParseFloat(cols[4+i], 64)
		if err != nil || !isFinite(v) || v <= 0 {
			return "", PricePoint{}, fmt.Errorf("the %s price is not a number above 0", name)
		}
		if v > stooqMaxValue {
			return "", PricePoint{}, fmt.Errorf("the %s price is too large", name)
		}
		prices[i] = v
	}
	volume, err := strconv.ParseFloat(cols[8], 64)
	if err != nil || !isFinite(volume) || volume < 0 {
		return "", PricePoint{}, errors.New("the volume is not a number of 0 or more")
	}
	if volume > stooqMaxValue {
		return "", PricePoint{}, errors.New("the volume is too large")
	}
	return cols[0], PricePoint{
		Time: day, Open: prices[0], High: prices[1], Low: prices[2], Close: prices[3], Volume: volume,
	}, nil
}

func isFinite(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0)
}

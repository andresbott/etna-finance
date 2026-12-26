package importer

import (
	"bufio"
	"errors"
	"io"
	"strings"
	"testing"
	"testing/iotest"
	"time"

	"github.com/google/go-cmp/cmp"
)

const (
	stooqTestHeader = "<TICKER>,<PER>,<DATE>,<TIME>,<OPEN>,<HIGH>,<LOW>,<CLOSE>,<VOL>,<OPENINT>"
	stooqRow23      = "ADBE.US,D,20050523,000000,30.9,31.8,30.8,31.5,5393842.5,0"
	stooqRow24      = "ADBE.US,D,20050524,000000,31.46,32.5,31.27,32.42,6500139,0"
)

// stooqNow is the time of the import in the tests. In its own zone the next day has begun, but only the UTC day counts.
var stooqNow = time.Date(2005, 5, 25, 1, 0, 0, 0, time.FixedZone("CEST", 2*60*60))

// stooqInputs are the files of TestParseStooq by the name of the case. They are the seeds of FuzzParseStooq too.
var stooqInputs = map[string]string{
	"valid":               stooqTestHeader + "\n" + stooqRow24 + "\n" + stooqRow23 + "\n",
	"crlf_and_blank_line": stooqTestHeader + "\r\n" + stooqRow24 + "\r\n\r\n" + stooqRow23 + "\r\n",
	"broken_rows": strings.Join([]string{
		stooqTestHeader,
		stooqRow23,
		"ADBE.US,W,20050520,000000,1,1,1,1,1,0",
		"ADBE.US,D,20051301,000000,1,1,1,1,1,0",
		"ADBE.US,D,20050520,000000,1,1,1,0,1,0",
		"ADBE.US,D,20050520,000000,1,1,-1,1,1,0",
		"ADBE.US,D,20050520,000000,NaN,1,1,1,1,0",
		"ADBE.US,D,20050520,000000,1,1,1,1,-1,0",
		"ADBE.US,D,20050520,000000,1,1,1,1,1",
		"ADBE.US,D,20050523,000000,1,1,1,1,1,0",
		"ADBE.US,D,20050520,000000,1,Inf,1,1,1,0",
		"ADBE.US,D,20050520,000000,1,1,1,1,Inf,0",
		"ADBE.US,D,20050520,000000,1,1,1,x,1,0",
		stooqRow24,
	}, "\n"),
	"unclosed_quote": strings.Join([]string{
		stooqTestHeader,
		`ADBE.US,D,20050520,000000,"31.46,32.5,31.27,32.42,6500139,0`,
		stooqRow23,
		stooqRow24,
	}, "\n"),
	"future_date": strings.Join([]string{
		stooqTestHeader,
		stooqRow23,
		stooqRow24, // the UTC day of stooqNow
		"ADBE.US,D,20050525,000000,1,1,1,1,1,0",
		"ADBE.US,D,20620524,000000,1,1,1,1,1,0",
	}, "\n"),
	"too_large": strings.Join([]string{
		stooqTestHeader,
		"ADBE.US,D,20050520,000000,1,1,1,1e308,1,0",
		"ADBE.US,D,20050520,000000,1,1,1,1,1e308,0",
		stooqRow23,
		stooqRow24,
	}, "\n"),
	"no_header":     stooqRow23 + "\n" + stooqRow24 + "\n",
	"empty":         "",
	"no_valid_rows": stooqTestHeader + "\nADBE.US,W,20050520,000000,1,1,1,1,1,0\n",
	"line_too_long": stooqTestHeader + "\n" + stooqRow23 + "\n" + strings.Repeat("x", bufio.MaxScanTokenSize+1) + "\n",
}

func TestParseStooq(t *testing.T) {
	points := []PricePoint{
		{Time: time.Date(2005, 5, 23, 0, 0, 0, 0, time.UTC), Open: 30.9, High: 31.8, Low: 30.8, Close: 31.5, Volume: 5393842.5},
		{Time: time.Date(2005, 5, 24, 0, 0, 0, 0, time.UTC), Open: 31.46, High: 32.5, Low: 31.27, Close: 32.42, Volume: 6500139},
	}
	cases := []struct {
		name       string
		errorLines []int
		wantErr    error
	}{
		{name: "valid"},
		{name: "crlf_and_blank_line"},
		{name: "broken_rows", errorLines: []int{3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13}},
		{name: "unclosed_quote", errorLines: []int{2}},
		{name: "future_date", errorLines: []int{4, 5}},
		{name: "too_large", errorLines: []int{2, 3}},
		{name: "no_header", wantErr: ErrStooqFormat},
		{name: "empty", wantErr: ErrStooqFormat},
		{name: "no_valid_rows", wantErr: ErrStooqFormat},
		{name: "line_too_long", wantErr: ErrStooqFormat},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ParseStooq(strings.NewReader(stooqInputs[tc.name]), stooqNow)
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("err = %v, want %v", err, tc.wantErr)
			}
			if tc.wantErr != nil {
				return
			}
			if got.Ticker != "ADBE.US" {
				t.Errorf("ticker = %q, want ADBE.US", got.Ticker)
			}
			if diff := cmp.Diff(points, got.Points); diff != "" {
				t.Errorf("points mismatch (-want +got):\n%s", diff)
			}
			var lines []int
			for _, e := range got.Errors {
				lines = append(lines, e.Line)
				if e.Msg == "" {
					t.Errorf("line %d has no message", e.Line)
				}
			}
			if diff := cmp.Diff(tc.errorLines, lines); diff != "" {
				t.Errorf("error lines mismatch (-want +got):\n%s", diff)
			}
		})
	}

	t.Run("read_error", func(t *testing.T) {
		broken := errors.New("disk failure")
		for _, before := range []string{"", stooqInputs["valid"]} {
			_, err := ParseStooq(io.MultiReader(strings.NewReader(before), iotest.ErrReader(broken)), stooqNow)
			if !errors.Is(err, broken) || errors.Is(err, ErrStooqFormat) {
				t.Errorf("after %d bytes: err = %v, want only the error of the reader", len(before), err)
			}
		}
	})
}

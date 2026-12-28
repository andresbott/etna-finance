package csvimport

import (
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"testing"
)

func defaultProfile() ImportProfile {
	return ImportProfile{
		CsvSeparator:      ",",
		SkipRows:          0,
		DateColumn:        "Date",
		DateFormat:        "02/01/2006",
		DescriptionColumn: "Description",
		AmountColumn:      "Amount",
	}
}

func TestParse_ValidCSV(t *testing.T) {
	csv := `Date,Description,Amount
01/03/2026,Salary,1500.00
02/03/2026,Grocery Store,-45.30
`
	profile := defaultProfile()

	rows, err := Parse(strings.NewReader(csv), profile, nil, nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(rows) != 2 {
		t.Fatalf("expected 2 rows, got %d", len(rows))
	}

	r := rows[0]
	if r.RowNumber != 2 {
		t.Errorf("row 0: expected RowNumber=2, got %d", r.RowNumber)
	}
	if r.Date != "2026-03-01" {
		t.Errorf("row 0: expected Date=2026-03-01, got %s", r.Date)
	}
	if r.Description != "Salary" {
		t.Errorf("row 0: expected Description=Salary, got %s", r.Description)
	}
	if r.Amount != 1500.00 {
		t.Errorf("row 0: expected Amount=1500.00, got %f", r.Amount)
	}
	if r.Type != "income" {
		t.Errorf("row 0: expected Type=income, got %s", r.Type)
	}
	if r.Error != "" {
		t.Errorf("row 0: unexpected error: %s", r.Error)
	}

	r = rows[1]
	if r.Date != "2026-03-02" {
		t.Errorf("row 1: expected Date=2026-03-02, got %s", r.Date)
	}
	if r.Amount != -45.30 {
		t.Errorf("row 1: expected Amount=-45.30, got %f", r.Amount)
	}
	if r.Type != "expense" {
		t.Errorf("row 1: expected Type=expense, got %s", r.Type)
	}
}

func TestParse_SemicolonSeparator(t *testing.T) {
	csv := `Date;Description;Amount
01/03/2026;Coffee Shop;-3.50
`
	profile := defaultProfile()
	profile.CsvSeparator = ";"

	rows, err := Parse(strings.NewReader(csv), profile, nil, nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(rows) != 1 {
		t.Fatalf("expected 1 row, got %d", len(rows))
	}
	if rows[0].Description != "Coffee Shop" {
		t.Errorf("expected Description='Coffee Shop', got %q", rows[0].Description)
	}
	if rows[0].Amount != -3.50 {
		t.Errorf("expected Amount=-3.50, got %f", rows[0].Amount)
	}
}

func TestParse_AmountSignType(t *testing.T) {
	csv := `Date,Description,Amount
01/03/2026,Income,100.00
01/03/2026,Zero,0.00
01/03/2026,Expense,-50.00
`
	profile := defaultProfile()

	rows, err := Parse(strings.NewReader(csv), profile, nil, nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(rows) != 3 {
		t.Fatalf("expected 3 rows, got %d", len(rows))
	}
	if rows[0].Type != "income" {
		t.Errorf("positive amount: expected type=income, got %s", rows[0].Type)
	}
	if rows[1].Type != "income" {
		t.Errorf("zero amount: expected type=income, got %s", rows[1].Type)
	}
	if rows[2].Type != "expense" {
		t.Errorf("negative amount: expected type=expense, got %s", rows[2].Type)
	}
}

func TestParse_CategoryMatchSubstring(t *testing.T) {
	csv := `Date,Description,Amount
01/03/2026,GROCERY store purchase,-25.00
`
	profile := defaultProfile()
	matcher := NewMatcher([]CategoryRule{
		{CategoryID: 10, Type: TypeExpense, Patterns: []CategoryPattern{{Pattern: "grocery"}}},
	})

	rows, err := Parse(strings.NewReader(csv), profile, matcher, nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if rows[0].CategoryID != 10 {
		t.Errorf("expected CategoryID=10, got %d", rows[0].CategoryID)
	}
}

func TestParse_CategoryMatchRegex(t *testing.T) {
	csv := `Date,Description,Amount
01/03/2026,Payment REF-12345,-100.00
`
	profile := defaultProfile()
	matcher := NewMatcher([]CategoryRule{
		{CategoryID: 20, Type: TypeExpense, Patterns: []CategoryPattern{{Pattern: `REF-\d+`, IsRegex: true}}},
	})

	rows, err := Parse(strings.NewReader(csv), profile, matcher, nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if rows[0].CategoryID != 20 {
		t.Errorf("expected CategoryID=20, got %d", rows[0].CategoryID)
	}
}

// A conflict only affects its own row, and it is no parse error: the user can still import the row.
func TestParse_CategoryConflict(t *testing.T) {
	csv := `Date,Description,Amount
01/03/2026,Grocery Store payment,-30.00
02/03/2026,Book store,-10.00
`
	matcher := NewMatcher([]CategoryRule{
		{CategoryID: 10, CategoryName: "Food", Type: TypeExpense, Patterns: []CategoryPattern{{Pattern: "grocery"}}},
		{CategoryID: 20, CategoryName: "Shopping", Type: TypeExpense, Patterns: []CategoryPattern{{Pattern: "store"}}},
	})

	rows, err := Parse(strings.NewReader(csv), defaultProfile(), matcher, nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(rows) != 2 {
		t.Fatalf("got %d rows, want 2", len(rows))
	}
	const want = "Matches Food (grocery) and Shopping (store)"
	if rows[0].CategoryID != 0 || rows[0].CategoryConflict != want || rows[0].Error != "" {
		t.Errorf("got %+v, want no category, no error and the conflict %q", rows[0], want)
	}
	if rows[1].CategoryID != 20 || rows[1].CategoryConflict != "" {
		t.Errorf("got %+v, want category 20 and no conflict", rows[1])
	}
}

func TestParse_CategoryNoMatch(t *testing.T) {
	csv := `Date,Description,Amount
01/03/2026,Random purchase,-15.00
`
	profile := defaultProfile()
	matcher := NewMatcher([]CategoryRule{
		{CategoryID: 10, Type: TypeExpense, Patterns: []CategoryPattern{{Pattern: "grocery"}}},
	})

	rows, err := Parse(strings.NewReader(csv), profile, matcher, nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if rows[0].CategoryID != 0 {
		t.Errorf("expected CategoryID=0, got %d", rows[0].CategoryID)
	}
}

func TestParse_DuplicateDetection(t *testing.T) {
	csv := `Date,Description,Amount
01/03/2026,Salary,1500.00
02/03/2026,Grocery,-45.30
`
	profile := defaultProfile()
	existing := []ExistingTx{
		{Date: "2026-03-01", Amount: 1500.00},
	}

	rows, err := Parse(strings.NewReader(csv), profile, nil, existing)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !rows[0].IsDuplicate {
		t.Error("row 0: expected IsDuplicate=true")
	}
	if rows[1].IsDuplicate {
		t.Error("row 1: expected IsDuplicate=false")
	}
}

func TestParse_ErrorRows(t *testing.T) {
	csv := `Date,Description,Amount
01/03/2026,Good Row,100.00
bad-date,Bad Date Row,50.00
01/03/2026,Bad Amount,notanumber
`
	profile := defaultProfile()

	rows, err := Parse(strings.NewReader(csv), profile, nil, nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(rows) != 3 {
		t.Fatalf("expected 3 rows, got %d", len(rows))
	}

	// First row should be fine
	if rows[0].Error != "" {
		t.Errorf("row 0: unexpected error: %s", rows[0].Error)
	}
	if rows[0].Amount != 100.00 {
		t.Errorf("row 0: expected Amount=100.00, got %f", rows[0].Amount)
	}

	// Second row: bad date
	if rows[1].Error == "" {
		t.Error("row 1: expected error for bad date")
	}

	// Third row: bad amount
	if rows[2].Error == "" {
		t.Error("row 2: expected error for bad amount")
	}
}

func TestParse_SkipRows(t *testing.T) {
	csv := `This is a preamble line
Another preamble line
Date,Description,Amount
01/03/2026,Test,50.00
`
	profile := defaultProfile()
	profile.SkipRows = 2

	rows, err := Parse(strings.NewReader(csv), profile, nil, nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(rows) != 1 {
		t.Fatalf("expected 1 row, got %d", len(rows))
	}
	if rows[0].Description != "Test" {
		t.Errorf("expected Description='Test', got %q", rows[0].Description)
	}
	if rows[0].Amount != 50.00 {
		t.Errorf("expected Amount=50.00, got %f", rows[0].Amount)
	}
	// Row number should account for skipped rows + header
	if rows[0].RowNumber != 4 {
		t.Errorf("expected RowNumber=4, got %d", rows[0].RowNumber)
	}
}

func TestParse_MissingColumn(t *testing.T) {
	csv := `Date,Description,Total
01/03/2026,Test,50.00
`
	profile := defaultProfile() // expects "Amount" column

	_, err := Parse(strings.NewReader(csv), profile, nil, nil)
	if err == nil {
		t.Fatal("expected error for missing column, got nil")
	}
	if !strings.Contains(err.Error(), "Amount") {
		t.Errorf("error should mention missing column 'Amount', got: %s", err.Error())
	}
}

func TestParseAmount(t *testing.T) {
	tests := []struct {
		name    string
		input   string
		want    float64
		wantErr bool
	}{
		{name: "standard", input: "1234.56", want: 1234.56},
		{name: "comma decimal", input: "1234,56", want: 1234.56},
		{name: "european mixed", input: "1.234,56", want: 1234.56},
		{name: "us mixed", input: "1,234.56", want: 1234.56},
		{name: "negative", input: "-45.60", want: -45.60},
		{name: "positive integer", input: "100", want: 100.00},
		{name: "negative comma decimal", input: "-1234,56", want: -1234.56},
		{name: "empty", input: "", wantErr: true},
		{name: "whitespace only", input: "   ", wantErr: true},
		{name: "large european", input: "1.234.567,89", want: 1234567.89},
		{name: "large us", input: "1,234,567.89", want: 1234567.89},

		// Formats that existing files and profiles rely on.
		{name: "one decimal", input: "1.5", want: 1.5},
		{name: "three decimals are rounded", input: "45.125", want: 45.13},
		{name: "one dot is always the decimal point", input: "1.234", want: 1.23},
		{name: "one comma before three digits is the thousands separator", input: "1,234", want: 1234},
		{name: "comma thousands only", input: "1,234,567", want: 1234567},
		{name: "indian grouping", input: "12,34,567.89", want: 1234567.89},
		{name: "exponent", input: "1e3", want: 1000},
		{name: "no leading digit", input: ".50", want: 0.5},
		{name: "trailing dot", input: "5.", want: 5},
		{name: "dash for no cents", input: "5.-", want: 5},
		{name: "dash for no cents, comma", input: "100,-", want: 100},
		{name: "double dash for no cents", input: "100,--", want: 100},
		{name: "dash for no cents, with thousands", input: "1.234,-", want: 1234},
		{name: "dash for no cents, negative", input: "-5.-", want: -5},
		{name: "currency code", input: "100.00 CHF", want: 100},
		{name: "currency symbol", input: "100.00 €", want: 100},
		{name: "currency symbol without a space", input: "100.00€", want: 100},
		{name: "currency after a no-break space", input: "100.00\u00a0€", want: 100},
		{name: "dash for no cents and currency", input: "5.- CHF", want: 5},
		{name: "currency code in small letters", input: "100 chf", want: 100},
		{name: "currency code with a capital", input: "100 Chf", want: 100},
		{name: "currency code missing in x/text, VES", input: "100 VES", want: 100},
		{name: "currency code missing in x/text, VED", input: "100 VED", want: 100},
		{name: "currency code missing in x/text, SLE", input: "100 SLE", want: 100},
		{name: "currency code missing in x/text, MRU", input: "100 MRU", want: 100},
		{name: "currency code missing in x/text, XCG", input: "100 XCG", want: 100},
		{name: "currency code missing in x/text, ZWG", input: "100 zwg", want: 100},
		{name: "local unit fr", input: "100 Fr.", want: 100},
		{name: "local unit fr after a dash for no cents", input: "5.-Fr.", want: 5},
		{name: "local unit sfr", input: "100 SFr.", want: 100},
		{name: "local unit kr", input: "100,00 kr", want: 100},
		{name: "local unit zł", input: "100 zł", want: 100},
		{name: "local unit zł in capitals", input: "100 ZŁ", want: 100},
		{name: "local unit kč", input: "100 Kč", want: 100},
		{name: "local unit ft", input: "1.234,- Ft", want: 1234},
		{name: "local unit lei", input: "100 lei", want: 100},
		{name: "local unit лв", input: "100 лв.", want: 100},
		{name: "local unit euro", input: "-45,60 Euro", want: -45.60},
		{name: "local unit without a space", input: "100kr", want: 100},
		{name: "space after the sign", input: "- 45.60", want: -45.60},
		{name: "plus sign", input: "+45.60", want: 45.60},
		{name: "largest amount", input: "9999999999999.99", want: 9999999999999.99},

		// Formats that were read as a wrong amount.
		{name: "comma and one decimal", input: "1,5", want: 1.5},
		{name: "comma decimals and currency", input: "100,00 EUR", want: 100},
		{name: "trailing minus", input: "45.60-", want: -45.60},
		{name: "trailing minus and currency", input: "1.234,56- EUR", want: -1234.56},

		// Anything else is an error, never a guess.
		{name: "letters after the number", input: "12abc", wantErr: true},
		{name: "iso date", input: "2024-01-31", wantErr: true},
		{name: "date with dots", input: "31.01.2024", wantErr: true},
		{name: "day and month", input: "31 JAN", wantErr: true},
		{name: "dot thousands only", input: "1.234.567", wantErr: true},
		{name: "apostrophe thousands", input: "1'234.56", wantErr: true},
		{name: "space thousands", input: "1 234,56", wantErr: true},
		{name: "infinity", input: "Inf", wantErr: true},
		{name: "negative infinity", input: "-Inf", wantErr: true},
		{name: "not a number", input: "NaN", wantErr: true},
		{name: "overflow of float64", input: "1e400", wantErr: true},
		{name: "overflow when rounding", input: "1e308", wantErr: true},
		{name: "too large to keep the cents", input: "10000000000000", wantErr: true},
		{name: "too large only after rounding", input: "9999999999999.999", wantErr: true},
		{name: "comma and leading zero", input: "0,125", wantErr: true},
		{name: "comma and long first group", input: "1234,567", wantErr: true},
		{name: "comma and four decimals", input: "1,2345", wantErr: true},
		{name: "broken thousands groups", input: "1,23.45", wantErr: true},
		{name: "two signs", input: "-45.60-", wantErr: true},
		{name: "two leading signs", input: "--45.60", wantErr: true},
		{name: "double trailing minus", input: "45.60--", wantErr: true},
		{name: "debit marker", input: "45.60 DR", wantErr: true},
		{name: "credit marker", input: "45.60 CR", wantErr: true},
		{name: "debit marker in small letters", input: "45.60 dr", wantErr: true},
		{name: "unknown currency code", input: "45.60 DEB", wantErr: true},
		{name: "cents", input: "50 ¢", wantErr: true},
		{name: "full-width cents", input: "50 ￠", wantErr: true},
		{name: "rappen", input: "50 Rp.", wantErr: true},
		{name: "pence", input: "100 GBp", wantErr: true},
		{name: "currency code with a dot", input: "100 CHF.", wantErr: true},
		{name: "two units", input: "100 CHF Fr.", wantErr: true},
		{name: "unit before the number", input: "CHF 100", wantErr: true},
		{name: "hexadecimal", input: "0x10", wantErr: true},
		{name: "separators only", input: ".,", wantErr: true},
		{name: "sign only", input: "-", wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := parseAmount(tt.input)
			if tt.wantErr {
				if err == nil {
					t.Errorf("expected error, got nil (value=%f)", got)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if math.Abs(got-tt.want) > 0.001 {
				t.Errorf("expected %f, got %f", tt.want, got)
			}
		})
	}
}

// An amount that cannot be read marks its own row, and the result still encodes to JSON.
func TestParse_UnreadableAmountIsARowError(t *testing.T) {
	for _, amount := range []string{"12abc", "1.234.567", "1'234.56", "1 234.56", "Inf", "NaN", "1e308"} {
		t.Run(amount, func(t *testing.T) {
			csv := "Date,Description,Amount\n01/03/2026,Bad," + amount + "\n01/03/2026,Good,5.00\n"
			rows, err := Parse(strings.NewReader(csv), defaultProfile(), nil, nil)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if len(rows) != 2 {
				t.Fatalf("expected 2 rows, got %d", len(rows))
			}
			if rows[0].Error == "" || rows[0].Amount != 0 {
				t.Errorf("expected a row error and no amount, got error %q and amount %f", rows[0].Error, rows[0].Amount)
			}
			if rows[1].Error != "" || rows[1].Amount != 5 {
				t.Errorf("good row: got error %q and amount %f", rows[1].Error, rows[1].Amount)
			}

			preview, err := ParsePreviewWithAutoDetect([]byte(csv), defaultProfile())
			if err != nil {
				t.Fatalf("unexpected preview error: %v", err)
			}
			if _, err := json.Marshal(preview); err != nil {
				t.Errorf("the preview does not encode to JSON: %v", err)
			}
			if preview.Rows[0].Error == "" {
				t.Error("expected a row error in the preview")
			}
		})
	}
}

// A restored backup can hold a profile with a negative skip count.
func TestParse_NegativeSkipRows(t *testing.T) {
	csv := "Date,Description,Amount\n01/03/2026,Test,50.00\n"
	profile := defaultProfile()
	profile.SkipRows = -1

	if _, err := Parse(strings.NewReader(csv), profile, nil, nil); err == nil {
		t.Error("Parse: expected an error")
	}
	if _, err := ParsePreviewWithAutoDetect([]byte(csv), profile); err == nil {
		t.Error("ParsePreviewWithAutoDetect: expected an error")
	}
}

func TestParsePreview_ReturnsHeadersAndRows(t *testing.T) {
	csv := `Date,Description,Amount
01/03/2026,Salary,1500.00
02/03/2026,Grocery,-45.30
`
	profile := defaultProfile()
	result, err := ParsePreview(strings.NewReader(csv), profile)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(result.Headers) != 3 {
		t.Errorf("expected 3 headers, got %d", len(result.Headers))
	}
	if result.Headers[0] != "Date" || result.Headers[1] != "Description" || result.Headers[2] != "Amount" {
		t.Errorf("unexpected headers: %v", result.Headers)
	}
	if len(result.Rows) != 2 {
		t.Errorf("expected 2 rows, got %d", len(result.Rows))
	}
	if result.TotalRows != 2 {
		t.Errorf("expected TotalRows=2, got %d", result.TotalRows)
	}
}

func TestParsePreview_CapsAt10Rows(t *testing.T) {
	var sb strings.Builder
	sb.WriteString("Date,Description,Amount\n")
	for i := range 20 {
		fmt.Fprintf(&sb, "01/03/2026,Item %d,%.2f\n", i, float64(i+1))
	}
	profile := defaultProfile()
	result, err := ParsePreview(strings.NewReader(sb.String()), profile)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(result.Rows) != 10 {
		t.Errorf("expected 10 preview rows, got %d", len(result.Rows))
	}
	if result.TotalRows != 20 {
		t.Errorf("expected TotalRows=20, got %d", result.TotalRows)
	}
}

func TestParsePreview_HeadersOnlyWhenNoMapping(t *testing.T) {
	csv := `Date,Description,Amount
01/03/2026,Salary,1500.00
`
	profile := ImportProfile{
		CsvSeparator: ",",
		SkipRows:     0,
	}
	result, err := ParsePreview(strings.NewReader(csv), profile)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(result.Headers) != 3 {
		t.Errorf("expected 3 headers, got %d", len(result.Headers))
	}
	if len(result.Rows) != 0 {
		t.Errorf("expected 0 rows when no mapping, got %d", len(result.Rows))
	}
	if result.TotalRows != 1 {
		t.Errorf("expected TotalRows=1, got %d", result.TotalRows)
	}
}

func TestParsePreview_SplitColumns(t *testing.T) {
	csv := `Date,Description,Credit,Debit
01/03/2026,Salary,1500.00,
02/03/2026,Grocery,,45.30
`
	profile := ImportProfile{
		CsvSeparator:      ",",
		DateColumn:        "Date",
		DateFormat:        "02/01/2006",
		DescriptionColumn: "Description",
		AmountMode:        "split",
		CreditColumn:      "Credit",
		DebitColumn:       "Debit",
	}
	result, err := ParsePreview(strings.NewReader(csv), profile)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(result.Rows) != 2 {
		t.Fatalf("expected 2 rows, got %d", len(result.Rows))
	}
	if result.Rows[0].Type != "income" {
		t.Errorf("row 0: expected type=income, got %s", result.Rows[0].Type)
	}
	if result.Rows[0].Amount != 1500.00 {
		t.Errorf("row 0: expected amount=1500.00, got %f", result.Rows[0].Amount)
	}
	if result.Rows[1].Type != "expense" {
		t.Errorf("row 1: expected type=expense, got %s", result.Rows[1].Type)
	}
	if result.Rows[1].Amount != -45.30 {
		t.Errorf("row 1: expected amount=-45.30, got %f", result.Rows[1].Amount)
	}
}

func TestParsePreview_SplitBothPopulated(t *testing.T) {
	csv := `Date,Description,Credit,Debit
01/03/2026,Weird,100.00,50.00
`
	profile := ImportProfile{
		CsvSeparator:      ",",
		DateColumn:        "Date",
		DateFormat:        "02/01/2006",
		DescriptionColumn: "Description",
		AmountMode:        "split",
		CreditColumn:      "Credit",
		DebitColumn:       "Debit",
	}
	result, err := ParsePreview(strings.NewReader(csv), profile)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.Rows[0].Error == "" {
		t.Error("expected error when both credit and debit are populated")
	}
}

func TestParsePreview_SplitBothEmpty(t *testing.T) {
	csv := `Date,Description,Credit,Debit
01/03/2026,Empty,,
`
	profile := ImportProfile{
		CsvSeparator:      ",",
		DateColumn:        "Date",
		DateFormat:        "02/01/2006",
		DescriptionColumn: "Description",
		AmountMode:        "split",
		CreditColumn:      "Credit",
		DebitColumn:       "Debit",
	}
	result, err := ParsePreview(strings.NewReader(csv), profile)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.Rows[0].Error == "" {
		t.Error("expected error when both credit and debit are empty")
	}
}

func TestParsePreview_SkipRows(t *testing.T) {
	csv := `Preamble line
Date,Description,Amount
01/03/2026,Test,50.00
`
	profile := defaultProfile()
	profile.SkipRows = 1
	result, err := ParsePreview(strings.NewReader(csv), profile)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(result.Headers) != 3 {
		t.Errorf("expected 3 headers, got %d", len(result.Headers))
	}
	if result.Rows[0].Amount != 50.00 {
		t.Errorf("expected amount=50.00, got %f", result.Rows[0].Amount)
	}
}

func TestDetectCSVSettings_CommaSeparated(t *testing.T) {
	data := []byte("Date,Description,Amount\n01/03/2026,Salary,1500.00\n02/03/2026,Grocery,-45.30\n")
	sep, skip := DetectCSVSettings(data)
	if sep != "," {
		t.Errorf("expected separator=',', got %q", sep)
	}
	if skip != 0 {
		t.Errorf("expected skipRows=0, got %d", skip)
	}
}

func TestDetectCSVSettings_SemicolonSeparated(t *testing.T) {
	data := []byte("Date;Description;Amount\n01/03/2026;Salary;1500.00\n02/03/2026;Grocery;-45.30\n")
	sep, _ := DetectCSVSettings(data)
	if sep != ";" {
		t.Errorf("expected separator=';', got %q", sep)
	}
}

func TestDetectCSVSettings_TabSeparated(t *testing.T) {
	data := []byte("Date\tDescription\tAmount\n01/03/2026\tSalary\t1500.00\n02/03/2026\tGrocery\t-45.30\n")
	sep, _ := DetectCSVSettings(data)
	if sep != "\t" {
		t.Errorf("expected separator='\\t', got %q", sep)
	}
}

func TestDetectCSVSettings_WithPreamble(t *testing.T) {
	data := []byte("Account: 12345\nPeriod: March 2026\nDate,Description,Amount\n01/03/2026,Salary,1500.00\n02/03/2026,Grocery,-45.30\n")
	sep, skip := DetectCSVSettings(data)
	if sep != "," {
		t.Errorf("expected separator=',', got %q", sep)
	}
	if skip != 2 {
		t.Errorf("expected skipRows=2, got %d", skip)
	}
}

func TestDetectCSVSettings_SemicolonWithPreamble(t *testing.T) {
	data := []byte("Bank Export\nDate;Description;Amount\n01/03/2026;Salary;1500.00\n")
	sep, skip := DetectCSVSettings(data)
	if sep != ";" {
		t.Errorf("expected separator=';', got %q", sep)
	}
	if skip != 1 {
		t.Errorf("expected skipRows=1, got %d", skip)
	}
}

func TestParsePreviewWithAutoDetect_AutoDetects(t *testing.T) {
	data := []byte("Date,Description,Amount\n01/03/2026,Salary,1500.00\n02/03/2026,Grocery,-45.30\n")
	profile := ImportProfile{} // empty separator triggers auto-detect
	result, err := ParsePreviewWithAutoDetect(data, profile)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.DetectedSeparator != "," {
		t.Errorf("expected DetectedSeparator=',', got %q", result.DetectedSeparator)
	}
	if result.DetectedSkipRows != 0 {
		t.Errorf("expected DetectedSkipRows=0, got %d", result.DetectedSkipRows)
	}
	if len(result.Headers) != 3 {
		t.Errorf("expected 3 headers, got %d", len(result.Headers))
	}
}

func TestParsePreviewWithAutoDetect_RespectsExplicitSeparator(t *testing.T) {
	data := []byte("Date;Description;Amount\n01/03/2026;Salary;1500.00\n")
	profile := ImportProfile{CsvSeparator: ";"} // explicit separator
	result, err := ParsePreviewWithAutoDetect(data, profile)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	// Should NOT set DetectedSeparator when explicit
	if result.DetectedSeparator != "" {
		t.Errorf("expected empty DetectedSeparator, got %q", result.DetectedSeparator)
	}
	if len(result.Headers) != 3 {
		t.Errorf("expected 3 headers, got %d", len(result.Headers))
	}
}

func TestDetectDateFormat_ISO(t *testing.T) {
	samples := []string{"2026-03-05", "2026-02-20", "2026-01-15"}
	got := DetectDateFormat(samples)
	if got != "2006-01-02" {
		t.Errorf("expected 2006-01-02, got %q", got)
	}
}

func TestDetectDateFormat_EuropeanDots(t *testing.T) {
	samples := []string{"05.03.2026", "20.02.2026", "15.01.2026"}
	got := DetectDateFormat(samples)
	if got != "02.01.2006" {
		t.Errorf("expected 02.01.2006, got %q", got)
	}
}

func TestDetectDateFormat_EuropeanSlashes(t *testing.T) {
	// Day > 12 disambiguates from MM/DD/YYYY
	samples := []string{"05/03/2026", "20/02/2026", "15/01/2026"}
	got := DetectDateFormat(samples)
	if got != "02/01/2006" {
		t.Errorf("expected 02/01/2006, got %q", got)
	}
}

func TestDetectDateFormat_USSlashes(t *testing.T) {
	// Month position > 12 disambiguates from DD/MM/YYYY
	samples := []string{"03/25/2026", "02/14/2026", "01/31/2026"}
	got := DetectDateFormat(samples)
	if got != "01/02/2006" {
		t.Errorf("expected 01/02/2006, got %q", got)
	}
}

func TestDetectDateFormat_Ambiguous(t *testing.T) {
	// All values have both components <= 12, can't distinguish DD/MM from MM/DD.
	// Should return the first matching candidate (DD/MM/YYYY preferred over MM/DD/YYYY).
	samples := []string{"01/02/2026", "03/04/2026", "05/06/2026"}
	got := DetectDateFormat(samples)
	// Both formats match; DD/MM comes first in the candidate list
	if got != "02/01/2006" {
		t.Errorf("expected 02/01/2006 (DD/MM preferred when ambiguous), got %q", got)
	}
}

func TestDetectDateFormat_Empty(t *testing.T) {
	got := DetectDateFormat([]string{})
	if got != "" {
		t.Errorf("expected empty, got %q", got)
	}
}

func TestDetectDateFormat_NoMatch(t *testing.T) {
	samples := []string{"not-a-date", "foobar", "123"}
	got := DetectDateFormat(samples)
	if got != "" {
		t.Errorf("expected empty, got %q", got)
	}
}

func TestParsePreviewWithAutoDetect_DetectsDateFormat(t *testing.T) {
	data := []byte("Date;Description;Amount\n05.03.2026;Coffee;-8\n20.02.2026;Grocery;-52\n")
	profile := ImportProfile{
		CsvSeparator: ";",
		DateColumn:   "Date",
		// DateFormat empty — should be auto-detected
		DescriptionColumn: "Description",
		AmountColumn:      "Amount",
	}
	result, err := ParsePreviewWithAutoDetect(data, profile)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.DetectedDateFormat != "02.01.2006" {
		t.Errorf("expected DetectedDateFormat=02.01.2006, got %q", result.DetectedDateFormat)
	}
	// Rows should be parsed correctly with the detected format
	if len(result.Rows) != 2 {
		t.Fatalf("expected 2 rows, got %d", len(result.Rows))
	}
	if result.Rows[0].Date != "2026-03-05" {
		t.Errorf("expected first row date=2026-03-05, got %s", result.Rows[0].Date)
	}
}

// bankExportCSV is a realistic bank export CSV with:
// - 5 metadata preamble lines + blank line before header (skip 6)
// - Semicolon separator
// - Split credit/debit columns (debit values are already negative)
// - Blank line between header and first data row
// - Multiple entries on same date with same description and amount
// - Footer disclaimer lines
// All data is anonymized/fictional.
const bankExportCSV = `Start date:;="01.01.2026"
End date:;="06.03.2026"
Category:;="All"
Account:;="CH0000000000000000000"
Currency:;="CHF"

Date;Type;Description;Credit in CHF;Debit in CHF;Label;Category

05.03.2026;Booking;"Purchase 05.03.2026, Coffee House";;-8;;Dining
05.03.2026;Booking;"Purchase 05.03.2026, Grocery Store Main St";;-52.30;;Groceries
04.03.2026;Booking;"Online Purchase Electronics Shop";;-199.90;;Electronics
03.03.2026;Booking;"Purchase 03.03.2026, Grocery Store Central";;-3.50;;Groceries
03.03.2026;Booking;"Direct Debit Postal Services";;-18.75;;Shipping
02.03.2026;Booking;"Purchase 02.03.2026, Pizza Place";;-22;;Dining
02.03.2026;Booking;"Mobile Payment Received from +41700000001";850;;;Income
02.03.2026;Booking;"Direct Debit Insurance Co";;-310.55;;Insurance
20.02.2026;Booking;"Purchase 20.02.2026, Pub Downtown";;-7;;Dining
20.02.2026;Booking;"Purchase 20.02.2026, Pub Downtown";;-7;;Dining
20.02.2026;Booking;"Purchase 20.02.2026, Pub Downtown";;-7;;Dining
20.02.2026;Booking;"Purchase 20.02.2026, Pub Downtown";;-15;;Dining
20.02.2026;Booking;"Purchase 20.02.2026, Pub Downtown";;-7;;Dining
20.02.2026;Booking;"Purchase 20.02.2026, Grocery Store Main St";;-41.20;;Groceries
15.02.2026;Booking;"Salary from Employer AG";5500;;;Salary
10.02.2026;Booking;"Refund Online Store";35;;;Refund

Disclaimer:
Content generated by filter settings. Bank is not responsible for completeness.`

// bankExportProfile returns the profile matching bankExportCSV.
func bankExportProfile() ImportProfile {
	//nolint:gosec // G101: "Credit in CHF"/"Debit in CHF" are CSV column header names, not credentials
	return ImportProfile{
		CsvSeparator:      ";",
		SkipRows:          5,
		DateColumn:        "Date",
		DateFormat:        "02.01.2006",
		DescriptionColumn: "Description",
		AmountMode:        "split",
		CreditColumn:      "Credit in CHF",
		DebitColumn:       "Debit in CHF",
	}
}

func TestDetectCSVSettings_BankExport(t *testing.T) {
	sep, skip := DetectCSVSettings([]byte(bankExportCSV))
	if sep != ";" {
		t.Errorf("expected separator=';', got %q", sep)
	}
	if skip != 5 {
		t.Errorf("expected skipRows=5, got %d", skip)
	}
}

func TestParsePreviewWithAutoDetect_BankExport(t *testing.T) {
	//nolint:gosec // G101: "Credit in CHF"/"Debit in CHF" are CSV column header names, not credentials
	profile := ImportProfile{
		// Empty separator triggers auto-detection
		DateColumn:        "Date",
		DateFormat:        "02.01.2006",
		DescriptionColumn: "Description",
		AmountMode:        "split",
		CreditColumn:      "Credit in CHF",
		DebitColumn:       "Debit in CHF",
	}
	result, err := ParsePreviewWithAutoDetect([]byte(bankExportCSV), profile)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if result.DetectedSeparator != ";" {
		t.Errorf("expected DetectedSeparator=';', got %q", result.DetectedSeparator)
	}
	if result.DetectedSkipRows != 5 {
		t.Errorf("expected DetectedSkipRows=5, got %d", result.DetectedSkipRows)
	}
	if len(result.Headers) != 7 {
		t.Errorf("expected 7 headers, got %d: %v", len(result.Headers), result.Headers)
	}
	if result.Headers[0] != "Date" {
		t.Errorf("expected first header='Date', got %q", result.Headers[0])
	}

	// Should have up to 10 preview rows (out of the valid data rows)
	if len(result.Rows) == 0 {
		t.Fatal("expected preview rows, got 0")
	}
	if len(result.Rows) > 10 {
		t.Errorf("expected at most 10 preview rows, got %d", len(result.Rows))
	}

	// First valid row should be the Coffee House expense
	first := result.Rows[0]
	if first.Date != "2026-03-05" {
		t.Errorf("first row: expected date=2026-03-05, got %s", first.Date)
	}
	if first.Type != "expense" {
		t.Errorf("first row: expected type=expense, got %s", first.Type)
	}
	if first.Amount != -8 {
		t.Errorf("first row: expected amount=-8, got %f", first.Amount)
	}
}

func TestParse_BankExport_FullParse(t *testing.T) {
	profile := bankExportProfile()
	rows, err := Parse(strings.NewReader(bankExportCSV), profile, nil, nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// Count valid rows (non-error) — the blank line after header and footer lines
	// will produce error rows since they have fewer columns.
	var validRows []ParsedRow
	for _, r := range rows {
		if r.Error == "" {
			validRows = append(validRows, r)
		}
	}

	// We have 16 valid data lines + 2 footer lines = 18 total data rows
	// (blank lines are swallowed by the CSV reader)
	if len(validRows) != 16 {
		t.Errorf("expected 16 valid rows, got %d", len(validRows))
	}

	// Verify expenses
	expenses := 0
	incomes := 0
	for _, r := range validRows {
		switch r.Type {
		case "expense":
			expenses++
			if r.Amount >= 0 {
				t.Errorf("expense row %d has non-negative amount: %f", r.RowNumber, r.Amount)
			}
		case "income":
			incomes++
			if r.Amount <= 0 {
				t.Errorf("income row %d has non-positive amount: %f", r.RowNumber, r.Amount)
			}
		}
	}

	// 13 expenses, 3 incomes (850, 5500, 35)
	if expenses != 13 {
		t.Errorf("expected 13 expenses, got %d", expenses)
	}
	if incomes != 3 {
		t.Errorf("expected 3 incomes, got %d", incomes)
	}

	// Verify the salary row
	var salaryRow *ParsedRow
	for i := range validRows {
		if strings.Contains(validRows[i].Description, "Salary from Employer") {
			salaryRow = &validRows[i]
			break
		}
	}
	if salaryRow == nil {
		t.Fatal("salary row not found")
	}
	if salaryRow.Amount != 5500 {
		t.Errorf("salary: expected amount=5500, got %f", salaryRow.Amount)
	}
	if salaryRow.Date != "2026-02-15" {
		t.Errorf("salary: expected date=2026-02-15, got %s", salaryRow.Date)
	}
}

func TestParse_BankExport_MultipleSameDateSameAmount(t *testing.T) {
	profile := bankExportProfile()
	rows, err := Parse(strings.NewReader(bankExportCSV), profile, nil, nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// On 20.02.2026 there are 4 entries for "Pub Downtown" at -7 and 1 at -15.
	// All should be parsed as separate rows — none should be lost.
	pubRows := make([]ParsedRow, 0)
	for _, r := range rows {
		if r.Error == "" && r.Date == "2026-02-20" && strings.Contains(r.Description, "Pub Downtown") {
			pubRows = append(pubRows, r)
		}
	}

	if len(pubRows) != 5 {
		t.Fatalf("expected 5 Pub Downtown rows on 20.02.2026, got %d", len(pubRows))
	}

	// Count: 4 at -7, 1 at -15
	countMinus7 := 0
	countMinus15 := 0
	for _, r := range pubRows {
		if math.Abs(r.Amount-(-7)) < 0.01 {
			countMinus7++
		} else if math.Abs(r.Amount-(-15)) < 0.01 {
			countMinus15++
		}
	}
	if countMinus7 != 4 {
		t.Errorf("expected 4 rows at -7, got %d", countMinus7)
	}
	if countMinus15 != 1 {
		t.Errorf("expected 1 row at -15, got %d", countMinus15)
	}
}

func TestParse_BankExport_DuplicateDetectionWithRepeats(t *testing.T) {
	profile := bankExportProfile()

	// Simulate: DB already has ONE "Pub Downtown" entry at -7 on 2026-02-20
	existing := []ExistingTx{
		{Date: "2026-02-20", Amount: -7},
	}

	rows, err := Parse(strings.NewReader(bankExportCSV), profile, nil, existing)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// All 4 of the -7 Pub Downtown rows should be flagged as duplicate
	// (they all match date|amount = "2026-02-20|-7.00")
	// The -15 one should NOT be flagged.
	pubDups := 0
	pubNonDups := 0
	for _, r := range rows {
		if r.Error == "" && r.Date == "2026-02-20" && strings.Contains(r.Description, "Pub Downtown") {
			if r.IsDuplicate {
				pubDups++
			} else {
				pubNonDups++
			}
		}
	}

	// All 4 at -7 match the existing tx, so all 4 are marked duplicate
	if pubDups != 4 {
		t.Errorf("expected 4 duplicate Pub Downtown rows, got %d", pubDups)
	}
	// The -15 row is NOT a duplicate
	if pubNonDups != 1 {
		t.Errorf("expected 1 non-duplicate Pub Downtown row, got %d", pubNonDups)
	}

	// Verify other rows are NOT flagged as duplicates
	nonPubDups := 0
	for _, r := range rows {
		if r.Error == "" && r.IsDuplicate && (r.Date != "2026-02-20" || !strings.Contains(r.Description, "Pub Downtown")) {
			nonPubDups++
		}
	}
	if nonPubDups != 0 {
		t.Errorf("expected 0 non-pub duplicates, got %d", nonPubDups)
	}
}

func TestParse_BankExport_BlankAndFooterRowsAreErrors(t *testing.T) {
	profile := bankExportProfile()
	rows, err := Parse(strings.NewReader(bankExportCSV), profile, nil, nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// The 2 footer lines ("Disclaimer:" + second line) should produce error rows.
	// (blank lines are swallowed by the CSV reader)
	errorCount := 0
	for _, r := range rows {
		if r.Error != "" {
			errorCount++
		}
	}

	if errorCount < 2 {
		t.Errorf("expected at least 2 error rows (blank line + footer), got %d", errorCount)
	}
}

func TestParse_BankExport_CategoryMatching(t *testing.T) {
	profile := bankExportProfile()
	matcher := NewMatcher([]CategoryRule{
		{CategoryID: 10, Type: TypeExpense, Patterns: []CategoryPattern{{Pattern: "grocery"}}},
		{CategoryID: 20, Type: TypeIncome, Patterns: []CategoryPattern{{Pattern: "salary"}}},
		{CategoryID: 30, Type: TypeExpense, Patterns: []CategoryPattern{{Pattern: "Insurance"}}},
	})

	rows, err := Parse(strings.NewReader(bankExportCSV), profile, matcher, nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// Check that grocery rows get CategoryID 10
	for _, r := range rows {
		if r.Error != "" {
			continue
		}
		if strings.Contains(strings.ToLower(r.Description), "grocery") && r.CategoryID != 10 {
			t.Errorf("row %d (%s): expected CategoryID=10, got %d", r.RowNumber, r.Description, r.CategoryID)
		}
		if strings.Contains(strings.ToLower(r.Description), "salary") && r.CategoryID != 20 {
			t.Errorf("row %d (%s): expected CategoryID=20, got %d", r.RowNumber, r.Description, r.CategoryID)
		}
		if strings.Contains(r.Description, "Insurance") && r.CategoryID != 30 {
			t.Errorf("row %d (%s): expected CategoryID=30, got %d", r.RowNumber, r.Description, r.CategoryID)
		}
	}
}

func TestDetectColumns_SimpleCSV(t *testing.T) {
	headers := []string{"Date", "Description", "Amount"}
	dataRows := [][]string{
		{"01/03/2026", "Salary payment from employer", "1500.00"},
		{"02/03/2026", "Grocery store purchase", "-45.30"},
		{"03/03/2026", "Coffee shop", "-3.50"},
	}
	cols := DetectColumns(headers, dataRows)
	if cols == nil {
		t.Fatal("expected detected columns, got nil")
	}
	if cols.DateColumn != "Date" {
		t.Errorf("expected DateColumn=Date, got %q", cols.DateColumn)
	}
	if cols.DescriptionColumn != "Description" {
		t.Errorf("expected DescriptionColumn=Description, got %q", cols.DescriptionColumn)
	}
	if cols.AmountMode != "single" {
		t.Errorf("expected AmountMode=single, got %q", cols.AmountMode)
	}
	if cols.AmountColumn != "Amount" {
		t.Errorf("expected AmountColumn=Amount, got %q", cols.AmountColumn)
	}
}

func TestDetectColumns_SplitCreditDebit(t *testing.T) {
	headers := []string{"Fecha", "Concepto", "Haber", "Debe", "Categoria"}
	dataRows := [][]string{
		{"05.03.2026", "Coffee", "", "-8", "Dining"},
		{"04.03.2026", "Electronics", "", "-199.90", "Shopping"},
		{"03.03.2026", "Direct Debit", "", "-18.75", "Shipping"},
		{"02.03.2026", "Pizza", "", "-22", "Dining"},
		{"02.03.2026", "Mobile Payment", "850", "", "Income"},
		{"15.02.2026", "Salary from Employer", "5500", "", "Income"},
	}
	cols := DetectColumns(headers, dataRows)
	if cols == nil {
		t.Fatal("expected detected columns, got nil")
	}
	if cols.DateColumn != "Fecha" {
		t.Errorf("expected DateColumn=Fecha, got %q", cols.DateColumn)
	}
	if cols.AmountMode != "split" {
		t.Errorf("expected AmountMode=split, got %q", cols.AmountMode)
	}
	if cols.CreditColumn != "Haber" {
		t.Errorf("expected CreditColumn=Haber, got %q", cols.CreditColumn)
	}
	if cols.DebitColumn != "Debe" {
		t.Errorf("expected DebitColumn=Debe, got %q", cols.DebitColumn)
	}
	// Description should be the longest text column
	if cols.DescriptionColumn != "Concepto" {
		t.Errorf("expected DescriptionColumn=Concepto, got %q", cols.DescriptionColumn)
	}
}

func TestDetectColumns_NoData(t *testing.T) {
	cols := DetectColumns([]string{}, nil)
	if cols != nil {
		t.Errorf("expected nil for empty headers, got %+v", cols)
	}

	cols = DetectColumns([]string{"A", "B"}, [][]string{})
	if cols != nil {
		t.Errorf("expected nil for empty data rows, got %+v", cols)
	}
}

func TestDetectColumns_AllTextColumns(t *testing.T) {
	headers := []string{"Name", "City", "Country"}
	dataRows := [][]string{
		{"Alice", "Zurich", "Switzerland"},
		{"Bob", "Berlin", "Germany"},
	}
	cols := DetectColumns(headers, dataRows)
	// No dates, no numbers — should detect description at best
	if cols == nil {
		t.Skip("no detectable columns is acceptable for pure text data")
	}
	if cols.DateColumn != "" {
		t.Errorf("expected no date column, got %q", cols.DateColumn)
	}
	if cols.AmountColumn != "" {
		t.Errorf("expected no amount column, got %q", cols.AmountColumn)
	}
}

func TestDetectColumns_NoDatesInData(t *testing.T) {
	headers := []string{"ID", "Label", "Value"}
	dataRows := [][]string{
		{"not-a-date", "Salary", "1500.00"},
		{"also-not", "Grocery", "-45.30"},
	}
	cols := DetectColumns(headers, dataRows)
	if cols == nil {
		t.Fatal("expected detected columns (label+value), got nil")
	}
	if cols.DateColumn != "" {
		t.Errorf("expected empty DateColumn (no dates in data), got %q", cols.DateColumn)
	}
	if cols.AmountColumn != "Value" {
		t.Errorf("expected AmountColumn=Value, got %q", cols.AmountColumn)
	}
}

func TestDetectColumns_ArbitraryHeaderNames(t *testing.T) {
	// Headers have no semantic meaning — detection must rely purely on content
	headers := []string{"Col_A", "Col_B", "Col_C"}
	dataRows := [][]string{
		{"2026-03-01", "Salary payment from employer", "1500.00"},
		{"2026-03-02", "Grocery store downtown", "-45.30"},
		{"2026-03-03", "Coffee house visit", "-3.50"},
		{"2026-03-04", "Online electronics purchase", "-199.90"},
	}
	cols := DetectColumns(headers, dataRows)
	if cols == nil {
		t.Fatal("expected detected columns, got nil")
	}
	if cols.DateColumn != "Col_A" {
		t.Errorf("expected DateColumn=Col_A, got %q", cols.DateColumn)
	}
	if cols.DescriptionColumn != "Col_B" {
		t.Errorf("expected DescriptionColumn=Col_B, got %q", cols.DescriptionColumn)
	}
	if cols.AmountMode != "single" {
		t.Errorf("expected AmountMode=single, got %q", cols.AmountMode)
	}
	if cols.AmountColumn != "Col_C" {
		t.Errorf("expected AmountColumn=Col_C, got %q", cols.AmountColumn)
	}
}

func TestDetectColumns_BankExportContent(t *testing.T) {
	// Realistic bank export with split credit/debit and extra columns
	headers := []string{"Date", "Type", "Description", "Credit in CHF", "Debit in CHF", "Label", "Category"}
	dataRows := [][]string{
		{"05.03.2026", "Booking", "Purchase Coffee House", "", "-8", "", "Dining"},
		{"04.03.2026", "Booking", "Online Purchase Electronics", "", "-199.90", "", "Electronics"},
		{"03.03.2026", "Booking", "Direct Debit Postal Services", "", "-18.75", "", "Shipping"},
		{"02.03.2026", "Booking", "Mobile Payment Received", "850", "", "", "Income"},
		{"15.02.2026", "Booking", "Salary from Employer AG", "5500", "", "", "Salary"},
	}
	cols := DetectColumns(headers, dataRows)
	if cols == nil {
		t.Fatal("expected detected columns, got nil")
	}
	if cols.DateColumn != "Date" {
		t.Errorf("expected DateColumn=Date, got %q", cols.DateColumn)
	}
	if cols.DescriptionColumn != "Description" {
		t.Errorf("expected DescriptionColumn=Description, got %q", cols.DescriptionColumn)
	}
	if cols.AmountMode != "split" {
		t.Errorf("expected AmountMode=split, got %q", cols.AmountMode)
	}
}

// A second date column is no amount, and no description even when its text is the longest.
func TestDetectColumns_SecondDateColumn(t *testing.T) {
	tests := []struct {
		name  string
		dates [2]string
	}{
		{name: "iso", dates: [2]string{"2024-01-31", "2024-02-01"}},
		{name: "dots", dates: [2]string{"31.01.2024", "01.02.2024"}},
		{name: "slashes", dates: [2]string{"31/01/2024", "01/02/2024"}},
		{name: "date and time", dates: [2]string{"2024-01-31 13:58:16", "2024-02-01 08:00:00"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			headers := []string{"Booked", "Value date", "Text", "Total"}
			dataRows := [][]string{
				{tt.dates[0], tt.dates[0], "Salary", "1500.00"},
				{tt.dates[1], tt.dates[1], "Coffee", "-3.50"},
			}
			cols := DetectColumns(headers, dataRows)
			want := DetectedColumns{DateColumn: "Booked", DescriptionColumn: "Text", AmountMode: "single", AmountColumn: "Total"}
			if cols == nil || *cols != want {
				t.Errorf("got %+v, want %+v", cols, want)
			}
		})
	}
}

// A column of codes is no description, even when its text is the longest and it cannot be read as an amount.
func TestDetectColumns_CodesAreNoDescription(t *testing.T) {
	tests := []struct {
		name  string
		codes [2]string
	}{
		{name: "time", codes: [2]string{"13:58:16", "08:00:00"}},
		{name: "time with am and pm", codes: [2]string{"01:58:16 PM", "08:00:00 AM"}},
		{name: "account number", codes: [2]string{"12-345678-9", "98-765432-1"}},
		{name: "iban", codes: [2]string{"CH93 0076 2011 6238 5295 7", "DE89370400440532013000"}},
		{name: "iban with a bank code in letters", codes: [2]string{"GB29 NWBK 6016 1331 9268 19", "NL91ABNA0417164300"}},
		{name: "masked card", codes: [2]string{"4123 45XX XXXX 1234", "xxxxxxxxxxxx1234"}},
		{name: "date with a short year", codes: [2]string{"01.03.26", "02.03.26"}},
		{name: "date without a year", codes: [2]string{"01.03.", "02.03."}},
		{name: "date with a short month name", codes: [2]string{"31 JAN", "1 Feb 26"}},
		{name: "date with a long month name", codes: [2]string{"31. März 2026", "1 February 26"}},
		{name: "long reference", codes: [2]string{"20260301000012345", "20260302000067890"}},
		{name: "reference with letters", codes: [2]string{"REF-12345678", "TRX-87654321"}},
		{name: "reference after a space", codes: [2]string{"REF 12345678", "TRX 87654321"}},
		{name: "date with the month name first", codes: [2]string{"Jan 31, 2026", "Feb 1, 2026"}},
		{name: "date with the month name first and a short year", codes: [2]string{"Mar 01 26", "Mar 02 26"}},
		{name: "punctuation", codes: [2]string{"----------", "**********"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			headers := []string{"Booked", "Code", "Text", "Total"}
			dataRows := [][]string{
				{"2026-03-01", tt.codes[0], "Coffee", "-3.50"},
				{"2026-03-02", tt.codes[1], "Salary", "1500.00"},
			}
			cols := DetectColumns(headers, dataRows)
			want := DetectedColumns{DateColumn: "Booked", DescriptionColumn: "Text", AmountMode: "single", AmountColumn: "Total"}
			if cols == nil || *cols != want {
				t.Errorf("got %+v, want %+v", cols, want)
			}
		})
	}
}

// An amount column that cannot be read is no description. The user picks the amount column then.
func TestDetectColumns_UnreadableAmountIsNoDescription(t *testing.T) {
	for _, amounts := range [][2]string{
		{"-5'000.00", "12'345.60"},
		{"1 234 567,89", "12 345,60"},
		{"CHF 5.00", "EUR 5'000.00"},
		{"US$ 5'000.00", "US$ 1'234.00"},
		{"5'000.00 euro", "1'234.00 Euro"},
		{"5'000.00 Fr.", "1'234.00 CHF"},
		{"45.60 DR", "8.00 CR"},
	} {
		t.Run(amounts[0], func(t *testing.T) {
			headers := []string{"Booked", "Text", "Total"}
			dataRows := [][]string{
				{"2026-03-01", "Rent", amounts[0]},
				{"2026-03-02", "Cafe", amounts[1]},
			}
			cols := DetectColumns(headers, dataRows)
			want := DetectedColumns{DateColumn: "Booked", DescriptionColumn: "Text"}
			if cols == nil || *cols != want {
				t.Errorf("got %+v, want %+v", cols, want)
			}
		})
	}
}

// Digits in a description do not make it a code.
func TestDetectColumns_DescriptionWithDigits(t *testing.T) {
	for _, texts := range [][2]string{
		{"Migros 1234 Basel", "Coop 4321 Bern"},
		{"1234 Migros Basel", "4321 Coop Bern"},
		{"TWINT +41791234567", "Visa 4123 4567 8901 2345"},
		{"Top-up by *9509", "PAYPAL *4029357733"},
		{"Café 24", "7-Eleven Zürich 1234"},
		{"Мигрос 12345678", "Кафе 12345678"},
	} {
		t.Run(texts[0], func(t *testing.T) {
			headers := []string{"Booked", "Code", "Text", "Total"}
			dataRows := [][]string{
				{"2026-03-01", "20260301000012345000000000", texts[0], "-3.50"},
				{"2026-03-02", "20260302000067890000000000", texts[1], "1500.00"},
			}
			cols := DetectColumns(headers, dataRows)
			want := DetectedColumns{DateColumn: "Booked", DescriptionColumn: "Text", AmountMode: "single", AmountColumn: "Total"}
			if cols == nil || *cols != want {
				t.Errorf("got %+v, want %+v", cols, want)
			}
		})
	}
}

// A currency column is no description, also when no other column is one.
func TestDetectColumns_CurrencyIsNoDescription(t *testing.T) {
	headers := []string{"Booked", "Currency", "Total"}
	dataRows := [][]string{
		{"2026-03-01", "CHF", "-3.50"},
		{"2026-03-02", "EUR", "1500.00"},
	}
	cols := DetectColumns(headers, dataRows)
	want := DetectedColumns{DateColumn: "Booked", AmountMode: "single", AmountColumn: "Total"}
	if cols == nil || *cols != want {
		t.Errorf("got %+v, want %+v", cols, want)
	}
}

// A short name with a short number is a description, also beside a column of currencies or of booking types.
func TestDetectColumns_ShortNameWithNumber(t *testing.T) {
	others := []struct {
		name   string
		values [2]string
	}{
		{name: "currency", values: [2]string{"CHF", "CHF"}},
		{name: "booking type", values: [2]string{"Debit", "Credit"}},
		{name: "empty", values: [2]string{"", ""}},
	}
	for _, texts := range [][]string{
		{"SBB 1234", "H&M 0045", "BP 4521", "Migros"},
		{"CHK 1021", "CHK 1022"},
		{"ATM 004512", "ATM 004513"},
		{"CHK #1021", "CHK #1022"},
		{"BP 4521 ZH", "BP 4522 ZH"},
		{"超市 1234", "超市 1235"},
	} {
		for _, other := range others {
			t.Run(texts[0]+" beside "+other.name, func(t *testing.T) {
				headers := []string{"Booked", "Other", "Text", "Total"}
				var dataRows [][]string
				for i, text := range texts {
					dataRows = append(dataRows, []string{"2026-03-01", other.values[i%2], text, "-3.50"})
				}
				cols := DetectColumns(headers, dataRows)
				want := DetectedColumns{DateColumn: "Booked", DescriptionColumn: "Text", AmountMode: "single", AmountColumn: "Total"}
				if cols == nil || *cols != want {
					t.Errorf("got %+v, want %+v", cols, want)
				}
			})
		}
	}
}

func TestParsePreviewWithAutoDetect_DetectsColumns(t *testing.T) {
	data := []byte("Date,Description,Amount\n01/03/2026,Salary from employer,1500.00\n02/03/2026,Grocery store,-45.30\n")
	profile := ImportProfile{} // empty — triggers full auto-detect
	result, err := ParsePreviewWithAutoDetect(data, profile)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.DetectedColumns == nil {
		t.Fatal("expected DetectedColumns, got nil")
	}
	if result.DetectedColumns.DateColumn != "Date" {
		t.Errorf("expected DateColumn=Date, got %q", result.DetectedColumns.DateColumn)
	}
	if result.DetectedColumns.DescriptionColumn != "Description" {
		t.Errorf("expected DescriptionColumn=Description, got %q", result.DetectedColumns.DescriptionColumn)
	}
	if result.DetectedColumns.AmountColumn != "Amount" {
		t.Errorf("expected AmountColumn=Amount, got %q", result.DetectedColumns.AmountColumn)
	}
	// Since columns were auto-detected and applied, rows should be parsed
	if len(result.Rows) != 2 {
		t.Errorf("expected 2 preview rows (auto-detected columns applied), got %d", len(result.Rows))
	}
}

func TestParsePreviewWithAutoDetect_BankExportDetectsColumns(t *testing.T) {
	profile := ImportProfile{} // fully empty — auto-detect everything
	result, err := ParsePreviewWithAutoDetect([]byte(bankExportCSV), profile)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.DetectedColumns == nil {
		t.Fatal("expected DetectedColumns, got nil")
	}
	if result.DetectedColumns.DateColumn != "Date" {
		t.Errorf("expected DateColumn=Date, got %q", result.DetectedColumns.DateColumn)
	}
	if result.DetectedColumns.AmountMode != "split" {
		t.Errorf("expected AmountMode=split, got %q", result.DetectedColumns.AmountMode)
	}
	// Preview rows should be parsed since columns were auto-detected
	if len(result.Rows) == 0 {
		t.Error("expected preview rows from auto-detected columns, got 0")
	}
}

func TestParse_SplitColumns(t *testing.T) {
	csv := `Date,Description,Credit,Debit
01/03/2026,Salary,1500.00,
02/03/2026,Grocery,,45.30
`
	profile := ImportProfile{
		CsvSeparator:      ",",
		DateColumn:        "Date",
		DateFormat:        "02/01/2006",
		DescriptionColumn: "Description",
		AmountMode:        "split",
		CreditColumn:      "Credit",
		DebitColumn:       "Debit",
	}
	rows, err := Parse(strings.NewReader(csv), profile, nil, nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(rows) != 2 {
		t.Fatalf("expected 2 rows, got %d", len(rows))
	}
	if rows[0].Type != "income" || rows[0].Amount != 1500.00 {
		t.Errorf("row 0: expected income/1500.00, got %s/%f", rows[0].Type, rows[0].Amount)
	}
	if rows[1].Type != "expense" || rows[1].Amount != -45.30 {
		t.Errorf("row 1: expected expense/-45.30, got %s/%f", rows[1].Type, rows[1].Amount)
	}
}

func TestDetectDateFormat_DateTime(t *testing.T) {
	samples := []string{"2018-12-15 13:58:16", "2018-12-15 13:59:33", "2019-01-02 10:00:00"}
	got := DetectDateFormat(samples)
	if got != "2006-01-02 15:04:05" {
		t.Errorf("expected '2006-01-02 15:04:05', got %q", got)
	}
}

func TestDetectDateFormat_DateTimeWithEmpties(t *testing.T) {
	samples := []string{"2018-12-15 13:58:16", "", "2018-12-15 13:59:33"}
	got := DetectDateFormat(samples)
	if got != "2006-01-02 15:04:05" {
		t.Errorf("expected '2006-01-02 15:04:05', got %q", got)
	}
}

func TestParse_EmptyDateProducesRowError(t *testing.T) {
	csv := `Date,Description,Amount
2018-12-15 13:58:16,Top-up by *9509,1.00
,Bad row with empty date,10.00
2018-12-15 13:59:33,Top-up by *9509,10.00
`
	profile := ImportProfile{
		CsvSeparator:      ",",
		DateColumn:        "Date",
		DateFormat:        "2006-01-02 15:04:05",
		DescriptionColumn: "Description",
		AmountColumn:      "Amount",
	}
	rows, err := Parse(strings.NewReader(csv), profile, nil, nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(rows) != 3 {
		t.Fatalf("expected 3 rows, got %d", len(rows))
	}
	if rows[0].Error != "" {
		t.Errorf("row 0: unexpected error: %s", rows[0].Error)
	}
	if rows[0].Date != "2018-12-15" {
		t.Errorf("row 0: expected date 2018-12-15, got %s", rows[0].Date)
	}
	if rows[1].Error != "empty date" {
		t.Errorf("row 1: expected 'empty date' error, got %q", rows[1].Error)
	}
	if rows[2].Error != "" {
		t.Errorf("row 2: unexpected error: %s", rows[2].Error)
	}
}

func TestParsePreviewWithAutoDetect_RevolutCSV(t *testing.T) {
	data := []byte(`Type,Product,Started Date,Completed Date,Description,Amount,Fee,Currency,State,Balance
Deposit,Current,2018-12-15 13:58:16,,Top-up by *9509,1.00,0.00,CHF,REVERTED,
Deposit,Current,2018-12-15 13:58:49,2018-12-15 13:59:33,Top-up by *9509,10.00,0.00,CHF,COMPLETED,10.00
`)
	profile := ImportProfile{} // fully empty — auto-detect everything
	result, err := ParsePreviewWithAutoDetect(data, profile)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.DetectedColumns == nil {
		t.Fatal("expected DetectedColumns, got nil")
	}
	if result.DetectedColumns.DateColumn != "Started Date" && result.DetectedColumns.DateColumn != "Completed Date" {
		t.Errorf("expected a date column detected, got %q", result.DetectedColumns.DateColumn)
	}
	if result.DetectedColumns.DescriptionColumn != "Description" {
		t.Errorf("expected DescriptionColumn=Description, got %q", result.DetectedColumns.DescriptionColumn)
	}
	if result.DetectedColumns.AmountColumn != "Amount" {
		t.Errorf("expected AmountColumn=Amount, got %q", result.DetectedColumns.AmountColumn)
	}
	if result.DetectedDateFormat != "2006-01-02 15:04:05" {
		t.Errorf("expected DetectedDateFormat='2006-01-02 15:04:05', got %q", result.DetectedDateFormat)
	}
	// Should have preview rows parsed
	if len(result.Rows) == 0 {
		t.Error("expected preview rows, got 0")
	}
}

func TestDetectCSVSettings_Ties(t *testing.T) {
	tcs := []struct {
		name     string
		file     string
		wantSep  string
		wantSkip int
	}{
		{name: "two separators with the same score, the first wins", file: "a;b,c\n1;2,3\n", wantSep: ",", wantSkip: 0},
		{name: "a better score wins over the order", file: "a;b,c\n1;2\n", wantSep: ";", wantSkip: 0},
		{name: "two column counts as often, the higher one wins", file: "a,b\n1,2,3\n", wantSep: ",", wantSkip: 1},
		{name: "rows with one column do not count", file: "a\nb\nc\n1,2\n", wantSep: ",", wantSkip: 3},
		{name: "only rows with one column", file: "a\nb\n", wantSep: ",", wantSkip: 0},
		{name: "empty", file: "", wantSep: ",", wantSkip: 0},
	}
	for _, tc := range tcs {
		t.Run(tc.name, func(t *testing.T) {
			if sep, skip := DetectCSVSettings([]byte(tc.file)); sep != tc.wantSep || skip != tc.wantSkip {
				t.Errorf("got separator %q and %d rows to skip, want %q and %d", sep, skip, tc.wantSep, tc.wantSkip)
			}
		})
	}
}

func TestDetectColumns_SplitLimits(t *testing.T) {
	split := DetectedColumns{DateColumn: "Date", AmountMode: "split", CreditColumn: "A", DebitColumn: "B"}
	swapped := DetectedColumns{DateColumn: "Date", AmountMode: "split", CreditColumn: "B", DebitColumn: "A"}
	tcs := []struct {
		name string
		rows [][2]string // the values of the columns A and B
		want DetectedColumns
	}{
		{name: "one value in exactly 80% of the rows", rows: [][2]string{{"1", ""}, {"", "2"}, {"3", ""}, {"", "4"}, {"5", "5"}}, want: split},
		{
			name: "one value in 75% of the rows", rows: [][2]string{{"1", ""}, {"", "2"}, {"3", ""}, {"5", "5"}},
			want: DetectedColumns{DateColumn: "Date", AmountMode: "single", AmountColumn: "A"},
		},
		{name: "rows without a value do not count", rows: [][2]string{{"1", ""}, {"", "2"}, {"", ""}, {"3", ""}, {"", "4"}, {"", " "}, {"5", "5"}}, want: split},
		{name: "one column is empty in only one of 6 rows", rows: [][2]string{{"1", ""}, {"2", ""}, {"3", ""}, {"4", ""}, {"5", ""}, {"", "6"}}, want: split},
		{name: "the first column is negative", rows: [][2]string{{"-1", ""}, {"", "2"}}, want: swapped},
		{name: "the second column is negative", rows: [][2]string{{"1", ""}, {"", "-2"}}, want: split},
		{name: "both columns are negative", rows: [][2]string{{"-1", ""}, {"", "-2"}}, want: split},
	}
	for _, tc := range tcs {
		t.Run(tc.name, func(t *testing.T) {
			var rows [][]string
			for _, r := range tc.rows {
				rows = append(rows, []string{"2026-03-01", r[0], r[1]})
			}
			got := DetectColumns([]string{"Date", "A", "B"}, rows)
			if got == nil || *got != tc.want {
				t.Errorf("got %+v, want %+v", got, tc.want)
			}
		})
	}
}

// Every case has two formats that match as many samples, so the first sample with a number above 12 decides.
func TestDetectDateFormat_DayAbove12(t *testing.T) {
	tcs := []struct {
		name    string
		samples []string
		want    string
	}{
		{name: "day first", samples: []string{"13/05/2026", "05/13/2026"}, want: "02/01/2006"},
		{name: "day second", samples: []string{"05/13/2026", "13/05/2026"}, want: "01/02/2006"},
		{name: "day third", samples: []string{"2026-03-13", "05/13/2026"}, want: "2006-01-02"},
		{name: "12 can be a month", samples: []string{"12/05/2026", "05/13/2026", "13/05/2026"}, want: "01/02/2006"},
		{name: "values without three numbers are skipped", samples: []string{"", "13", "13/05", "05/13/2026", "13/05/2026"}, want: "01/02/2006"},
		{name: "a year in the place of the day", samples: []string{"2026-03-13", "13.03.2026"}, want: "02.01.2006"},
		{name: "no number above 12", samples: []string{"01/02/2026", "03/04/2026"}, want: "02/01/2006"},
	}
	for _, tc := range tcs {
		t.Run(tc.name, func(t *testing.T) {
			if got := DetectDateFormat(tc.samples); got != tc.want {
				t.Errorf("got format %q, want %q", got, tc.want)
			}
		})
	}
}

// Parse and ParsePreview read the rows the same way. Only Parse adds the category and the duplicate, and it counts the
// skipped rows and the header in the row number.
func TestParse_RowValues(t *testing.T) {
	single := defaultProfile()
	single.SkipRows = 1
	split := single
	split.AmountMode, split.AmountColumn, split.CreditColumn, split.DebitColumn = "split", "", "Credit", "Debit"

	badDate := `invalid date "2026-03-01": parsing time "2026-03-01" as "02/01/2006": cannot parse "26-03-01" as "/"`
	tcs := []struct {
		name    string
		profile ImportProfile
		header  string
		row     string
		want    ParsedRow // of Parse, without the row number
	}{
		{name: "single", profile: single, header: "Date,Amount,Description", row: " 01/03/2026 ,-5, shop ", want: ParsedRow{Date: "2026-03-01", Description: "shop", Amount: -5, Type: "expense", CategoryID: 7}},
		{name: "duplicate", profile: single, header: "Date,Amount,Description", row: "01/03/2026,0,x", want: ParsedRow{Date: "2026-03-01", Description: "x", Type: "income", IsDuplicate: true}},
		{name: "no description cell", profile: single, header: "Date,Amount,Description", row: "01/03/2026,5", want: ParsedRow{Error: "row has fewer columns than expected"}},
		{name: "no date cell", profile: single, header: "Description,Amount,Date", row: "shop,5", want: ParsedRow{Error: "row has fewer columns than expected"}},
		{name: "empty date", profile: single, header: "Date,Amount,Description", row: " ,5,shop", want: ParsedRow{Error: "empty date"}},
		{name: "bad date", profile: single, header: "Date,Amount,Description", row: "2026-03-01,5,shop", want: ParsedRow{Error: badDate}},
		{name: "no amount cell", profile: single, header: "Date,Description,Amount", row: "01/03/2026,shop", want: ParsedRow{Date: "2026-03-01", Description: "shop", Error: `amount column "Amount" not accessible`}},
		{name: "bad amount", profile: single, header: "Date,Amount,Description", row: "01/03/2026,x1,shop", want: ParsedRow{Date: "2026-03-01", Description: "shop", Error: `invalid amount "x1": unsupported number format`}},
		{name: "credit", profile: split, header: "Date,Description,Credit,Debit", row: "01/03/2026,shop,5,", want: ParsedRow{Date: "2026-03-01", Description: "shop", Amount: 5, Type: "income", CategoryID: 7}},
		{name: "negative credit", profile: split, header: "Date,Description,Credit,Debit", row: "01/03/2026,shop,-5", want: ParsedRow{Date: "2026-03-01", Description: "shop", Amount: 5, Type: "income", CategoryID: 7}},
		{name: "debit", profile: split, header: "Date,Description,Credit,Debit", row: "01/03/2026,shop, ,5", want: ParsedRow{Date: "2026-03-01", Description: "shop", Amount: -5, Type: "expense", CategoryID: 7}},
		{name: "negative debit", profile: split, header: "Date,Description,Credit,Debit", row: "01/03/2026,shop,,-5", want: ParsedRow{Date: "2026-03-01", Description: "shop", Amount: -5, Type: "expense", CategoryID: 7}},
		{name: "credit and debit", profile: split, header: "Date,Description,Credit,Debit", row: "01/03/2026,shop,5,5", want: ParsedRow{Date: "2026-03-01", Description: "shop", Error: "both credit and debit have values"}},
		{name: "no credit and no debit cell", profile: split, header: "Date,Description,Credit,Debit", row: "01/03/2026,shop", want: ParsedRow{Date: "2026-03-01", Description: "shop", Error: "no amount found"}},
		{name: "bad credit", profile: split, header: "Date,Description,Credit,Debit", row: "01/03/2026,shop,x1,", want: ParsedRow{Date: "2026-03-01", Description: "shop", Error: `invalid credit amount "x1": unsupported number format`}},
		{name: "bad debit", profile: split, header: "Date,Description,Credit,Debit", row: "01/03/2026,shop,,x1", want: ParsedRow{Date: "2026-03-01", Description: "shop", Error: `invalid debit amount "x1": unsupported number format`}},
	}
	shop := []CategoryPattern{{Pattern: "shop"}}
	matcher := NewMatcher([]CategoryRule{
		{CategoryID: 7, Type: TypeExpense, Patterns: shop}, {CategoryID: 7, Type: TypeIncome, Patterns: shop},
	})
	existing := []ExistingTx{{Date: "2026-03-01", Amount: 0}}
	for _, tc := range tcs {
		t.Run(tc.name, func(t *testing.T) {
			file := "title\n" + tc.header + "\n" + tc.row + "\n"
			rows, err := Parse(strings.NewReader(file), tc.profile, matcher, existing)
			want := tc.want
			want.RowNumber = 3
			if err != nil || len(rows) != 1 || rows[0] != want {
				t.Errorf("Parse: got %+v (error %v), want %+v", rows, err, want)
			}

			preview, err := ParsePreview(strings.NewReader(file), tc.profile)
			want.RowNumber, want.CategoryID, want.IsDuplicate = 1, 0, false
			if err != nil || len(preview.Rows) != 1 || preview.Rows[0] != want {
				t.Errorf("ParsePreview: got %+v (error %v), want %+v", preview.Rows, err, want)
			}
		})
	}
}

func TestParse_MissingColumns(t *testing.T) {
	single := defaultProfile()
	split := single
	split.AmountMode, split.AmountColumn, split.CreditColumn, split.DebitColumn = "split", "", "Credit", "Debit"
	tcs := []struct {
		name    string
		profile ImportProfile
		header  string
		want    string // the first missing column
	}{
		{name: "all", profile: single, header: "x,y", want: "Date"},
		{name: "description and amount", profile: single, header: "Date,y", want: "Description"},
		{name: "amount", profile: single, header: "Date,Description,Credit,Debit", want: "Amount"},
		{name: "credit and debit", profile: split, header: "Date,Description,Amount", want: "Credit"},
		{name: "debit", profile: split, header: "Date,Description,Credit", want: "Debit"},
	}
	for _, tc := range tcs {
		t.Run(tc.name, func(t *testing.T) {
			want := fmt.Sprintf("required column %q not found in headers", tc.want)
			if rows, err := Parse(strings.NewReader(tc.header+"\n"), tc.profile, nil, nil); err == nil || err.Error() != want || rows != nil {
				t.Errorf("Parse: got %v, error %v, want error %q", rows, err, want)
			}
			if preview, err := ParsePreview(strings.NewReader(tc.header+"\n"), tc.profile); err == nil || err.Error() != want || preview.Headers != nil {
				t.Errorf("ParsePreview: got %+v, error %v, want error %q", preview, err, want)
			}
		})
	}
}

// The web UI gets an empty list of rows, not null.
func TestParse_HeaderOnly(t *testing.T) {
	const file = "Date,Description,Amount\n"
	if rows, err := Parse(strings.NewReader(file), defaultProfile(), nil, nil); err != nil || rows == nil || len(rows) != 0 {
		t.Errorf("Parse: got %#v, error %v, want an empty list", rows, err)
	}
	if preview, err := ParsePreview(strings.NewReader(file), defaultProfile()); err != nil || preview.Rows == nil || len(preview.Rows) != 0 {
		t.Errorf("ParsePreview: got %#v, error %v, want an empty list", preview.Rows, err)
	}
}

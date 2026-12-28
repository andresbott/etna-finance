package csvimport

import (
	"bytes"
	"encoding/json"
	"math"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"
	"unicode"
)

// The fuzz targets of the parser of uploaded bank files. `make test` runs the seeds below and the inputs in
// testdata/fuzz/; `make fuzz` explores further.

// fuzzFiles are the seed files: each separator, a preamble, one and two amount columns, and rows that must fail.
var fuzzFiles = []string{
	"Date,Description,Amount\n01/03/2026,Salary,1500.00\n02/03/2026,Grocery Store,-45.30\n",
	"Date;Description;Amount\n05.03.2026;Coffee;-8\n20.02.2026;Grocery;1.234,56\n",
	"Date\tDescription\tAmount\n2026-03-01\tSalary\t1500.00\n2026-03-02\tGrocery\t45.30-\n",
	"Account: 12345\nPeriod: March 2026\nDate,Description,Amount\n01/03/2026,Salary,1500.00\n",
	"Date,Description,Credit,Debit\n01/03/2026,Salary,1500.00,\n02/03/2026,Grocery,,45.30\n",
	"Date,Value date,Description,Amount\n01/03/2026,02/03/2026,Salary,100.00 CHF\n",
	"Date,Description,Amount\nbad-date,A,1\n01/03/2026,B,1e308\n01/03/2026,C,NaN\n,D,1\n01/03/2026\n",
	"Date,Description,Amount\n01/03/2026,\"open quote,1\n",
	"\xef\xbb\xbfDate,Description,Amount\n01/03/2026,\xff\xfe,1\n",
	"\n\n",
	"",
	bankExportCSV,
}

// checkRows fails when a row without an error has no valid date or no finite amount.
func checkRows(t *testing.T, rows []ParsedRow) {
	t.Helper()
	for _, row := range rows {
		if row.Error != "" {
			continue
		}
		if _, err := time.Parse("2006-01-02", row.Date); err != nil {
			t.Errorf("row %d has no error, but its date is invalid: %v", row.RowNumber, err)
		}
		if math.IsNaN(row.Amount) || math.IsInf(row.Amount, 0) {
			t.Errorf("row %d has no error, but its amount is %v", row.RowNumber, row.Amount)
		}
	}
}

// FuzzParsePreviewWithAutoDetect feeds the preview files and settings it was not written for. The columns are not set,
// so it guesses them, and with an empty separator it guesses the separator too.
func FuzzParsePreviewWithAutoDetect(f *testing.F) {
	for _, file := range fuzzFiles {
		f.Add([]byte(file), "", 0)
		f.Add([]byte(file), ",", 0)
		f.Add([]byte(file), ";", 5)
	}
	f.Add([]byte(fuzzFiles[0]), ",", -1)
	f.Add([]byte(fuzzFiles[0]), "\n", 0)
	f.Add([]byte(fuzzFiles[0]), "é", 0)

	f.Fuzz(func(t *testing.T, data []byte, separator string, skipRows int) {
		result, err := ParsePreviewWithAutoDetect(data, ImportProfile{CsvSeparator: separator, SkipRows: skipRows})
		if err != nil {
			return
		}
		if _, err := json.Marshal(result); err != nil {
			t.Errorf("the result does not encode to JSON: %v", err)
		}
		checkRows(t, result.Rows)
	})
}

// FuzzParse feeds the import files and profiles it was not written for. The column names are fixed: a file without them
// is only an error.
func FuzzParse(f *testing.F) {
	for _, file := range fuzzFiles {
		f.Add([]byte(file), ",", 0, "02/01/2006", false)
		f.Add([]byte(file), ",", 2, "02/01/2006", true)
		f.Add([]byte(file), ";", 0, "02.01.2006", false)
		f.Add([]byte(file), "\t", 0, "2006-01-02", false)
	}
	f.Add([]byte(fuzzFiles[0]), ",", -1, "02/01/2006", false)
	f.Add([]byte(fuzzFiles[0]), "", 0, "", false)

	matcher := NewMatcher([]CategoryRule{
		{CategoryID: 10, Type: TypeExpense, Patterns: []CategoryPattern{{Pattern: "grocery"}}},
		{CategoryID: 20, Type: TypeIncome, Patterns: []CategoryPattern{{Pattern: `^Sal\w+`, IsRegex: true}}},
	})
	existing := []ExistingTx{{Date: "2026-03-01", Amount: 1500}}

	f.Fuzz(func(t *testing.T, data []byte, separator string, skipRows int, dateFormat string, split bool) {
		profile := ImportProfile{
			CsvSeparator:      separator,
			SkipRows:          skipRows,
			DateColumn:        "Date",
			DateFormat:        dateFormat,
			DescriptionColumn: "Description",
			AmountColumn:      "Amount",
			CreditColumn:      "Credit",
			DebitColumn:       "Debit",
		}
		if split {
			profile.AmountMode = "split"
		}
		rows, err := Parse(bytes.NewReader(data), profile, matcher, existing)
		if err != nil {
			return
		}
		if _, err := json.Marshal(rows); err != nil {
			t.Errorf("the rows do not encode to JSON: %v", err)
		}
		checkRows(t, rows)
	})
}

var nonDigits = regexp.MustCompile(`[^0-9]+`)

// FuzzParseAmount checks that an amount is finite, has at most 2 decimals, and uses every digit of the text: a parser
// that stops halfway reads 2024-01-31 as 2024.
func FuzzParseAmount(f *testing.F) {
	for _, seed := range []string{
		"1234.56", "1234,56", "1.234,56", "1,234.56", "1,234", "1.234", "1.234.567", "1.234.567,89", "12,34,567",
		"-45.60", "45.60-", "-45.60-", "+45.60", "- 45.60", "1,5", "45.125", ".5", "5.", "5.-", "100,-", "-5.-", "100,--",
		"100.00 CHF", "100,00 EUR", "100.00 €", "100.00€", "45.60 DR", "12abc", "31 JAN", "2024-01-31", "31.01.2024",
		"1'234.56", "1 234,56", "1e3", "1e-3", "1e308", "1e400", "Inf", "NaN", "0x10", "0,125", "9999999999999.99",
		"9999999999999.985", "1840098039467.575", // float rounding moves these by more than half a cent
		"100 eur", "100 Fr.", "100,00 kr", "100 zł", "5.- лв.", "-45,60 Euro", "100 VES", "50 ¢", "100 GBp", "CHF 100",
		"-", ".", ",", "",
	} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, text string) {
		amount, err := parseAmount(text)
		if err != nil {
			return
		}
		if math.IsNaN(amount) || math.Abs(amount) >= maxAmount {
			t.Fatalf("parseAmount(%q) = %v, want an error", text, amount)
		}

		cents := strconv.FormatFloat(amount, 'f', 2, 64)
		if again, err := parseAmount(cents); err != nil || again != amount {
			t.Fatalf("parseAmount(%q) = %v, but parsing %s gives %v, %v", text, amount, cents, again, err)
		}

		number := strings.TrimRightFunc(text, func(r rune) bool { return r == '.' || unicode.IsLetter(r) || unicode.IsSpace(r) })
		if strings.ContainsAny(number, "eE") || len(number) > 100 {
			return // the digits of an exponent are not digits of the amount, and a long text makes the check slow
		}
		if digits := nonDigits.ReplaceAllString(text, ""); !usesDigits(amount, digits) {
			t.Fatalf("parseAmount(%q) = %v, which does not use all the digits %s", text, amount, digits)
		}
	})
}

// usesDigits reports whether amount is digits with a decimal point somewhere, rounded to 2 decimals. The rounding moves a
// value by half a cent, and near maxAmount the precision of a float64 adds up to 0.002 to that.
func usesDigits(amount float64, digits string) bool {
	for point := 0; point <= len(digits); point++ {
		want, err := strconv.ParseFloat(digits[:point]+"."+digits[point:], 64)
		if err == nil && math.Abs(math.Abs(amount)-want) <= 0.01 {
			return true
		}
	}
	return false
}

package main

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
)

// runMain runs the tool against a fake server, which refuses the paths that end with refuse. It returns the last part of
// the path of each request, in order, and the log.
func runMain(t *testing.T, refuse string) ([]string, string) {
	t.Helper()
	var paths []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path := r.URL.Path[strings.LastIndex(r.URL.Path, "/")+1:]
		paths = append(paths, path)
		if path == refuse {
			http.Error(w, "refused", http.StatusBadRequest)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]int{"id": len(paths)})
	}))
	defer server.Close()
	t.Setenv(envAPIBase, server.URL)

	var log bytes.Buffer
	before := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&log, nil)))
	defer slog.SetDefault(before)
	main()
	return paths, log.String()
}

func countCategories(categories []Category) int {
	n := len(categories)
	for _, c := range categories {
		n += countCategories(c.Children)
	}
	return n
}

// One test, because the tool keeps the new IDs in package variables: the run without instruments must come first.
func TestSampleData(t *testing.T) {
	var accounts []string
	for _, p := range Accounts {
		accounts = append(accounts, "provider")
		accounts = append(accounts, slices.Repeat([]string{"account"}, len(p.Accounts))...)
	}
	categories := slices.Concat(
		slices.Repeat([]string{"expense"}, countCategories(ExpenseCategories)),
		slices.Repeat([]string{"income"}, countCategories(IncomeCategories)),
	)
	instruments := slices.Repeat([]string{"instrument"}, len(Instruments))
	entries := slices.Repeat([]string{"entries"}, len(Entries))
	const completed = "Sample data creation completed successfully"

	// Without instruments there are no stock entries, but all other data.
	paths, log := runMain(t, "instrument")
	if want := slices.Concat(accounts, categories, instruments, entries); !slices.Equal(paths, want) {
		t.Errorf("without instruments: got requests %q, want %q", paths, want)
	}
	if got, want := strings.Count(log, "level=ERROR"), len(Instruments)+len(StockEntries); got != want || !strings.Contains(log, completed) {
		t.Errorf("without instruments: got %d errors, want %d and the last line %q", got, want, completed)
	}

	// An entry that refers to an unknown account, category or instrument logs an error.
	paths, log = runMain(t, "")
	stock := slices.Repeat([]string{"entries"}, len(StockEntries))
	if want := slices.Concat(accounts, categories, instruments, entries, stock); !slices.Equal(paths, want) {
		t.Errorf("got requests %q, want %q", paths, want)
	}
	if strings.Contains(log, "level=ERROR") || !strings.Contains(log, completed) {
		t.Errorf("got an error in the log, or no last line %q:\n%s", completed, log)
	}

	// Without categories there are no incomes and expenses. The first refused category ends its list.
	paths, log = runMain(t, "expense")
	if got := slices.Index(paths, "income") - slices.Index(paths, "expense"); got != 1 {
		t.Errorf("got %d requests for expense categories, want 1 after a refused one", got)
	}
	if !strings.Contains(log, "Failed to create expense categories") || !strings.Contains(log, completed) {
		t.Errorf("got the log without the error of the categories or without the last line:\n%s", log)
	}
}

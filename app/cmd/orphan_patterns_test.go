package cmd

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"path/filepath"
	"testing"

	"github.com/glebarez/sqlite"
	"github.com/google/go-cmp/cmp"
	"gorm.io/gorm"

	"github.com/andresbott/etna/internal/accounting"
	"github.com/andresbott/etna/internal/csvimport"
)

// A pattern of a category that does not exist has no place in the UI, so the start removes it and logs it.
func TestInitStoresDropsOrphanPatterns(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), dbFile)), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })
	cfg := defaultCfg
	cfg.DataDir = t.TempDir()
	var logs bytes.Buffer
	l := slog.New(slog.NewJSONHandler(&logs, nil))

	_, finance, imports, _, _, err := initStores(db, cfg, l)
	if err != nil {
		t.Fatal(err)
	}
	want := map[uint][]csvimport.CategoryPattern{}
	for _, categoryType := range []accounting.CategoryType{accounting.IncomeCategory, accounting.ExpenseCategory} {
		var parent uint
		for range 6 { // each one is a child of the one before
			parent, err = finance.CreateCategory(t.Context(), accounting.CategoryData{Name: "c", Type: categoryType}, parent)
			if err != nil {
				t.Fatal(err)
			}
			want[parent] = []csvimport.CategoryPattern{{Pattern: "keep"}}
		}
	}
	for id, patterns := range want {
		if err := imports.SetCategoryPatterns(t.Context(), id, patterns); err != nil {
			t.Fatal(err)
		}
	}
	for id, patterns := range map[uint][]csvimport.CategoryPattern{
		99: {{Pattern: "lost"}, {Pattern: `^UBER\s`, IsRegex: true}},
		98: {{Pattern: "gone"}},
	} {
		if err := imports.SetCategoryPatterns(t.Context(), id, patterns); err != nil {
			t.Fatal(err)
		}
	}
	// A restore of v0.11.1 to v0.11.4 could leave a rule without a category, which the next start converts.
	for _, statement := range []string{
		"CREATE TABLE db_category_rules (id INTEGER PRIMARY KEY, pattern TEXT, is_regex NUMERIC, category_id INTEGER, priority INTEGER)",
		"INSERT INTO db_category_rules (pattern, is_regex, category_id, priority) VALUES ('none', 0, 0, 1)",
	} {
		if err := db.Exec(statement).Error; err != nil {
			t.Fatal(err)
		}
	}
	if logs.Len() > 0 {
		t.Errorf("got the log %q of a start without patterns, want none", logs.String())
	}

	_, _, imports, _, _, err = initStores(db, cfg, l)
	if err != nil {
		t.Fatal(err)
	}
	got, err := imports.ListCategoryPatterns(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("unexpected patterns (-want +got):\n%s", diff)
	}
	assertOrphanWarning(t, logs.Bytes(), []string{"category 0: none", "category 98: gone", "category 99: lost", `category 99: ^UBER\s (regex)`})

	logs.Reset()
	if _, _, _, _, _, err = initStores(db, cfg, l); err != nil {
		t.Fatal(err)
	}
	if logs.Len() > 0 {
		t.Errorf("got the log %q of a start with nothing to delete, want none", logs.String())
	}
}

// assertOrphanWarning checks that the log is one warning with these patterns.
func assertOrphanWarning(t *testing.T, log []byte, want []string) {
	t.Helper()
	var line struct {
		Level    string
		Patterns []string
	}
	if err := json.Unmarshal(log, &line); err != nil { // it also fails for a second line
		t.Fatalf("got the log %q, want one line: %v", log, err)
	}
	if line.Level != "WARN" {
		t.Errorf("got the level %q, want WARN", line.Level)
	}
	if diff := cmp.Diff(want, line.Patterns); diff != "" {
		t.Errorf("unexpected patterns in the log (-want +got):\n%s", diff)
	}
}

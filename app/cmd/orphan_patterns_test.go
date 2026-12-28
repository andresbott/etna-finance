package cmd

import (
	"path/filepath"
	"testing"

	"github.com/glebarez/sqlite"
	"github.com/google/go-cmp/cmp"
	"gorm.io/gorm"

	"github.com/andresbott/etna/internal/accounting"
	"github.com/andresbott/etna/internal/csvimport"
)

// A pattern of a category that does not exist has no place in the UI, so the start removes it.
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

	_, finance, imports, _, _, err := initStores(db, cfg)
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
	if err := imports.SetCategoryPatterns(t.Context(), 99, []csvimport.CategoryPattern{{Pattern: "lost"}}); err != nil {
		t.Fatal(err)
	}

	_, _, imports, _, _, err = initStores(db, cfg)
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
}

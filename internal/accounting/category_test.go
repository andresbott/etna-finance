package accounting

import (
	"sort"
	"testing"

	"github.com/go-bumbu/testdbs"
	"github.com/google/go-cmp/cmp"
	"github.com/google/go-cmp/cmp/cmpopts"
)

// since almost all the logic is delegated to the closure-tree library
// this test is just a simple smoke test.
func TestStore_CategorySmoke(t *testing.T) {
	for _, db := range testdbs.DBs() {
		// test on all DBs
		t.Run(db.DbType(), func(t *testing.T) {
			categoryTypes := map[string]CategoryType{
				"income":  IncomeCategory,
				"expense": ExpenseCategory,
			}

			// test all category Types
			for catStr, categoryType := range categoryTypes {
				t.Run(catStr, func(t *testing.T) {
					dbCon := db.ConnDbName("TestCategory")
					store, err := NewStore(dbCon, nil)
					if err != nil {
						t.Fatal(err)
					}

					ctx := t.Context()
					category := CategoryData{
						Name: "test",
						Type: categoryType,
					}
					cat1Id, err := store.CreateCategory(ctx, category, 0)
					if err != nil {
						t.Fatalf("unexpected error: %v", err)
					}

					// verify that the id is propagated back
					if cat1Id == 0 {
						t.Fatalf("income category id should not be zero")
					}

					err = store.UpdateCategory(ctx, cat1Id, CategoryData{Name: "changed", Type: categoryType})
					if err != nil {
						t.Fatalf("unexpected error: %v", err)
					}

					cat2Id, err := store.CreateCategory(ctx, category, 0)
					if err != nil {
						t.Fatalf("unexpected error: %v", err)
					}

					_, err = store.CreateCategory(ctx, CategoryData{Type: categoryType}, cat1Id)
					if err == nil {
						t.Fatal("expecting error but none got")
					}

					// ===================================
					//  move items
					// ===================================
					err = store.MoveCategory(ctx, cat1Id, cat2Id)
					if err != nil {
						t.Fatalf("unexpected error: %v", err)
					}

					// expect NO error on moving to the same node it already is
					err = store.MoveCategory(ctx, cat1Id, cat2Id)
					if err != nil {
						t.Fatalf("unexpected error: %v", err)
					}

					got, err := store.ListDescendantCategories(ctx, 0, -1, categoryType)
					if err != nil {
						t.Fatalf("unexpected error: %v", err)
					}

					want := []Category{
						{ID: cat2Id, ParentID: 0, CategoryData: CategoryData{Name: "test", Type: categoryType}},
						{ID: cat1Id, ParentID: cat2Id, CategoryData: CategoryData{Name: "changed", Type: categoryType}},
					}

					if diff := cmp.Diff(got, want); diff != "" {
						t.Errorf("unexpected result (-want +got):\n%s", diff)
					}

					// ===================================
					//  delete
					// ===================================
					err = store.DeleteCategoryRecursive(ctx, cat1Id)
					if err != nil {
						t.Fatalf("unexpected error: %v", err)
					}

					got, err = store.ListDescendantCategories(ctx, 0, -1, categoryType)
					if err != nil {
						t.Fatalf("unexpected error: %v", err)
					}

					want = []Category{
						{ID: cat2Id, ParentID: 0, CategoryData: CategoryData{Name: "test", Type: categoryType}},
					}

					if diff := cmp.Diff(got, want); diff != "" {
						t.Errorf("unexpected result (-want +got):\n%s", diff)
					}
				})
			}
		})
	}
}

// TestStore_MoveCategoryBetweenParents reproduces the bug where moving a child
// category from one parent to another causes it to appear duplicated in listings.
func TestStore_MoveCategoryBetweenParents(t *testing.T) {
	for _, db := range testdbs.DBs() {
		t.Run(db.DbType(), func(t *testing.T) {
			dbCon := db.ConnDbName("TestMoveCategoryBetweenParents")
			store, err := NewStore(dbCon, nil)
			if err != nil {
				t.Fatal(err)
			}

			ctx := t.Context()

			// Create tree:
			//   ParentA (root)
			//     └── Child (under A)
			//   ParentB (root)
			parentA, err := store.CreateCategory(ctx, CategoryData{Name: "ParentA", Type: ExpenseCategory}, 0)
			if err != nil {
				t.Fatal(err)
			}
			child, err := store.CreateCategory(ctx, CategoryData{Name: "Child", Type: ExpenseCategory}, parentA)
			if err != nil {
				t.Fatal(err)
			}
			parentB, err := store.CreateCategory(ctx, CategoryData{Name: "ParentB", Type: ExpenseCategory}, 0)
			if err != nil {
				t.Fatal(err)
			}

			// Verify initial state
			got, err := store.ListDescendantCategories(ctx, 0, -1, ExpenseCategory)
			if err != nil {
				t.Fatal(err)
			}
			if len(got) != 3 {
				t.Fatalf("expected 3 categories before move, got %d: %+v", len(got), got)
			}

			// Move Child from ParentA to ParentB
			err = store.MoveCategory(ctx, child, parentB)
			if err != nil {
				t.Fatalf("MoveCategory failed: %v", err)
			}

			// List all categories and check for duplicates
			got, err = store.ListDescendantCategories(ctx, 0, -1, ExpenseCategory)
			if err != nil {
				t.Fatal(err)
			}

			if len(got) != 3 {
				t.Errorf("expected 3 categories after move, got %d", len(got))
				for _, c := range got {
					t.Logf("  id=%d name=%s parentId=%d", c.ID, c.Name, c.ParentID)
				}
			}

			// Verify Child is now under ParentB
			want := []Category{
				{ID: parentA, ParentID: 0, CategoryData: CategoryData{Name: "ParentA", Type: ExpenseCategory}},
				{ID: parentB, ParentID: 0, CategoryData: CategoryData{Name: "ParentB", Type: ExpenseCategory}},
				{ID: child, ParentID: parentB, CategoryData: CategoryData{Name: "Child", Type: ExpenseCategory}},
			}

			sort.Slice(got, func(i, j int) bool { return got[i].ID < got[j].ID })
			sort.Slice(want, func(i, j int) bool { return want[i].ID < want[j].ID })

			if diff := cmp.Diff(got, want); diff != "" {
				t.Errorf("unexpected result (-got +want):\n%s", diff)
			}
		})
	}
}

func TestStore_CreateCategoryErrors(t *testing.T) {
	for _, db := range testdbs.DBs() {
		// test on all DBs
		t.Run(db.DbType(), func(t *testing.T) {
			tcs := []struct {
				name    string
				input   CategoryData
				wantErr string
			}{
				{
					name:    "expect error when mixing category types",
					input:   CategoryData{Name: "test", Type: ExpenseCategory},
					wantErr: ErrCategoryConstraintViolation.Error(),
				},
				{
					name:    "expect error when wrong category type",
					input:   CategoryData{Name: "test"},
					wantErr: ErrWrongCategoryType.Error(),
				},
			}

			dbCon := db.ConnDbName("TestCreateCategoryErrors")
			store, err := NewStore(dbCon, nil)
			if err != nil {
				t.Fatal(err)
			}

			// create an income
			inCatID, err := store.CreateCategory(t.Context(), CategoryData{Name: "root income", Type: IncomeCategory}, 0)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			_ = inCatID

			expCatID, err := store.CreateCategory(t.Context(), CategoryData{Name: "root expense", Type: ExpenseCategory}, 0)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			_ = expCatID

			// test all category Types
			for _, tc := range tcs {
				t.Run(tc.name, func(t *testing.T) {
					_, err = store.CreateCategory(t.Context(), tc.input, inCatID)
					if err == nil {
						t.Fatal("expected error but none got")
					}
					if err.Error() != tc.wantErr {
						t.Errorf("expected error: %s, but got %s", tc.wantErr, err.Error())
					}
				})
			}
		})
	}
}

func TestStore_UpdateCategoryErrors(t *testing.T) {
	for _, db := range testdbs.DBs() {
		// test on all DBs
		t.Run(db.DbType(), func(t *testing.T) {
			tcs := []struct {
				name    string
				input   CategoryData
				wantErr string
			}{
				{
					name:    "expect error when mixing category types",
					input:   CategoryData{Name: "test", Type: ExpenseCategory},
					wantErr: ErrCategoryConstraintViolation.Error(),
				},
				{
					name:    "expect error when wrong category type",
					input:   CategoryData{Name: "test"},
					wantErr: ErrWrongCategoryType.Error(),
				},
			}

			dbCon := db.ConnDbName("TestStore_UpdateCategoryErrors")
			store, err := NewStore(dbCon, nil)
			if err != nil {
				t.Fatal(err)
			}

			// create an income
			inCatID, err := store.CreateCategory(t.Context(), CategoryData{Name: "root income", Type: IncomeCategory}, 0)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			_ = inCatID

			expCatID, err := store.CreateCategory(t.Context(), CategoryData{Name: "root expense", Type: ExpenseCategory}, 0)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			_ = expCatID

			// test all category Types
			for _, tc := range tcs {
				t.Run(tc.name, func(t *testing.T) {
					err = store.UpdateCategory(t.Context(), inCatID, tc.input)
					if err == nil {
						t.Fatal("expected error but none got")
					}
					if err.Error() != tc.wantErr {
						t.Errorf("expected error: %s, but got %s", tc.wantErr, err.Error())
					}
				})
			}
		})
	}
}

func TestStore_MoveCategoryErrors(t *testing.T) {
	for _, db := range testdbs.DBs() {
		// test on all DBs
		t.Run(db.DbType(), func(t *testing.T) {
			tcs := []struct {
				name    string
				input   CategoryData
				wantErr string
			}{
				{
					name:    "expect error when mixing category types",
					input:   CategoryData{Name: "test", Type: ExpenseCategory},
					wantErr: ErrCategoryConstraintViolation.Error(),
				},
			}

			dbCon := db.ConnDbName("TestStore_MoveCategoryErrors")
			store, err := NewStore(dbCon, nil)
			if err != nil {
				t.Fatal(err)
			}

			// create an income
			inCatID, err := store.CreateCategory(t.Context(), CategoryData{Name: "root income", Type: IncomeCategory}, 0)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}

			// test all category Types
			for _, tc := range tcs {
				t.Run(tc.name, func(t *testing.T) {
					testCatID, err := store.CreateCategory(t.Context(), tc.input, 0)
					if err != nil {
						t.Fatalf("unexpected error: %v", err)
					}

					err = store.MoveCategory(t.Context(), inCatID, testCatID)
					if err == nil {
						t.Fatal("expected error but none got")
					}
					if err.Error() != tc.wantErr {
						t.Errorf("expected error: %s, but got %s", tc.wantErr, err.Error())
					}
				})
			}
		})
	}
}

func TestGetCategory(t *testing.T) {
	tcs := []struct {
		name    string
		id      uint
		want    Category
		tenant  string
		wantErr string
	}{
		{
			name:   "get a child income",
			tenant: tenant1,
			id:     5,
			want: Category{
				ID:           5,
				ParentID:     3,
				CategoryData: CategoryData{Name: "MSFT", Icon: "pi-microsoft", Type: IncomeCategory},
			},
		},
		{
			name:   "get a child expense",
			tenant: tenant1,
			id:     6,
			want: Category{
				ID:           6,
				ParentID:     2,
				CategoryData: CategoryData{Name: "Groceries", Icon: "pi-shopping-cart", Type: ExpenseCategory},
			},
		},
		{
			name:    "a missing category",
			tenant:  tenant1,
			id:      9999,
			wantErr: "unable to get category: " + ErrCategoryNotFound.Error(),
		},
	}

	for _, db := range testdbs.DBs() {
		t.Run(db.DbType(), func(t *testing.T) {
			dbCon := db.ConnDbName("storeGetCategory")
			store, err := NewStore(dbCon, nil)
			if err != nil {
				t.Fatal(err)
			}

			categorySampleData(t, store, sampleCategories)

			for _, tc := range tcs {
				t.Run(tc.name, func(t *testing.T) {
					got, err := store.GetCategory(t.Context(), tc.id)
					if tc.wantErr != "" {
						if err == nil {
							t.Fatalf("expected error: %s, but got none", tc.wantErr)
						}
						if err.Error() != tc.wantErr {
							t.Errorf("expected error: %s, but got %v", tc.wantErr, err.Error())
						}
					} else {
						if err != nil {
							t.Fatalf("unexpected error: %v", err)
						}

						if diff := cmp.Diff(got, tc.want, cmp.AllowUnexported(categoryIDs{})); diff != "" {
							t.Errorf("unexpected result (-got +want):\n%s", diff)
						}
					}
				})
			}
		})
	}
}

var ignoreCategoryIDFields = cmpopts.IgnoreFields(Category{},
	"ID", "ParentID")

func TestGetCategoryChildren(t *testing.T) {
	tcs := []struct {
		name    string
		catType CategoryType
		tenant  string
		wantErr string
		want    []categoryIDs
	}{
		{
			name:    "get income categories",
			catType: IncomeCategory,
			tenant:  tenant1,
			want: []categoryIDs{
				{Category: sampleCategories[4], childrenIDs: []uint{5}},
				{Category: sampleCategories[0], childrenIDs: []uint{1, 3, 4, 5}},
				{Category: sampleCategories[2], childrenIDs: []uint{3, 4, 5}},
				{Category: sampleCategories[3], childrenIDs: []uint{4}},
			},
		},
		{
			name:    "get expense categories",
			catType: ExpenseCategory,
			tenant:  tenant1,
			want: []categoryIDs{
				{Category: sampleCategories[6], childrenIDs: []uint{7, 8}},       // Bills
				{Category: sampleCategories[7], childrenIDs: []uint{8}},          // Electricity
				{Category: sampleCategories[5], childrenIDs: []uint{6}},          // Groceries
				{Category: sampleCategories[1], childrenIDs: []uint{2, 6, 7, 8}}, // Home
			},
		},
	}

	for _, db := range testdbs.DBs() {
		t.Run(db.DbType(), func(t *testing.T) {
			dbCon := db.ConnDbName("storeGetDescendants")
			store, err := NewStore(dbCon, nil)
			if err != nil {
				t.Fatal(err)
			}

			categorySampleData(t, store, sampleCategories)

			for _, tc := range tcs {
				t.Run(tc.name, func(t *testing.T) {
					ctx := t.Context()

					got, err := store.getCategoryChildren(ctx, tc.catType)
					if tc.wantErr != "" {
						if err == nil {
							t.Fatalf("expected error: %s, but got none", tc.wantErr)
						}
						if err.Error() != tc.wantErr {
							t.Errorf("expected error: %s, but got %v", tc.wantErr, err.Error())
						}
					} else {
						if err != nil {
							t.Fatalf("unexpected error: %v", err)
						}

						// Sort by Name
						sort.Slice(got, func(i, j int) bool {
							return got[i].Name < got[j].Name
						})

						if diff := cmp.Diff(got, tc.want, ignoreCategoryIDFields, cmp.AllowUnexported(categoryIDs{})); diff != "" {
							t.Errorf("unexpected result (-got +want):\n%s", diff)
						}
					}
				})
			}
		})
	}
}

var sampleCategories = []Category{
	{ID: 1, ParentID: 0, CategoryData: CategoryData{Name: "Salary", Icon: "pi-wallet", Type: IncomeCategory}},
	{ID: 2, ParentID: 0, CategoryData: CategoryData{Name: "Home", Icon: "pi-home", Type: ExpenseCategory}},
	{ID: 3, ParentID: 1, CategoryData: CategoryData{Name: "Stock benefits", Icon: "pi-chart-line", Type: IncomeCategory}},
	{ID: 4, ParentID: 3, CategoryData: CategoryData{Name: "Voo", Icon: "pi-dollar", Type: IncomeCategory}},
	{ID: 5, ParentID: 3, CategoryData: CategoryData{Name: "MSFT", Icon: "pi-microsoft", Type: IncomeCategory}},
	{ID: 6, ParentID: 2, CategoryData: CategoryData{Name: "Groceries", Icon: "pi-shopping-cart", Type: ExpenseCategory}},
	{ID: 7, ParentID: 2, CategoryData: CategoryData{Name: "Bills", Icon: "pi-file", Type: ExpenseCategory}},
	{ID: 8, ParentID: 7, CategoryData: CategoryData{Name: "Electricity", Icon: "pi-bolt", Type: ExpenseCategory}},
}

func categorySampleData(t *testing.T, store *Store, categories []Category) {
	t.Helper()
	// =========================================
	// create accounts
	// =========================================

	for _, cat := range categories {
		_, err := store.CreateCategory(t.Context(), cat.CategoryData, cat.ParentID)
		if err != nil {
			t.Fatalf("error creating account 1: %v", err)
		}
	}
}

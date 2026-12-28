package finance

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/glebarez/sqlite"
	"github.com/google/go-cmp/cmp"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"github.com/andresbott/etna/internal/accounting"
	"github.com/andresbott/etna/internal/csvimport"
)

// categoryAPI calls the category handlers for one type of category.
type categoryAPI struct {
	h      *CategoryHandler
	create http.Handler
	list   http.Handler
	update func(uint) http.Handler
	delete func(uint) http.Handler
}

// categoryAPIs returns the API of the income and of the expense categories, each with its own database.
func categoryAPIs(t *testing.T) map[string]categoryAPI {
	t.Helper()
	apis := map[string]categoryAPI{}
	for _, categoryType := range []string{IncomeCategoryType, ExpenseCategoryType} {
		db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "test.db")), &gorm.Config{Logger: logger.Discard})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { closeDB(t, db) })
		store, err := accounting.NewStore(db, nil)
		if err != nil {
			t.Fatal(err)
		}
		patterns, err := csvimport.NewStore(db)
		if err != nil {
			t.Fatal(err)
		}
		h := &CategoryHandler{DB: db, Store: store, Patterns: patterns}
		if categoryType == IncomeCategoryType {
			apis[categoryType] = categoryAPI{h: h, create: h.CreateIncome(), list: h.ListIncome(0), update: h.UpdateIncome, delete: h.DeleteIncome}
		} else {
			apis[categoryType] = categoryAPI{h: h, create: h.CreateExpense(), list: h.ListExpense(0), update: h.UpdateExpense, delete: h.DeleteExpense}
		}
	}
	return apis
}

func call(t *testing.T, handler http.Handler, body string, wantStatus int) string {
	t.Helper()
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/", strings.NewReader(body)))
	if rec.Code != wantStatus {
		t.Fatalf("got status %d (%s), want %d", rec.Code, rec.Body.String(), wantStatus)
	}
	return rec.Body.String()
}

func (api categoryAPI) mustCreate(t *testing.T, body string) uint {
	t.Helper()
	var created categoryPayload
	if err := json.Unmarshal([]byte(call(t, api.create, body, http.StatusOK)), &created); err != nil {
		t.Fatal(err)
	}
	return created.ID
}

// assertList compares the category list, with one line of JSON per category.
func (api categoryAPI) assertList(t *testing.T, want ...string) {
	t.Helper()
	var list struct {
		Items []json.RawMessage `json:"items"`
	}
	if err := json.Unmarshal([]byte(call(t, api.list, "", http.StatusOK)), &list); err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, item := range list.Items {
		got = append(got, string(item))
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("unexpected categories (-want +got):\n%s", diff)
	}
}

func (api categoryAPI) assertPatterns(t *testing.T, want map[uint][]csvimport.CategoryPattern) {
	t.Helper()
	got, err := api.h.Patterns.ListCategoryPatterns(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("unexpected patterns (-want +got):\n%s", diff)
	}
}

const (
	withPatterns   = `{"name":"a","patterns":[{"pattern":"x","isRegex":false},{"pattern":"^y","isRegex":true}]}`
	storedPatterns = `{"id":1,"name":"a","description":"","icon":"","patterns":[{"pattern":"x","isRegex":false},{"pattern":"^y","isRegex":true}]}`
	invalidRegex   = `"patterns":[{"pattern":"new"},{"pattern":"[","isRegex":true}]`
)

func TestCategoryPatterns_Create(t *testing.T) {
	for name, api := range categoryAPIs(t) {
		t.Run(name, func(t *testing.T) {
			if got := call(t, api.create, withPatterns, http.StatusOK); got != storedPatterns {
				t.Errorf("got the answer %s, want %s", got, storedPatterns)
			}
			api.mustCreate(t, `{"name":"b"}`)
			api.assertList(t, storedPatterns, `{"id":2,"name":"b","description":"","icon":"","patterns":[]}`)

			// Without its patterns, the category is not created either
			answer := call(t, api.create, `{"name":"c",`+invalidRegex+`}`, http.StatusUnprocessableEntity)
			if !strings.Contains(answer, `"["`) {
				t.Errorf("the answer %q does not name the pattern", answer)
			}
			api.assertList(t, storedPatterns, `{"id":2,"name":"b","description":"","icon":"","patterns":[]}`)
		})
	}
}

// Parallel saves wait for each other. This fails with "database is locked" when a transaction reads before it writes.
func TestCategoryPatterns_ParallelCreate(t *testing.T) {
	for name, api := range categoryAPIs(t) {
		t.Run(name, func(t *testing.T) {
			// The same settings as in app/cmd/server.go
			sqlDB, err := api.h.DB.DB()
			if err != nil {
				t.Fatal(err)
			}
			sqlDB.SetMaxOpenConns(10)
			for _, pragma := range []string{"PRAGMA journal_mode=WAL", "PRAGMA busy_timeout=5000"} {
				if err := api.h.DB.Exec(pragma).Error; err != nil {
					t.Fatal(err)
				}
			}

			answers := make([]*httptest.ResponseRecorder, 20)
			start := make(chan struct{})
			var wg sync.WaitGroup
			for i := range answers {
				answers[i] = httptest.NewRecorder()
				req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/", strings.NewReader(`{"name":"a","patterns":[{"pattern":"p"}]}`))
				wg.Go(func() {
					<-start
					api.create.ServeHTTP(answers[i], req)
				})
			}
			close(start)
			wg.Wait()

			want := map[uint][]csvimport.CategoryPattern{}
			for i, answer := range answers {
				if answer.Code != http.StatusOK {
					t.Errorf("create %d: got status %d (%s), want %d", i, answer.Code, answer.Body.String(), http.StatusOK)
				}
				want[uint(i+1)] = []csvimport.CategoryPattern{{Pattern: "p"}}
			}
			api.assertPatterns(t, want)
		})
	}
}

func TestCategoryPatterns_Update(t *testing.T) {
	for name, api := range categoryAPIs(t) {
		t.Run(name, func(t *testing.T) {
			id := api.mustCreate(t, withPatterns)
			parent := api.mustCreate(t, `{"name":"b"}`)

			call(t, api.update(id), fmt.Sprintf(`{"name":"new","parentId":%d,%s}`, parent, invalidRegex), http.StatusUnprocessableEntity)
			listed := []string{storedPatterns, `{"id":2,"name":"b","description":"","icon":"","patterns":[]}`}
			api.assertList(t, listed...)

			// Without the field, the patterns stay
			call(t, api.update(id), `{"name":"a","description":"","icon":""}`, http.StatusOK)
			api.assertList(t, listed...)

			call(t, api.update(id), `{"name":"a","patterns":[{"pattern":"z"}]}`, http.StatusOK)
			api.assertPatterns(t, map[uint][]csvimport.CategoryPattern{id: {{Pattern: "z"}}})

			call(t, api.update(id), `{"name":"a","patterns":[]}`, http.StatusOK)
			api.assertPatterns(t, map[uint][]csvimport.CategoryPattern{})

			call(t, api.update(99), withPatterns, http.StatusNotFound)
			api.assertPatterns(t, map[uint][]csvimport.CategoryPattern{})
		})
	}
}

func TestCategoryPatterns_Delete(t *testing.T) {
	for name, api := range categoryAPIs(t) {
		t.Run(name, func(t *testing.T) {
			const child = `{"name":"c","parentId":%d,"patterns":[{"pattern":"p"}]}`
			id := api.mustCreate(t, withPatterns)
			api.mustCreate(t, fmt.Sprintf(child, api.mustCreate(t, fmt.Sprintf(child, id))))
			other := api.mustCreate(t, `{"name":"other","patterns":[{"pattern":"keep"}]}`)

			call(t, api.delete(id), "", http.StatusOK)
			api.assertPatterns(t, map[uint][]csvimport.CategoryPattern{other: {{Pattern: "keep"}}})
		})
	}
}

// otherType gives the other one of the two category types.
var otherType = map[string]string{IncomeCategoryType: ExpenseCategoryType, ExpenseCategoryType: IncomeCategoryType}

// A save with a category or a parent that does not fit changes nothing.
func TestCategoryPatterns_SaveRefused(t *testing.T) {
	const (
		id    = 1
		other = 2 // of the other type
		body  = `{"name":"new","parentId":%d,"patterns":[{"pattern":"new"}]}`
	)
	tests := []struct {
		name    string
		handler func(api categoryAPI, categoryType string) http.Handler
		parent  uint
		want    int
	}{
		{
			name: "update through the route of the other type",
			handler: func(api categoryAPI, categoryType string) http.Handler {
				return api.h.updateCategory(id, otherType[categoryType])
			},
			want: http.StatusConflict,
		},
		{
			name:    "update with a parent of the other type",
			handler: func(api categoryAPI, _ string) http.Handler { return api.update(id) },
			parent:  other, want: http.StatusConflict,
		},
		{
			name:    "create under a parent of the other type",
			handler: func(api categoryAPI, _ string) http.Handler { return api.create },
			parent:  other, want: http.StatusConflict,
		},
		{
			name:    "create under a missing parent",
			handler: func(api categoryAPI, _ string) http.Handler { return api.create },
			parent:  99, want: http.StatusNotFound,
		},
	}
	for _, tc := range tests {
		for name, api := range categoryAPIs(t) {
			t.Run(tc.name+"/"+name, func(t *testing.T) {
				api.mustCreate(t, withPatterns)
				call(t, api.h.createCategory(otherType[name]), `{"name":"other","patterns":[{"pattern":"keep"}]}`, http.StatusOK)

				call(t, tc.handler(api, name), fmt.Sprintf(body, tc.parent), tc.want)
				api.assertList(t, storedPatterns)
				otherAPI := categoryAPI{h: api.h, list: api.h.listCategory(0, otherType[name])}
				otherAPI.assertList(t, `{"id":2,"name":"other","description":"","icon":"","patterns":[{"pattern":"keep","isRegex":false}]}`)
				api.assertPatterns(t, map[uint][]csvimport.CategoryPattern{
					id:    {{Pattern: "x"}, {Pattern: "^y", IsRegex: true}},
					other: {{Pattern: "keep"}},
				})
			})
		}
	}
}

// The route of the other type deletes nothing.
func TestCategoryPatterns_DeleteOtherType(t *testing.T) {
	for name, api := range categoryAPIs(t) {
		t.Run(name, func(t *testing.T) {
			id := api.mustCreate(t, withPatterns)
			child := api.mustCreate(t, fmt.Sprintf(`{"name":"c","parentId":%d,"patterns":[{"pattern":"p"}]}`, id))

			call(t, api.h.deleteRecurseCategory(id, otherType[name]), "", http.StatusConflict)
			api.assertList(t, storedPatterns, `{"id":2,"parentId":1,"name":"c","description":"","icon":"","patterns":[{"pattern":"p","isRegex":false}]}`)
			api.assertPatterns(t, map[uint][]csvimport.CategoryPattern{
				id:    {{Pattern: "x"}, {Pattern: "^y", IsRegex: true}},
				child: {{Pattern: "p"}},
			})

			call(t, api.delete(99), "", http.StatusNotFound)
		})
	}
}

// The matcher uses the patterns of all levels, so the list must show all of them.
func TestCategoryPatterns_ListAllLevels(t *testing.T) {
	for name, api := range categoryAPIs(t) {
		t.Run(name, func(t *testing.T) {
			const levels = 6
			want := []string{`{"id":1,"name":"n","description":"","icon":"","patterns":[{"pattern":"p","isRegex":false}]}`}
			parent := api.mustCreate(t, `{"name":"n","patterns":[{"pattern":"p"}]}`)
			for range levels - 1 {
				id := api.mustCreate(t, fmt.Sprintf(`{"name":"n","parentId":%d,"patterns":[{"pattern":"p"}]}`, parent))
				want = append(want, fmt.Sprintf(`{"id":%d,"parentId":%d,"name":"n","description":"","icon":"","patterns":[{"pattern":"p","isRegex":false}]}`, id, parent))
				parent = id
			}
			api.assertList(t, want...)
		})
	}
}

// A list without the patterns would look like a category without any, and the next save would delete them. A list without
// the categories would look like there are none.
func TestCategoryPatterns_ListError(t *testing.T) {
	for _, table := range []string{"db_category_patterns", "db_categories"} {
		for name, api := range categoryAPIs(t) {
			t.Run(table+"/"+name, func(t *testing.T) {
				api.mustCreate(t, withPatterns)
				if err := api.h.DB.Exec("DROP TABLE " + table).Error; err != nil {
					t.Fatal(err)
				}
				call(t, api.list, "", http.StatusInternalServerError)
			})
		}
	}
}

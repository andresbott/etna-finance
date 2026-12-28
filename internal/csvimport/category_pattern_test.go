package csvimport

import (
	"errors"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
)

func setPatterns(t *testing.T, store *Store, categoryID uint, patterns ...CategoryPattern) {
	t.Helper()
	if err := store.SetCategoryPatterns(t.Context(), categoryID, patterns); err != nil {
		t.Fatal(err)
	}
}

func assertPatterns(t *testing.T, store *Store, want map[uint][]CategoryPattern) {
	t.Helper()
	got, err := store.ListCategoryPatterns(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("unexpected patterns (-want +got):\n%s", diff)
	}
}

func TestSetCategoryPatterns(t *testing.T) {
	store := newTestStore(t)
	other := []CategoryPattern{{Pattern: "OTHER"}}
	setPatterns(t, store, 6, other...)

	first := []CategoryPattern{{Pattern: "AMAZON"}, {Pattern: `^UBER\s`, IsRegex: true}}
	setPatterns(t, store, 5, first...)
	assertPatterns(t, store, map[uint][]CategoryPattern{5: first, 6: other})

	setPatterns(t, store, 5, CategoryPattern{Pattern: "LIDL"})
	assertPatterns(t, store, map[uint][]CategoryPattern{5: {{Pattern: "LIDL"}}, 6: other})

	setPatterns(t, store, 5)
	assertPatterns(t, store, map[uint][]CategoryPattern{6: other})
}

func TestSetCategoryPatterns_Duplicates(t *testing.T) {
	store := newTestStore(t)
	setPatterns(t, store, 5, CategoryPattern{Pattern: "A"}, CategoryPattern{Pattern: "A"}, CategoryPattern{Pattern: "A", IsRegex: true})
	assertPatterns(t, store, map[uint][]CategoryPattern{5: {{Pattern: "A"}, {Pattern: "A", IsRegex: true}}})
}

func TestSetCategoryPatterns_Invalid(t *testing.T) {
	for _, tc := range []struct {
		name       string
		categoryID uint
		pattern    CategoryPattern
		wantText   string
	}{
		{"no category", 0, CategoryPattern{Pattern: "A"}, "category"},
		{"empty pattern", 5, CategoryPattern{}, "empty"},
		{"invalid regex", 5, CategoryPattern{Pattern: "[", IsRegex: true}, `"["`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			store := newTestStore(t)
			setPatterns(t, store, 5, CategoryPattern{Pattern: "OLD"})

			err := store.SetCategoryPatterns(t.Context(), tc.categoryID, []CategoryPattern{{Pattern: "NEW"}, tc.pattern})
			var invalid ValidationError
			if !errors.As(err, &invalid) || !strings.Contains(err.Error(), tc.wantText) {
				t.Errorf("got error %v, want a validation error with %q", err, tc.wantText)
			}
			assertPatterns(t, store, map[uint][]CategoryPattern{5: {{Pattern: "OLD"}}})
		})
	}
}

func TestDeleteCategoryPatterns(t *testing.T) {
	store := newTestStore(t)
	a, b := []CategoryPattern{{Pattern: "A"}}, []CategoryPattern{{Pattern: "B"}}
	setPatterns(t, store, 5, a...)
	setPatterns(t, store, 6, b...)

	if err := store.DeleteCategoryPatterns(t.Context(), nil); err != nil {
		t.Fatal(err)
	}
	assertPatterns(t, store, map[uint][]CategoryPattern{5: a, 6: b})

	if err := store.DeleteCategoryPatterns(t.Context(), []uint{5}); err != nil {
		t.Fatal(err)
	}
	assertPatterns(t, store, map[uint][]CategoryPattern{6: b})
}

func TestKeepCategoryPatterns(t *testing.T) {
	store := newTestStore(t)
	a, b := []CategoryPattern{{Pattern: "A"}}, []CategoryPattern{{Pattern: "Z"}, {Pattern: `^B\s`, IsRegex: true}}
	setPatterns(t, store, 5, a...)
	setPatterns(t, store, 6, b...)

	for _, step := range []struct {
		name                    string
		keep                    []uint
		wantDeleted, wantStored map[uint][]CategoryPattern
	}{
		{"one category", []uint{5}, map[uint][]CategoryPattern{6: b}, map[uint][]CategoryPattern{5: a}},
		{"nothing to delete", []uint{5}, map[uint][]CategoryPattern{}, map[uint][]CategoryPattern{5: a}},
		{"without any category, no pattern can stay", nil, map[uint][]CategoryPattern{5: a}, map[uint][]CategoryPattern{}},
	} {
		deleted, err := store.KeepCategoryPatterns(t.Context(), step.keep)
		if err != nil {
			t.Fatalf("%s: %v", step.name, err)
		}
		if diff := cmp.Diff(step.wantDeleted, deleted); diff != "" {
			t.Errorf("%s: unexpected deleted patterns (-want +got):\n%s", step.name, diff)
		}
		assertPatterns(t, store, step.wantStored)
	}
}

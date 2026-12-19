package csvimport

import (
	"errors"
	"testing"
)

// The deletion of a category keeps its rules, so a backup can have a rule without a category.
func TestRestoreCategoryRuleGroup(t *testing.T) {
	store := newTestStore(t)
	g := validCategoryRuleGroup()
	g.CategoryID = 0
	g.Patterns = []CategoryRulePattern{{Pattern: "AMAZON"}}

	id, err := store.RestoreCategoryRuleGroup(t.Context(), g)
	if err != nil {
		t.Fatal(err)
	}
	got, err := store.GetCategoryRuleGroup(t.Context(), id)
	if err != nil {
		t.Fatal(err)
	}
	if got.CategoryID != 0 || got.Name != g.Name || len(got.Patterns) != 1 {
		t.Errorf("got %+v, want the rule group without a category", got)
	}

	for name, edit := range map[string]func(g *CategoryRuleGroup){
		"no name":       func(g *CategoryRuleGroup) { g.Name = "" },
		"invalid regex": func(g *CategoryRuleGroup) { g.Patterns = []CategoryRulePattern{{Pattern: "[", IsRegex: true}} },
	} {
		t.Run(name, func(t *testing.T) {
			bad := g
			edit(&bad)
			var invalid ValidationError
			if _, err := store.RestoreCategoryRuleGroup(t.Context(), bad); !errors.As(err, &invalid) {
				t.Errorf("got error %v, want a ValidationError", err)
			}
		})
	}
}

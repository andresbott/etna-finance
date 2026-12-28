package csvimport

import (
	"context"
	"fmt"

	"github.com/andresbott/etna/internal/accounting"
	"github.com/andresbott/etna/internal/csvimport"
)

// loadCategoryRules returns all income and expense categories with their patterns, also the ones without any pattern.
func (h *ImportHandler) loadCategoryRules(ctx context.Context) ([]csvimport.CategoryRule, error) {
	patterns, err := h.CsvStore.ListCategoryPatterns(ctx)
	if err != nil {
		return nil, fmt.Errorf("unable to list category patterns: %w", err)
	}
	var rules []csvimport.CategoryRule
	for _, kind := range []struct {
		name         string
		categoryType accounting.CategoryType
	}{
		{csvimport.TypeIncome, accounting.IncomeCategory},
		{csvimport.TypeExpense, accounting.ExpenseCategory},
	} {
		categories, err := h.FinStore.ListDescendantCategories(ctx, 0, -1, kind.categoryType)
		if err != nil {
			return nil, fmt.Errorf("unable to list %s categories: %w", kind.name, err)
		}
		paths := categoryPaths(categories)
		for _, c := range categories {
			rules = append(rules, csvimport.CategoryRule{
				CategoryID: c.ID, CategoryName: c.Name, CategoryPath: paths[c.ID], Type: kind.name, Patterns: patterns[c.ID],
			})
		}
	}
	return rules, nil
}

// categoryPaths returns the path of each category by ID, such as "Food / Other". A top-level category has only its name.
func categoryPaths(categories []accounting.Category) map[uint]string {
	byID := make(map[uint]accounting.Category, len(categories))
	for _, c := range categories {
		byID[c.ID] = c
	}
	paths := make(map[uint]string, len(categories))
	for _, c := range categories {
		path := c.Name
		for parent, ok := byID[c.ParentID]; ok; parent, ok = byID[parent.ParentID] {
			path = parent.Name + " / " + path
		}
		paths[c.ID] = path
	}
	return paths
}

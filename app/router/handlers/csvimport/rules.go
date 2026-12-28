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
		for _, c := range categories {
			rules = append(rules, csvimport.CategoryRule{
				CategoryID: c.ID, CategoryName: c.Name, Type: kind.name, Patterns: patterns[c.ID],
			})
		}
	}
	return rules, nil
}

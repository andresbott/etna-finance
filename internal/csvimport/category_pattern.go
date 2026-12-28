package csvimport

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"regexp"
	"slices"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type dbCategoryPattern struct {
	ID         uint   `gorm:"primarykey"`
	CategoryID uint   `gorm:"not null;index"`
	Pattern    string `gorm:"not null"`
	IsRegex    bool   `gorm:"not null"`
}

// CategoryPattern matches the description of a transaction, and so gives it the category that owns the pattern.
// A plain pattern matches a part of the description and ignores case. A regex matches as written.
type CategoryPattern struct {
	Pattern string
	IsRegex bool
}

func (p CategoryPattern) validate() error {
	if p.Pattern == "" {
		return ValidationError("pattern cannot be empty")
	}
	if p.IsRegex {
		if _, err := regexp.Compile(p.Pattern); err != nil {
			return ValidationError(fmt.Sprintf("invalid regex pattern %q: %v", p.Pattern, err))
		}
	}
	return nil
}

// SetCategoryPatterns replaces all patterns of a category. It stores the same pattern only once.
func (s *Store) SetCategoryPatterns(ctx context.Context, categoryID uint, patterns []CategoryPattern) error {
	if categoryID == 0 {
		return ValidationError("a pattern needs a category")
	}
	for _, p := range patterns {
		if err := p.validate(); err != nil {
			return err
		}
	}
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("category_id = ?", categoryID).Delete(&dbCategoryPattern{}).Error; err != nil {
			return err
		}
		return insertPatterns(tx, categoryID, patterns)
	})
}

// insertPatterns adds patterns to a category that has none. It leaves out duplicates.
func insertPatterns(tx *gorm.DB, categoryID uint, patterns []CategoryPattern) error {
	seen := make(map[CategoryPattern]bool, len(patterns))
	rows := make([]dbCategoryPattern, 0, len(patterns))
	for _, p := range patterns {
		if seen[p] {
			continue
		}
		seen[p] = true
		rows = append(rows, dbCategoryPattern{CategoryID: categoryID, Pattern: p.Pattern, IsRegex: p.IsRegex})
	}
	if len(rows) == 0 {
		return nil
	}
	return tx.Create(&rows).Error
}

// ListCategoryPatterns returns the patterns by category ID. A category without patterns has no entry.
func (s *Store) ListCategoryPatterns(ctx context.Context) (map[uint][]CategoryPattern, error) {
	var rows []dbCategoryPattern
	if err := s.db.WithContext(ctx).Order("id ASC").Find(&rows).Error; err != nil {
		return nil, err
	}
	return patternsByCategory(rows), nil
}

func patternsByCategory(rows []dbCategoryPattern) map[uint][]CategoryPattern {
	patterns := make(map[uint][]CategoryPattern)
	for _, row := range rows {
		patterns[row.CategoryID] = append(patterns[row.CategoryID], CategoryPattern{Pattern: row.Pattern, IsRegex: row.IsRegex})
	}
	return patterns
}

// DescribePatterns returns one text per pattern for the log, ordered by category ID.
func DescribePatterns(patterns map[uint][]CategoryPattern) []string {
	var texts []string
	for _, id := range slices.Sorted(maps.Keys(patterns)) {
		for _, p := range patterns[id] {
			text := fmt.Sprintf("category %d: %s", id, p.Pattern)
			if p.IsRegex {
				text += " (regex)"
			}
			texts = append(texts, text)
		}
	}
	return texts
}

// DeleteCategoryPatterns deletes the patterns of these categories. It always runs a write, also without any category.
func (s *Store) DeleteCategoryPatterns(ctx context.Context, categoryIDs []uint) error {
	return s.db.WithContext(ctx).Where("category_id IN ?", categoryIDs).Delete(&dbCategoryPattern{}).Error
}

// KeepCategoryPatterns deletes the patterns of all categories but these. It returns the deleted patterns by category ID.
func (s *Store) KeepCategoryPatterns(ctx context.Context, categoryIDs []uint) (map[uint][]CategoryPattern, error) {
	query := s.db.WithContext(ctx)
	if len(categoryIDs) == 0 {
		// NOT IN with an empty list becomes NOT IN (NULL), which matches no row.
		query = query.Where("1 = 1")
	} else {
		query = query.Where("category_id NOT IN ?", categoryIDs)
	}
	// RETURNING makes the delete itself list its rows, so the two always agree. It gives them in no fixed order.
	var deleted []dbCategoryPattern
	if err := query.Clauses(clause.Returning{}).Delete(&deleted).Error; err != nil {
		return nil, err
	}
	slices.SortFunc(deleted, func(a, b dbCategoryPattern) int { return cmp.Compare(a.ID, b.ID) })
	return patternsByCategory(deleted), nil
}

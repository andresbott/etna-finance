package csvimport

import (
	"fmt"
	"maps"
	"slices"

	"gorm.io/gorm"
)

// The tables of older versions. First each rule had its own category and priority. Then a rule group had them, with a
// list of patterns.
const (
	oldRulesTable        = "db_category_rules"
	oldRuleGroupsTable   = "db_category_rule_groups"
	oldRulePatternsTable = "db_category_rule_patterns"
)

type oldPattern struct {
	CategoryID uint
	Pattern    string
	IsRegex    bool
}

// migrateOldRules moves the patterns of the older tables to their categories, ordered by the old priority, and drops the
// tables. The patterns of a rule without a category get the category 0, so that the caller finds them with
// KeepCategoryPatterns and can log them.
func migrateOldRules(db *gorm.DB) error {
	return db.Transaction(func(tx *gorm.DB) error {
		old, err := readOldPatterns(tx)
		if err != nil {
			return err
		}
		patterns := make(map[uint][]CategoryPattern)
		for _, p := range old {
			patterns[p.CategoryID] = append(patterns[p.CategoryID], CategoryPattern{Pattern: p.Pattern, IsRegex: p.IsRegex})
		}
		for _, id := range slices.Sorted(maps.Keys(patterns)) {
			if err := insertPatterns(tx, id, patterns[id]); err != nil {
				return fmt.Errorf("store the patterns of category %d: %w", id, err)
			}
		}

		// The patterns have a foreign key to their groups, so they go first.
		for _, table := range []string{oldRulePatternsTable, oldRuleGroupsTable, oldRulesTable} {
			if err := tx.Migrator().DropTable(table); err != nil {
				return fmt.Errorf("drop the table %s: %w", table, err)
			}
		}
		return nil
	})
}

// readOldPatterns returns the patterns of the older tables that exist, in the order in which the old rules applied.
func readOldPatterns(tx *gorm.DB) ([]oldPattern, error) {
	var groups, rules []oldPattern
	if tx.Migrator().HasTable(oldRuleGroupsTable) && tx.Migrator().HasTable(oldRulePatternsTable) {
		err := tx.Table(oldRulePatternsTable + " AS p").
			Joins("JOIN " + oldRuleGroupsTable + " AS g ON g.id = p.group_id").
			Order("g.position, g.id, p.id").
			Select("g.category_id, p.pattern, p.is_regex").Scan(&groups).Error
		if err != nil {
			return nil, fmt.Errorf("read the rule groups: %w", err)
		}
	}
	if tx.Migrator().HasTable(oldRulesTable) {
		err := tx.Table(oldRulesTable).Order("priority, id").Select("category_id, pattern, is_regex").Scan(&rules).Error
		if err != nil {
			return nil, fmt.Errorf("read the rules: %w", err)
		}
	}
	return append(groups, rules...), nil
}

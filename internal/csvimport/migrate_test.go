package csvimport

import (
	"path/filepath"
	"testing"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// The tables of the older versions, as GORM made them.
const (
	createRuleGroups = "CREATE TABLE `db_category_rule_groups` (`id` integer PRIMARY KEY AUTOINCREMENT,`name` text NOT NULL," +
		"`category_id` integer NOT NULL,`position` integer NOT NULL,`created_at` datetime,`updated_at` datetime)"
	createRulePatterns = "CREATE TABLE `db_category_rule_patterns` (`id` integer PRIMARY KEY AUTOINCREMENT,`group_id` integer NOT NULL," +
		"`pattern` text NOT NULL,`is_regex` numeric DEFAULT false,`created_at` datetime,`updated_at` datetime," +
		"CONSTRAINT `fk_db_category_rule_groups_patterns` FOREIGN KEY (`group_id`) REFERENCES `db_category_rule_groups`(`id`))"
	createOldRules = "CREATE TABLE `db_category_rules` (`id` integer PRIMARY KEY AUTOINCREMENT,`pattern` text NOT NULL," +
		"`is_regex` numeric DEFAULT false,`category_id` integer NOT NULL,`priority` integer NOT NULL)"
)

func migrationDB(t *testing.T, statements ...string) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "test.db")), &gorm.Config{Logger: logger.Discard})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })
	for _, statement := range statements {
		if err := db.Exec(statement).Error; err != nil {
			t.Fatal(err)
		}
	}
	return db
}

func TestMigrateRules(t *testing.T) {
	groups := []string{
		createRuleGroups, createRulePatterns,
		"INSERT INTO db_category_rule_groups (id, name, category_id, position) VALUES (1, 'g', 5, 2), (2, 'g', 5, 1), (3, 'g', 0, 0), (4, 'g', 6, 0), (5, 'g', 5, 2)",
		"INSERT INTO db_category_rule_patterns (group_id, pattern, is_regex) VALUES (5, 'd', 0), (1, 'b', 0), (2, 'a', 0), (2, 'b', 0), (1, 'b', 1), (3, 'c', 0), (4, '[', 1)",
	}
	oldRules := []string{
		createOldRules,
		"INSERT INTO db_category_rules (id, pattern, is_regex, category_id, priority) VALUES (1, 'z', 0, 5, 2), (2, 'y', 1, 5, 1), (3, 'x', 0, 5, 1), (4, 'w', 0, 0, 1)",
	}
	fromGroups := []CategoryPattern{{Pattern: "a"}, {Pattern: "b"}, {Pattern: "b", IsRegex: true}, {Pattern: "d"}}
	fromOldRules := []CategoryPattern{{Pattern: "y", IsRegex: true}, {Pattern: "x"}, {Pattern: "z"}}
	invalid := []CategoryPattern{{Pattern: "[", IsRegex: true}} // kept as it is: the user can correct it
	// Rules without a category move too: the app deletes them after the migration and logs their patterns.
	groupWithout, oldRuleWithout := CategoryPattern{Pattern: "c"}, CategoryPattern{Pattern: "w"}

	for _, tc := range []struct {
		name       string
		statements []string
		want       map[uint][]CategoryPattern
	}{
		{"new database", nil, map[uint][]CategoryPattern{}},
		{"rule groups", groups, map[uint][]CategoryPattern{0: {groupWithout}, 5: fromGroups, 6: invalid}},
		{"oldest rules", oldRules, map[uint][]CategoryPattern{0: {oldRuleWithout}, 5: fromOldRules}},
		{"both", append(append([]string{}, groups...), oldRules...), map[uint][]CategoryPattern{0: {groupWithout, oldRuleWithout}, 5: append(append([]CategoryPattern{}, fromGroups...), fromOldRules...), 6: invalid}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db := migrationDB(t, tc.statements...)
			for range 2 { // the second start changes nothing
				store, err := NewStore(db)
				if err != nil {
					t.Fatal(err)
				}
				assertPatterns(t, store, tc.want)
			}
			for _, table := range []string{"db_category_rule_groups", "db_category_rule_patterns", "db_category_rules"} {
				if db.Migrator().HasTable(table) {
					t.Errorf("table %s still exists", table)
				}
			}
		})
	}
}

// A migration that fails keeps the old rules, so that the next start can try again.
func TestMigrateRules_Error(t *testing.T) {
	db := migrationDB(t, createRuleGroups, createRulePatterns,
		"INSERT INTO db_category_rule_groups (id, name, category_id, position) VALUES (1, 'g', 5, 2)",
		"INSERT INTO db_category_rule_patterns (group_id, pattern) VALUES (1, 'a')",
		createOldRules,
		"ALTER TABLE db_category_rules DROP COLUMN priority",
	)
	if _, err := NewStore(db); err == nil {
		t.Fatal("got no error, want one for the missing column")
	}
	var count int64
	if err := db.Table("db_category_rule_patterns").Count(&count).Error; err != nil || count != 1 {
		t.Errorf("got %d old patterns (error %v), want 1", count, err)
	}
}

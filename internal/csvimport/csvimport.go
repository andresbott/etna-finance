// Package csvimport parses CSV files of banks and stores the import profiles and the patterns of the categories.
package csvimport

import (
	"context"
	"errors"
	"fmt"

	"gorm.io/gorm"
)

type Store struct {
	db *gorm.DB
}

func NewStore(db *gorm.DB) (*Store, error) {
	if db == nil {
		return nil, errors.New("db cannot be nil")
	}

	err := db.AutoMigrate(&dbImportProfile{}, &dbCategoryPattern{})
	if err != nil {
		return nil, fmt.Errorf("error running auto migrate: %w", err)
	}

	err = migrateOldRules(db)
	if err != nil {
		return nil, fmt.Errorf("error migrating old category rules: %w", err)
	}

	return &Store{db: db}, nil
}

// WithTx returns a copy of the store that runs its queries in tx. The original store is not changed.
func (s *Store) WithTx(tx *gorm.DB) *Store {
	bound := *s
	bound.db = tx
	return &bound
}

func (s *Store) WipeData(ctx context.Context) error {
	tables := []string{"db_category_patterns", "db_import_profiles"}
	for _, table := range tables {
		if err := s.db.WithContext(ctx).Table(table).Where("1 = 1").Delete(nil).Error; err != nil {
			return fmt.Errorf("failed to delete data in table '%s': %w", table, err)
		}
	}
	return nil
}

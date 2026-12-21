package gormstore

import (
	"github.com/go-gormigrate/gormigrate/v2"
	"gorm.io/gorm"
)

// Migrate runs all versioned Gormigrate migrations against db.
func Migrate(db *gorm.DB) error {
	m := gormigrate.New(db, gormigrate.DefaultOptions, []*gormigrate.Migration{
		{
			ID: "20261221_0001_initial_schema",
			Migrate: func(tx *gorm.DB) error {
				return tx.AutoMigrate(AllModels()...)
			},
			Rollback: func(tx *gorm.DB) error {
				for _, model := range AllModels() {
					if err := tx.Migrator().DropTable(model); err != nil {
						return err
					}
				}
				return nil
			},
		},
	})
	return m.Migrate()
}

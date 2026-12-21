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
		{
			ID: "20261221_0002_remove_proxy_fields",
			Migrate: func(tx *gorm.DB) error {
				for _, col := range []string{"proxy_ipv4_json", "proxy_ipv6_json", "proxy_cname_target"} {
					if tx.Migrator().HasColumn(&ZoneRow{}, col) {
						if err := tx.Exec("ALTER TABLE zones DROP COLUMN " + col).Error; err != nil {
							return err
						}
					}
				}
				if tx.Migrator().HasColumn(&DNSRecordRow{}, "proxied") {
					if err := tx.Exec("ALTER TABLE dns_records DROP COLUMN proxied").Error; err != nil {
						return err
					}
				}
				return nil
			},
			Rollback: func(_ *gorm.DB) error { return nil },
		},
	})
	return m.Migrate()
}

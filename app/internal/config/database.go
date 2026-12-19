package config

import (
	"strings"
	"time"

	"gorm.io/driver/postgres"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"

	goauth "github.com/nigussolomon/go-util/libs/go-auth"
	gocrud "github.com/nigussolomon/go-util/libs/go-crud"
	gofile "github.com/nigussolomon/go-util/libs/go-file"
	gonotify "github.com/nigussolomon/go-util/libs/go-notify"

	"github.com/nigussolomon/go-util-demo/internal/model"
)

// OpenDB opens PostgreSQL by default; pass "file:<path>" or ":memory:" for SQLite.
func OpenDB(cfg Config) (*gorm.DB, error) {
	if cfg.DatabaseDSN == ":memory:" || strings.HasPrefix(cfg.DatabaseDSN, "file:") {
		dsn := strings.TrimPrefix(cfg.DatabaseDSN, "file:")
		if dsn == "" {
			dsn = ":memory:"
		}
		db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{})
		if err != nil {
			return nil, err
		}
		// SQLite's :memory: database is per-connection: each pooled connection
		// gets its own empty copy, so migrations on one connection are invisible
		// to another. Pin the pool to a single connection so the embedded DB is
		// shared by every query (also correct for file: SQLite in a demo).
		if sqlDB, err := db.DB(); err == nil {
			sqlDB.SetMaxOpenConns(1)
		}
		return db, nil
	}
	db, err := gorm.Open(postgres.Open(cfg.DatabaseDSN), &gorm.Config{})
	if err != nil {
		return nil, err
	}
	if sqlDB, err := db.DB(); err == nil {
		sqlDB.SetMaxOpenConns(25)
		sqlDB.SetMaxIdleConns(10)
		sqlDB.SetConnMaxLifetime(30 * time.Minute)
		sqlDB.SetConnMaxIdleTime(5 * time.Minute)
	}
	return db, nil
}

// Migrate creates consumer and library-owned tables. The shared rate-limit
// table is created only when the gorm store is selected.
func Migrate(cfg Config, db *gorm.DB) error {
	if err := db.AutoMigrate(&model.User{}); err != nil {
		return err
	}
	if err := db.AutoMigrate(&model.Post{}); err != nil {
		return err
	}
	if err := migrateGeneratedModules(db); err != nil {
		return err
	}
	if err := goauth.AutoMigrate(db); err != nil {
		return err
	}
	if err := gocrud.Migrate(db); err != nil {
		return err
	}
	if err := gocrud.MigrateIdempotency(db); err != nil {
		return err
	}
	if cfg.RateLimitStore == "gorm" {
		if err := goauth.MigrateRateLimit(db); err != nil {
			return err
		}
	}
	if err := gofile.Migrate(db); err != nil {
		return err
	}
	return gonotify.Migrate(db)
}

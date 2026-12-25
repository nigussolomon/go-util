package config

import (
	"context"
	"strings"
	"time"

	"gorm.io/driver/postgres"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"

	goauth "github.com/nigussolomon/go-util/libs/go-auth"
	gobot "github.com/nigussolomon/go-util/libs/go-bot"
	gocrud "github.com/nigussolomon/go-util/libs/go-crud"
	gofile "github.com/nigussolomon/go-util/libs/go-file"
	gonotify "github.com/nigussolomon/go-util/libs/go-notify"
	gopipe "github.com/nigussolomon/go-util/libs/go-pipe"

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

// Migrate provisions the database. Versioned steps are the only schema
// authority in production; AutoMigrate runs only in development as an additive
// convenience. Library tables are owned by their libraries.
func Migrate(cfg Config, db *gorm.DB) error {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	if isDev(cfg.AppEnv) {
		if err := autoMigrateDev(cfg, db); err != nil {
			return err
		}
	}
	if err := goauth.MigrateContext(ctx, db); err != nil {
		return err
	}
	if cfg.RateLimitStore == "gorm" {
		if err := goauth.MigrateRateLimitContext(ctx, db); err != nil {
			return err
		}
	}
	if err := gocrud.MigrateContext(ctx, db); err != nil {
		return err
	}
	if err := gofile.MigrateContext(ctx, db); err != nil {
		return err
	}
	if err := gonotify.MigrateContext(ctx, db); err != nil {
		return err
	}
	if err := gopipe.MigrateContext(ctx, db); err != nil {
		return err
	}
	if err := gobot.MigrateContext(ctx, db); err != nil {
		return err
	}
	return MigrateApp(ctx, db)
}

// autoMigrateDev keeps the fast additive feedback loop in development. It is
// never called outside dev; production must use versioned steps.
func autoMigrateDev(cfg Config, db *gorm.DB) error {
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
	if err := gocrud.AutoMigrate(db); err != nil {
		return err
	}
	if cfg.RateLimitStore == "gorm" {
		if err := goauth.MigrateRateLimit(db); err != nil {
			return err
		}
	}
	if err := gofile.AutoMigrate(db); err != nil {
		return err
	}
	if err := gonotify.AutoMigrate(db); err != nil {
		return err
	}
	if err := gopipe.AutoMigrate(db); err != nil {
		return err
	}
	if err := gobot.AutoMigrate(db); err != nil {
		return err
	}
	return nil
}

func isDev(appEnv string) bool { return appEnv == "dev" || appEnv == "development" }

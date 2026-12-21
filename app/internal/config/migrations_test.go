package config

import (
	"context"
	"testing"

	"github.com/nigussolomon/go-util-demo/internal/model"
	goauth "github.com/nigussolomon/go-util/libs/go-auth"
	migrate "github.com/nigussolomon/go-util/libs/go-migrate"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func TestProductionMigrateUsesVersionedStepsOnly(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = sqlDB.Close() })

	cfg := Config{AppEnv: "production", RateLimitStore: "memory"}
	if err := Migrate(cfg, db); err != nil {
		t.Fatal(err)
	}

	if !db.Migrator().HasTable(&model.User{}) {
		t.Fatal("app baseline did not create users table")
	}
	if !db.Migrator().HasTable(&migrate.Record{}) {
		t.Fatal("migration tracking table was not created")
	}

	rows, err := migrate.Applied(context.Background(), db, "go-util-demo")
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || rows[0].Version != 1 {
		t.Fatalf("app versioned steps = %+v, want one baseline", rows)
	}
	for _, ns := range []string{
		"go-auth",
		"go-crud",
		"go-file",
		"go-notify",
		"go-pipe",
		"go-bot",
	} {
		rows, err := migrate.Applied(context.Background(), db, ns)
		if err != nil {
			t.Fatal(err)
		}
		if len(rows) != 1 || rows[0].Version != 1 {
			t.Fatalf("%s versioned steps = %+v, want one baseline", ns, rows)
		}
	}
	if db.Migrator().HasTable(&goauth.RateLimitRecord{}) {
		t.Fatal("rate limit table created while memory store is selected")
	}
}

func TestProductionMigrateIsIdempotent(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = sqlDB.Close() })

	cfg := Config{AppEnv: "production", RateLimitStore: "memory"}
	if err := Migrate(cfg, db); err != nil {
		t.Fatal(err)
	}
	if err := Migrate(cfg, db); err != nil {
		t.Fatal(err)
	}
}

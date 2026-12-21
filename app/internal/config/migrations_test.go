package config

import (
	"context"
	"testing"
	"time"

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

func TestAppBaselineAcceptsPriorChecksums(t *testing.T) {
	for _, tc := range []struct {
		name     string
		checksum string
	}{
		{name: "v0.1.19", checksum: "d909ea46"},
		{name: "v0.1.20", checksum: "e80c407a"},
		{name: "v0.1.21", checksum: "e90c420d"},
	} {
		t.Run(tc.name, func(t *testing.T) {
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

			if err := db.Migrator().CreateTable(&migrate.Record{}); err != nil {
				t.Fatal(err)
			}
			namespaces := []string{
				"go-util-demo",
				"go-auth",
				"go-auth-ratelimit",
				"go-crud",
				"go-file",
				"go-notify",
				"go-pipe",
				"go-bot",
			}
			for _, ns := range namespaces {
				if err := db.Create(&migrate.Record{
					Namespace: ns,
					Version:   1,
					Name:      "baseline",
					Checksum:  tc.checksum,
					AppliedAt: time.Now().UTC(),
				}).Error; err != nil {
					t.Fatal(err)
				}
			}

			cfg := Config{AppEnv: "production", RateLimitStore: "gorm"}
			if err := Migrate(cfg, db); err != nil {
				t.Fatal(err)
			}
			if err := Migrate(cfg, db); err != nil {
				t.Fatal(err)
			}
			for _, ns := range namespaces {
				rows, err := migrate.Applied(context.Background(), db, ns)
				if err != nil {
					t.Fatal(err)
				}
				if len(rows) != 1 || rows[0].Checksum != tc.checksum {
					t.Fatalf("%s baseline row was rewritten: %+v", ns, rows)
				}
			}
		})
	}
}

func TestAppBaselineUnknownChecksumFailsClosed(t *testing.T) {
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

	if err := db.Migrator().CreateTable(&migrate.Record{}); err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&migrate.Record{
		Namespace: "go-util-demo",
		Version:   1,
		Name:      "baseline",
		Checksum:  "unknown0",
		AppliedAt: time.Now().UTC(),
	}).Error; err != nil {
		t.Fatal(err)
	}
	if err := migrate.Run(context.Background(), db, "go-util-demo", appSteps); err == nil {
		t.Fatal("unknown app baseline checksum should fail closed")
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

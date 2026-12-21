package goauth

import (
	"context"
	"testing"

	"github.com/glebarez/sqlite"
	migrate "github.com/nigussolomon/go-util/libs/go-migrate"
	"gorm.io/gorm"
)

// baselineModels mirrors the models recorded in the version-1 baseline step.
var baselineModels = []any{
	&Role{},
	&UserRole{},
	&APIKey{},
	&APIKeyRole{},
	&OnboardingAttempt{},
	&Session{},
	&SecurityAnswer{},
	&OAuthAccount{},
	&TelegramAccount{},
	&Impersonation{},
}

func openMigrationDB(t *testing.T) *gorm.DB {
	t.Helper()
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
	return db
}

func TestMigrateBaselineCreatesAllTables(t *testing.T) {
	db := openMigrationDB(t)
	if err := Migrate(db); err != nil {
		t.Fatal(err)
	}
	for _, model := range baselineModels {
		if !db.Migrator().HasTable(model) {
			t.Fatalf("baseline did not create the table for %T", model)
		}
	}
	if !db.Migrator().HasTable(&migrate.Record{}) {
		t.Fatal("baseline did not create the schema_migrations tracking table")
	}
}

func TestRateLimitMigrationIsOptIn(t *testing.T) {
	db := openMigrationDB(t)
	if err := Migrate(db); err != nil {
		t.Fatal(err)
	}
	if db.Migrator().HasTable(&RateLimitRecord{}) {
		t.Fatal("rate limit table must not be created unless the shared store is enabled")
	}
	if err := MigrateRateLimitContext(context.Background(), db); err != nil {
		t.Fatal(err)
	}
	if !db.Migrator().HasTable(&RateLimitRecord{}) {
		t.Fatal("rate limit table was not created by the opt-in migration")
	}
}

func TestMigrateBaselineOnExistingSchemaPreservesData(t *testing.T) {
	db := openMigrationDB(t)
	if err := db.AutoMigrate(baselineModels...); err != nil {
		t.Fatal(err)
	}
	role := Role{Name: "keep me", Type: string(RoleTypeUser)}
	if err := db.Create(&role).Error; err != nil {
		t.Fatal(err)
	}
	if err := Migrate(db); err != nil {
		t.Fatal(err)
	}
	var count int64
	if err := db.Model(&Role{}).Count(&count).Error; err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("baseline changed existing data: count = %d", count)
	}
	var got Role
	if err := db.First(&got, role.ID).Error; err != nil {
		t.Fatal(err)
	}
	if got.Name != role.Name {
		t.Fatalf("baseline changed existing row: name = %q, want %q", got.Name, role.Name)
	}
}

func TestMigrateBaselineDoesNotAlterExistingTable(t *testing.T) {
	db := openMigrationDB(t)
	// An existing table deliberately missing columns the model defines must be
	// left untouched: Baseline creates only missing tables, never alters.
	if err := db.Exec("CREATE TABLE roles (id integer primary key autoincrement, name text)").Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec("INSERT INTO roles (name) VALUES ('keep me')").Error; err != nil {
		t.Fatal(err)
	}
	if err := Migrate(db); err != nil {
		t.Fatal(err)
	}
	if db.Migrator().HasColumn(&Role{}, "permissions") {
		t.Fatal("baseline altered an existing table by adding a column")
	}
	var name string
	if err := db.Raw("SELECT name FROM roles LIMIT 1").Scan(&name).Error; err != nil {
		t.Fatal(err)
	}
	if name != "keep me" {
		t.Fatalf("baseline changed existing data: name = %q", name)
	}
}

func TestMigrateDoesNotRerunBaseline(t *testing.T) {
	db := openMigrationDB(t)

	originalUp := migrationSteps[0].Up
	calls := 0
	migrationSteps[0].Up = func(tx *gorm.DB) error {
		calls++
		return originalUp(tx)
	}
	defer func() { migrationSteps[0].Up = originalUp }()

	if err := Migrate(db); err != nil {
		t.Fatal(err)
	}
	if err := Migrate(db); err != nil {
		t.Fatal(err)
	}
	if calls != 1 {
		t.Fatalf("baseline Up ran %d times, want 1", calls)
	}
}

func TestMigrateAppliedReportsVersionOne(t *testing.T) {
	db := openMigrationDB(t)
	if err := Migrate(db); err != nil {
		t.Fatal(err)
	}
	rows, err := migrate.Applied(context.Background(), db, "go-auth")
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 {
		t.Fatalf("applied rows = %d, want 1", len(rows))
	}
	if rows[0].Version != 1 || rows[0].Name != "baseline" {
		t.Fatalf("applied row = %+v, want version 1 baseline", rows[0])
	}
}

func TestMigrateNilDB(t *testing.T) {
	if err := Migrate(nil); err == nil {
		t.Fatal("expected an error for a nil db")
	}
}

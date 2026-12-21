package migrate

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

type thing struct {
	ID   uint `gorm:"primaryKey"`
	Name string
}

func (thing) TableName() string { return "things" }

func openDB(t *testing.T) *gorm.DB {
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

func TestRunAppliesOnceInVersionOrder(t *testing.T) {
	db := openDB(t)
	var order []int
	steps := []Step{
		{Version: 2, Name: "second", Up: func(*gorm.DB) error { order = append(order, 2); return nil }},
		{Version: 1, Name: "first", Up: func(*gorm.DB) error { order = append(order, 1); return nil }},
	}
	if err := Run(context.Background(), db, "unit", steps); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(fmtInts(order), ","); got != "1,2" {
		t.Fatalf("apply order = %s, want 1,2", got)
	}
	if err := Run(context.Background(), db, "unit", steps); err != nil {
		t.Fatal(err)
	}
	if len(order) != 2 {
		t.Fatalf("steps re-ran on second call: %v", order)
	}
	rows, err := Applied(context.Background(), db, "unit")
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 || rows[0].Version != 1 || rows[1].Version != 2 {
		t.Fatalf("applied rows = %+v", rows)
	}
}

func TestBaselineCreatesMissingTablesAndRecordsVersion(t *testing.T) {
	db := openDB(t)
	steps := []Step{{
		Version:     1,
		Name:        "baseline",
		Fingerprint: "v0.1.20",
		Up:          func(tx *gorm.DB) error { return Baseline(tx, &thing{}) },
	}}
	if err := Run(context.Background(), db, "unit", steps); err != nil {
		t.Fatal(err)
	}
	if !db.Migrator().HasTable(&thing{}) {
		t.Fatal("baseline did not create the table")
	}
}

func TestBaselineOnExistingSchemaIsANoOp(t *testing.T) {
	db := openDB(t)
	if err := db.AutoMigrate(&thing{}); err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&thing{Name: "keep me"}).Error; err != nil {
		t.Fatal(err)
	}
	steps := []Step{{
		Version:     1,
		Name:        "baseline",
		Fingerprint: "v0.1.20",
		Up:          func(tx *gorm.DB) error { return Baseline(tx, &thing{}) },
	}}
	if err := Run(context.Background(), db, "unit", steps); err != nil {
		t.Fatal(err)
	}
	var count int64
	if err := db.Model(&thing{}).Count(&count).Error; err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("baseline changed existing data: count = %d", count)
	}
}

func TestFingerprintChangeAfterApplyFailsClosed(t *testing.T) {
	db := openDB(t)
	step := Step{Version: 1, Name: "baseline", Fingerprint: "a", Up: func(*gorm.DB) error { return nil }}
	if err := Run(context.Background(), db, "unit", []Step{step}); err != nil {
		t.Fatal(err)
	}
	step.Fingerprint = "b"
	if err := Run(context.Background(), db, "unit", []Step{step}); err == nil {
		t.Fatal("expected drift to fail")
	} else if !strings.Contains(err.Error(), "changed after it was applied") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestAcceptedPriorFingerprintDoesNotRerunStep(t *testing.T) {
	db := openDB(t)
	calls := 0
	oldStep := Step{Version: 1, Name: "baseline", Fingerprint: "v0.1.20", Up: func(*gorm.DB) error { calls++; return nil }}
	if err := Run(context.Background(), db, "compat", []Step{oldStep}); err != nil {
		t.Fatal(err)
	}
	currentStep := Step{
		Version:              1,
		Name:                 "baseline",
		Fingerprint:          "v0.1.21",
		AcceptedFingerprints: []string{"v0.1.20"},
		Up:                   func(*gorm.DB) error { calls++; return nil },
	}
	if err := Run(context.Background(), db, "compat", []Step{currentStep}); err != nil {
		t.Fatal(err)
	}
	if err := Run(context.Background(), db, "compat", []Step{currentStep}); err != nil {
		t.Fatal(err)
	}
	if calls != 1 {
		t.Fatalf("Up ran %d times, want 1", calls)
	}
	rows, err := Applied(context.Background(), db, "compat")
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 {
		t.Fatalf("compat rows = %+v, want one unchanged row", rows)
	}
	if rows[0].Checksum != checksum(oldStep) {
		t.Fatalf("existing row rewritten: checksum=%s want=%s", rows[0].Checksum, checksum(oldStep))
	}
}

func TestCurrentFingerprintAccepted(t *testing.T) {
	db := openDB(t)
	calls := 0
	step := Step{
		Version:              1,
		Name:                 "baseline",
		Fingerprint:          "v0.1.21",
		AcceptedFingerprints: []string{"v0.1.20"},
		Up:                   func(*gorm.DB) error { calls++; return nil },
	}
	if err := Run(context.Background(), db, "unit", []Step{step}); err != nil {
		t.Fatal(err)
	}
	if err := Run(context.Background(), db, "unit", []Step{step}); err != nil {
		t.Fatal(err)
	}
	if calls != 1 {
		t.Fatalf("Up ran %d times, want 1", calls)
	}
	rows, err := Applied(context.Background(), db, "unit")
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || rows[0].Checksum != checksum(step) {
		t.Fatalf("recorded rows = %+v, want checksum %s", rows, checksum(step))
	}
}

func TestUnknownFingerprintStillFails(t *testing.T) {
	db := openDB(t)
	oldStep := Step{Version: 1, Name: "baseline", Fingerprint: "v0.9.99", Up: func(*gorm.DB) error { return nil }}
	if err := Run(context.Background(), db, "unit", []Step{oldStep}); err != nil {
		t.Fatal(err)
	}
	currentStep := Step{Version: 1, Name: "baseline", Fingerprint: "v0.1.21", AcceptedFingerprints: []string{"v0.1.20"}, Up: func(*gorm.DB) error { return nil }}
	if err := Run(context.Background(), db, "unit", []Step{currentStep}); err == nil {
		t.Fatal("unknown checksum should fail closed")
	}
}

func TestKnownPriorBaselineChecksumsAccepted(t *testing.T) {
	for _, tc := range []struct {
		name     string
		checksum string
	}{
		{name: "v0.1.19", checksum: "d909ea46"},
		{name: "v0.1.20", checksum: "e80c407a"},
		{name: "v0.1.21", checksum: "e90c420d"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db := openDB(t)
			calls := 0
			step := Step{
				Version:              1,
				Name:                 "baseline",
				Fingerprint:          "v0.1.21",
				AcceptedFingerprints: []string{"v0.1.19", "v0.1.20"},
				Up:                   func(*gorm.DB) error { calls++; return nil },
			}
			if err := db.Migrator().CreateTable(&Record{}); err != nil {
				t.Fatal(err)
			}
			if err := db.Create(&Record{Namespace: "unit", Version: 1, Name: "baseline", Checksum: tc.checksum, AppliedAt: time.Now().UTC()}).Error; err != nil {
				t.Fatal(err)
			}
			if err := Run(context.Background(), db, "unit", []Step{step}); err != nil {
				t.Fatal(err)
			}
			if err := Run(context.Background(), db, "unit", []Step{step}); err != nil {
				t.Fatal(err)
			}
			if calls != 0 {
				t.Fatalf("Up ran %d times for already-applied %s checksum, want 0", calls, tc.name)
			}
			rows, err := Applied(context.Background(), db, "unit")
			if err != nil {
				t.Fatal(err)
			}
			if len(rows) != 1 || rows[0].Checksum != tc.checksum {
				t.Fatalf("existing %s row was modified: %+v", tc.name, rows)
			}
		})
	}
}

func TestNameMismatchStillFailsWithAcceptedFingerprints(t *testing.T) {
	db := openDB(t)
	oldStep := Step{Version: 1, Name: "other", Fingerprint: "v0.1.20", Up: func(*gorm.DB) error { return nil }}
	if err := Run(context.Background(), db, "unit", []Step{oldStep}); err != nil {
		t.Fatal(err)
	}
	currentStep := Step{
		Version:              1,
		Name:                 "baseline",
		Fingerprint:          "v0.1.21",
		AcceptedFingerprints: []string{"v0.1.20"},
		Up:                   func(*gorm.DB) error { return nil },
	}
	if err := Run(context.Background(), db, "unit", []Step{currentStep}); err == nil {
		t.Fatal("name mismatch should fail closed even with AcceptedFingerprints")
	}
}

func TestInvalidStepsRejected(t *testing.T) {
	db := openDB(t)
	valid := func(*gorm.DB) error { return nil }
	cases := map[string][]Step{
		"zero version": {{Version: 0, Name: "x", Up: valid}},
		"missing name": {{Version: 1, Up: valid}},
		"missing up":   {{Version: 1, Name: "x"}},
		"duplicate":    {{Version: 1, Name: "a", Up: valid}, {Version: 1, Name: "b", Up: valid}},
	}
	for name, steps := range cases {
		t.Run(name, func(t *testing.T) {
			if err := Run(context.Background(), db, "unit-"+strings.ReplaceAll(name, " ", "-"), steps); err == nil {
				t.Fatal("expected validation error")
			}
		})
	}
}

func TestNamespacesAreIndependent(t *testing.T) {
	db := openDB(t)
	var calls int
	step := Step{Version: 1, Name: "baseline", Up: func(*gorm.DB) error { calls++; return nil }}
	if err := Run(context.Background(), db, "lib-a", []Step{step}); err != nil {
		t.Fatal(err)
	}
	if err := Run(context.Background(), db, "lib-b", []Step{step}); err != nil {
		t.Fatal(err)
	}
	if calls != 2 {
		t.Fatalf("calls = %d, want 2", calls)
	}
}

func TestStepFailureRollsBack(t *testing.T) {
	db := openDB(t)
	boom := errors.New("boom")
	steps := []Step{
		{Version: 1, Name: "first", Up: func(tx *gorm.DB) error { return tx.Migrator().CreateTable(&thing{}) }},
		{Version: 2, Name: "second", Up: func(*gorm.DB) error { return boom }},
	}
	if err := Run(context.Background(), db, "unit", steps); err == nil {
		t.Fatal("expected step failure")
	}
	rows, err := Applied(context.Background(), db, "unit")
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 0 {
		t.Fatalf("failed run recorded steps: %+v", rows)
	}
}

func fmtInts(values []int) []string {
	out := make([]string, len(values))
	for i, value := range values {
		out[i] = strconv.Itoa(value)
	}
	return out
}

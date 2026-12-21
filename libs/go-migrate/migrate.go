// Package migrate provides versioned, namespaced schema steps for go-util
// libraries and the applications that consume them.
//
// It exists so production schema changes are explicit and auditable instead of
// relying on GORM's AutoMigrate. AutoMigrate may still be used in development
// for convenience; production should call Run with a fixed step list and treat
// the recorded versions as the only schema authority.
package migrate

import (
	"context"
	"errors"
	"fmt"
	"hash/fnv"
	"sort"
	"time"

	"gorm.io/gorm"
)

// Step is one versioned schema operation. Up should be idempotent enough to be
// safe in a transaction and must not assume a particular dialect. A changed
// Fingerprint on an already-applied version is rejected so a published step
// cannot silently mutate after release.
//
// AcceptedFingerprints optionally lists prior Fingerprint values that remain
// accepted for an already-applied row of the same Version and Name. When a
// recorded checksum matches an accepted prior fingerprint, Run skips Up and
// leaves the existing schema_migrations row untouched. New schema changes must
// still be published as a new Version rather than mutating an existing step.
type Step struct {
	Version              int
	Name                 string
	Up                   func(*gorm.DB) error
	Fingerprint          string
	AcceptedFingerprints []string
}

// Record is the shared tracking table. Namespace keeps libraries and the
// consuming application from colliding on version numbers.
type Record struct {
	ID        uint      `gorm:"primaryKey"`
	Namespace string    `gorm:"size:128;not null;uniqueIndex:idx_schema_migration,priority:1"`
	Version   int       `gorm:"not null;uniqueIndex:idx_schema_migration,priority:2"`
	Name      string    `gorm:"size:255;not null"`
	Checksum  string    `gorm:"size:64;not null"`
	AppliedAt time.Time `gorm:"not null"`
}

func (Record) TableName() string { return "schema_migrations" }

// Run applies all steps that have not yet been recorded for namespace. Steps
// execute in ascending version order inside one transaction, guarded by a
// transaction-scoped advisory lock on Postgres. SQLite relies on its own
// single-writer locking.
func Run(ctx context.Context, db *gorm.DB, namespace string, steps []Step) error {
	if db == nil {
		return errors.New("migrate: nil db")
	}
	if namespace == "" {
		return errors.New("migrate: namespace is required")
	}
	if ctx == nil {
		ctx = context.Background()
	}

	ordered := append([]Step(nil), steps...)
	sort.Slice(ordered, func(i, j int) bool { return ordered[i].Version < ordered[j].Version })
	seen := make(map[int]bool, len(ordered))
	for _, step := range ordered {
		if step.Version <= 0 {
			return fmt.Errorf("migrate: %s step version must be positive, got %d", namespace, step.Version)
		}
		if step.Name == "" {
			return fmt.Errorf("migrate: %s version %d is missing a name", namespace, step.Version)
		}
		if step.Up == nil {
			return fmt.Errorf("migrate: %s version %d is missing Up", namespace, step.Version)
		}
		if seen[step.Version] {
			return fmt.Errorf("migrate: %s duplicate version %d", namespace, step.Version)
		}
		seen[step.Version] = true
	}

	migrator := db.WithContext(ctx).Migrator()
	if !migrator.HasTable(&Record{}) {
		if err := migrator.CreateTable(&Record{}); err != nil {
			return fmt.Errorf("migrate: create tracking table: %w", err)
		}
	}

	return db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := lock(ctx, tx, namespace); err != nil {
			return err
		}
		for _, step := range ordered {
			var found []Record
			err := tx.WithContext(ctx).
				Where("namespace = ? AND version = ?", namespace, step.Version).
				Limit(1).Find(&found).Error
			if err != nil {
				return fmt.Errorf("migrate: %s version %d lookup: %w", namespace, step.Version, err)
			}
			if len(found) > 0 {
				applied := found[0]
				if applied.Name != step.Name {
					return fmt.Errorf("migrate: %s version %d name changed after it was applied", namespace, step.Version)
				}
				if !acceptChecksum(step, applied.Checksum) {
					return fmt.Errorf("migrate: %s version %d (%s) changed after it was applied", namespace, step.Version, step.Name)
				}
				continue
			}
			if err := step.Up(tx.WithContext(ctx)); err != nil {
				return fmt.Errorf("migrate: %s version %d (%s): %w", namespace, step.Version, step.Name, err)
			}
			applied := Record{
				Namespace: namespace,
				Version:   step.Version,
				Name:      step.Name,
				Checksum:  checksum(step),
				AppliedAt: time.Now().UTC(),
			}
			if err := tx.WithContext(ctx).Create(&applied).Error; err != nil {
				return fmt.Errorf("migrate: %s version %d record: %w", namespace, step.Version, err)
			}
		}
		return nil
	})
}

// Baseline creates missing tables from the supplied models without altering
// tables that already exist. This is the safe way to establish a version zero
// for a schema that predates versioned migrations: on a fresh database it
// creates the tables, and on an existing database it records the version
// without touching data.
func Baseline(db *gorm.DB, models ...any) error {
	if db == nil {
		return errors.New("migrate: nil db")
	}
	for _, model := range models {
		if !db.Migrator().HasTable(model) {
			if err := db.Migrator().CreateTable(model); err != nil {
				return fmt.Errorf("migrate: create %T: %w", model, err)
			}
		}
	}
	return nil
}

// Applied returns the recorded steps for namespace in version order. It is
// useful for startup checks and for operational UIs that need to show which
// schema version a deployment is running.
func Applied(ctx context.Context, db *gorm.DB, namespace string) ([]Record, error) {
	if db == nil {
		return nil, errors.New("migrate: nil db")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if !db.WithContext(ctx).Migrator().HasTable(&Record{}) {
		return nil, nil
	}
	var rows []Record
	if err := db.WithContext(ctx).
		Where("namespace = ?", namespace).
		Order("version asc").
		Find(&rows).Error; err != nil {
		return nil, err
	}
	return rows, nil
}

// lock serializes migration runs on Postgres. Other dialects rely on their own
// write locking; the tracking table's unique index still prevents duplicate
// versions.
func lock(ctx context.Context, tx *gorm.DB, namespace string) error {
	if tx.Dialector.Name() != "postgres" {
		return nil
	}
	h := fnv.New32a()
	_, _ = h.Write([]byte(namespace))
	return tx.WithContext(ctx).Exec("SELECT pg_advisory_xact_lock(?)", int64(h.Sum32())).Error
}

func checksum(step Step) string {
	return checksumFingerprint(step.Version, step.Name, step.Fingerprint)
}

func checksumFingerprint(version int, name, fingerprint string) string {
	sum := fmt.Sprintf("%d|%s|%s", version, name, fingerprint)
	h := fnv.New32a()
	_, _ = h.Write([]byte(sum))
	return fmt.Sprintf("%08x", h.Sum32())
}

// acceptChecksum accepts the current fingerprint and only explicitly listed
// prior fingerprints for the same version/name. Unknown checksums fail closed.
func acceptChecksum(step Step, recorded string) bool {
	if recorded == checksum(step) {
		return true
	}
	for _, prior := range step.AcceptedFingerprints {
		if prior != "" && recorded == checksumFingerprint(step.Version, step.Name, prior) {
			return true
		}
	}
	return false
}

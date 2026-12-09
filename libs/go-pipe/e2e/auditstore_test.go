//go:build e2e

package e2e_test

import (
	"context"
	"encoding/json"
	"time"

	goaudit "github.com/nigussolomon/go-util/libs/go-audit"
	gopipe "github.com/nigussolomon/go-util/libs/go-pipe"
	"gorm.io/gorm"
)

// auditRecordRow is the durable audit ledger used by the e2e harness. It lives in
// the control/audit DB, so it survives recreation of the throwaway data plane.
type auditRecordRow struct {
	ID        string `gorm:"primaryKey"`
	Action    string
	Entity    string
	EntityID  string
	Status    int
	Timestamp time.Time
	Details   []byte `gorm:"type:text"`
}

func (auditRecordRow) TableName() string { return "e2e_audit_records" }

type durableAuditSink struct {
	db *gorm.DB
}

func newDurableAuditSink(db *gorm.DB) (*durableAuditSink, error) {
	if err := db.AutoMigrate(&auditRecordRow{}); err != nil {
		return nil, err
	}
	return &durableAuditSink{db: db}, nil
}

// Write implements goaudit.Sink. Engine wraps this in an async sink; Close flushes.
func (s *durableAuditSink) Write(_ context.Context, r goaudit.Record) error {
	details, err := json.Marshal(r.Details)
	if err != nil {
		return err
	}
	return s.db.Create(&auditRecordRow{
		ID:        r.ID,
		Action:    r.Action,
		Entity:    r.Entity,
		EntityID:  r.EntityID,
		Status:    r.Status,
		Timestamp: r.Timestamp,
		Details:   details,
	}).Error
}

// Read implements gopipe.AuditReader so the admin read-audit endpoint works.
func (s *durableAuditSink) Read(ctx context.Context, filter gopipe.AuditQuery) ([]goaudit.Record, error) {
	q := s.db.WithContext(ctx)
	if filter.Action != "" {
		q = q.Where("action = ?", filter.Action)
	}
	if filter.Entity != "" {
		q = q.Where("entity = ?", filter.Entity)
	}
	if filter.EntityID != "" {
		q = q.Where("entity_id = ?", filter.EntityID)
	}
	if filter.Limit > 0 {
		q = q.Limit(filter.Limit)
	}
	var rows []auditRecordRow
	if err := q.Order("timestamp asc").Find(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]goaudit.Record, 0, len(rows))
	for _, row := range rows {
		var details goaudit.Details
		if len(row.Details) > 0 {
			_ = json.Unmarshal(row.Details, &details)
		}
		out = append(out, goaudit.Record{
			ID: row.ID, Action: row.Action, Entity: row.Entity,
			EntityID: row.EntityID, Status: row.Status,
			Timestamp: row.Timestamp, Details: details,
		})
	}
	return out, nil
}

func (s *durableAuditSink) records() []auditRecordRow {
	var rows []auditRecordRow
	s.db.Order("timestamp asc").Find(&rows)
	return rows
}

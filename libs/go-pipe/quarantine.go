package gopipe

import (
	"context"
	"encoding/json"
	"sync"
	"time"

	migrate "github.com/nigussolomon/go-util/libs/go-migrate"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// quarantineRow is the throwaway store for rejected records (raw + reason). It lives
// in the data plane, so it is discarded with the rest of the landing data. Raw
// sensitive payloads are kept here for debugging only — never in the audit ledger.
type quarantineRow struct {
	ID         string `gorm:"primaryKey"`
	PipeID     string `gorm:"index"`
	RunID      string `gorm:"index"`
	ExternalID string `gorm:"index"`
	Reason     string
	Raw        []byte `gorm:"type:text"`
	CreatedAt  time.Time
}

// TableName keeps the quarantine table on the pipe_* control-plane naming and avoids
// GORM's default pluralization (which would be "quarantine_rows").
func (quarantineRow) TableName() string { return "pipe_quarantine" }

// quarantine persists rejected records for a pipe run.
type quarantine struct {
	mu sync.Mutex
	db *gorm.DB
}

func newQuarantine(db *gorm.DB) *quarantine { return &quarantine{db: db} }

func (q *quarantine) ensure(ctx context.Context) error {
	q.mu.Lock()
	defer q.mu.Unlock()
	return migrate.Baseline(q.db.WithContext(ctx), &quarantineRow{})
}

// write stores a rejected record's raw payload and the rejection reason.
func (q *quarantine) write(ctx context.Context, pipeID, runID, externalID, reason string, raw any) error {
	payload, err := json.Marshal(raw)
	if err != nil {
		payload = []byte("<<unmarshalable>>")
	}
	row := quarantineRow{
		ID:         newID(),
		PipeID:     pipeID,
		RunID:      runID,
		ExternalID: externalID,
		Reason:     reason,
		Raw:        payload,
		CreatedAt:  time.Now().UTC(),
	}
	return q.db.WithContext(ctx).Clauses(clause.OnConflict{DoNothing: true}).Create(&row).Error
}

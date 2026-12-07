package gopipe

import (
	"fmt"
	"time"
)

// extractIdentity returns the value that uniquely identifies a mapped row: the
// landing column named by mapping.identity.local. This is the natural key from the
// source and is enforced as the landing table PRIMARY KEY (idempotent upsert).
func extractIdentity(def PipeDefinition, row map[string]any) (any, error) {
	col := def.Mapping.Identity.Local
	v, ok := row[col]
	if !ok || v == nil {
		return nil, fmt.Errorf("identity column %q missing from mapped row", col)
	}
	return v, nil
}

// identityFromRaw best-effort extracts the external id from a raw record (used for
// quarantine bookkeeping when mapping has already failed).
func identityFromRaw(def PipeDefinition, raw RawRecord) string {
	if v, ok := raw[def.Mapping.Identity.Remote]; ok {
		return toString(v)
	}
	return "unknown"
}

// identityMapRow is the durable-in-the-data-plane external→local link. In v1 the
// mapped identity is the natural key itself, so local_id == external_id; the table
// is the seam for a future surrogate local id without changing the sink contract.
type identityMapRow struct {
	PipeID     string    `gorm:"primaryKey;column:pipe_id"`
	Table      string    `gorm:"primaryKey;column:table_name"`
	ExternalID string    `gorm:"primaryKey;column:external_id"`
	LocalID    string    `gorm:"column:local_id"`
	CreatedAt  time.Time `gorm:"column:created_at"`
}

// TableName pins the spec's data-model table name.
func (identityMapRow) TableName() string { return "pipe_identity_map" }

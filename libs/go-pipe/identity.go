package gopipe

import (
	"fmt"
	"strings"
	"time"
)

// extractIdentity returns the value that uniquely identifies a mapped row: the
// landing column named by mapping.identity.local. This is the natural key from the
// source and is enforced as the landing table PRIMARY KEY (idempotent upsert).
func identityColumns(def PipeDefinition) (remote, local []string) {
	remote = def.Mapping.Identity.RemoteColumns()
	local = def.Mapping.Identity.LocalColumns()
	if len(local) > 0 {
		return remote, local
	}
	for _, stage := range def.Pipeline.Stages {
		if stage.Type != "group" {
			continue
		}
		for _, key := range stage.By {
			for _, m := range def.Mapping.Fields {
				if len(m.Remote) == 1 && m.Remote[0] == key {
					local = append(local, m.Local)
					remote = append(remote, key)
				}
			}
		}
		return remote, local
	}
	return nil, nil
}

func extractIdentity(def PipeDefinition, row map[string]any) (any, error) {
	_, cols := identityColumns(def)
	if len(cols) == 0 {
		return nil, fmt.Errorf("identity.local is required")
	}
	if len(cols) == 1 {
		v, ok := row[cols[0]]
		if !ok || v == nil {
			return nil, fmt.Errorf("identity column %q missing from mapped row", cols[0])
		}
		return v, nil
	}
	parts := make([]string, 0, len(cols))
	for _, col := range cols {
		v, ok := row[col]
		if !ok || v == nil {
			return nil, fmt.Errorf("identity column %q missing from mapped row", col)
		}
		parts = append(parts, toString(v))
	}
	return strings.Join(parts, "|"), nil
}

// identityFromRaw best-effort extracts the external id from a raw record (used for
// quarantine bookkeeping when mapping has already failed).
func identityFromRaw(def PipeDefinition, raw RawRecord) string {
	cols, _ := identityColumns(def)
	if len(cols) == 0 {
		return "unknown"
	}
	parts := make([]string, 0, len(cols))
	for _, col := range cols {
		v, ok := raw[col]
		if !ok || v == nil {
			parts = append(parts, "unknown")
		} else {
			parts = append(parts, toString(v))
		}
	}
	return strings.Join(parts, "|")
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

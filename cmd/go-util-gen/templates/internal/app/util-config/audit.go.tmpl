package utilconfig

import (
	"context"

	goaudit "github.com/nigussolomon/go-util/libs/go-audit"
	gocrud "github.com/nigussolomon/go-util/libs/go-crud"
	gopipe "github.com/nigussolomon/go-util/libs/go-pipe"
)

// pipeAuditReader adapts go-crud's durable audit store to go-pipe's AuditReader,
// so the embedded UI can read back the action-only records the engine writes.
type pipeAuditReader struct {
	svc *gocrud.AuditService
}

func (r pipeAuditReader) Read(_ context.Context, q gopipe.AuditQuery) ([]goaudit.Record, error) {
	limit := q.Limit
	if limit <= 0 {
		limit = 100
	}
	result, err := r.svc.FindAll(gocrud.AuditLogQuery{Entity: q.Entity, Limit: limit})
	if err != nil {
		return nil, err
	}
	out := make([]goaudit.Record, 0, len(result.Data))
	for _, row := range result.Data {
		if q.Action != "" && row.Action != q.Action {
			continue
		}
		if q.EntityID != "" && row.EntityID != q.EntityID {
			continue
		}
		out = append(out, goaudit.Record{
			ID:        row.ID,
			Action:    row.Action,
			Entity:    row.Entity,
			EntityID:  row.EntityID,
			Status:    row.Status,
			Timestamp: row.CreatedAt,
			Details:   row.Details,
		})
	}
	return out, nil
}

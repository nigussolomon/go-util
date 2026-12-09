package gopipe

import (
	"context"
	"time"

	goaudit "github.com/nigussolomon/go-util/libs/go-audit"
)

// Auditor writes action-only audit records to the durable ledger. It never writes
// a payload, field value, or before/after snapshot — only that an action happened,
// to whom/what, and the outcome. Identifiers are hashed when hashing is enabled so
// sensitive external IDs (e.g. account numbers) never land in the ledger.
type Auditor struct {
	sink goaudit.Sink
	hash bool
	key  []byte
}

func newAuditor(sink goaudit.Sink, hash bool, key []byte) *Auditor {
	return &Auditor{sink: sink, hash: hash, key: key}
}

// Record emits one action audit entry. Errors from the underlying sink are ignored
// (audit must never break a run) but are already logged by go-audit's own sink.
func (a *Auditor) Record(ctx context.Context, action, entity, entityID string, status int) {
	id := entityID
	if a.hash {
		id = hmacHex(a.key, entityID)
	}
	rec := goaudit.Record{
		ID:        newID(),
		Action:    action,
		Entity:    entity,
		EntityID:  id,
		Status:    status,
		Timestamp: time.Now().UTC(),
		// Details is intentionally empty: no before/after, no payload.
		Details: goaudit.Details{},
	}
	_ = a.sink.Write(ctx, rec)
}

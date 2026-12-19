package gocrud

import (
	"context"
	"testing"
	"time"

	goaudit "github.com/nigussolomon/go-util/libs/go-audit"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

type captureHandler struct {
	events []AuditEvent
}

func (h *captureHandler) Handle(event AuditEvent) error {
	h.events = append(h.events, event)
	return nil
}

func TestEventBusPublishesEvents(t *testing.T) {
	bus := NewEventBus()
	handler := &captureHandler{}
	bus.Register(handler)

	bus.Publish(AuditEvent{Action: "create", Entity: "post", EntityID: "1"})

	if len(handler.events) != 1 || handler.events[0].Action != "create" {
		t.Fatalf("events = %#v", handler.events)
	}
}

func TestAuditServiceLogAndFilter(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&AuditLog{}); err != nil {
		t.Fatal(err)
	}
	service := NewAuditService(db)

	for _, user := range []string{"u1", "u1", "u2"} {
		if err := service.LogEntityAction("create", "post", "1", LogOptions{UserID: user}); err != nil {
			t.Fatal(err)
		}
	}

	all, err := service.FindAll(AuditLogQuery{Page: 1, Limit: 10})
	if err != nil {
		t.Fatal(err)
	}
	if len(all.Data) != 3 || all.Meta.Total != 3 {
		t.Fatalf("all = %#v", all)
	}

	filtered, err := service.FindAll(AuditLogQuery{UserID: "u1", Page: 1, Limit: 10})
	if err != nil {
		t.Fatal(err)
	}
	if len(filtered.Data) != 2 || filtered.Meta.Total != 2 {
		t.Fatalf("filtered = %#v", filtered)
	}
}

// TestAuditServiceWritePersistsRichDetails verifies the go-audit Sink adapter
// stores request/response/before/after evidence in the jsonb details column.
func TestAuditServiceWritePersistsRichDetails(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&AuditLog{}); err != nil {
		t.Fatal(err)
	}
	service := NewAuditService(db)

	record := goaudit.Record{
		ID:        "rec-1",
		RequestID: "req-1",
		Action:    "update",
		Entity:    "post",
		EntityID:  "42",
		UserID:    "7",
		IP:        "203.0.113.9",
		UserAgent: "tester",
		Status:    200,
		Details: goaudit.Details{
			Request:  goaudit.RequestInfo{Method: "PATCH", Path: "/api/posts/42", Body: map[string]any{"title": "new"}},
			Response: goaudit.ResponseInfo{Status: 200, Body: map[string]any{"data": map[string]any{"title": "new"}}},
			Before:   map[string]any{"title": "old"},
			After:    map[string]any{"title": "new"},
		},
	}
	if err := service.Write(context.Background(), record); err != nil {
		t.Fatal(err)
	}

	var stored AuditLog
	if err := db.First(&stored, "id = ?", "rec-1").Error; err != nil {
		t.Fatal(err)
	}
	if stored.RequestID != "req-1" || stored.Status != 200 || stored.UserID != "7" {
		t.Errorf("row columns = %#v", stored)
	}
	if stored.Details.Request.Path != "/api/posts/42" {
		t.Errorf("request path = %#v", stored.Details.Request)
	}
	if stored.Details.Response.Status != 200 {
		t.Errorf("response = %#v", stored.Details.Response)
	}
	before, _ := stored.Details.Before.(map[string]any)
	after, _ := stored.Details.After.(map[string]any)
	if before["title"] != "old" || after["title"] != "new" {
		t.Errorf("before/after = %#v / %#v", before, after)
	}
	if stored.Metadata["method"] != "PATCH" {
		t.Errorf("metadata = %#v", stored.Metadata)
	}
}

// TestAuditServicePruneAuditLogs verifies retention pruning leaves only recent rows.
func TestAuditServicePruneAuditLogs(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&AuditLog{}); err != nil {
		t.Fatal(err)
	}
	service := NewAuditService(db)
	old := time.Now().UTC().Add(-48 * time.Hour)
	if err := db.Create(&AuditLog{ID: "old", Action: "create", Entity: "post", CreatedAt: old}).Error; err != nil {
		t.Fatal(err)
	}
	if err := service.LogEntityAction("create", "post", "2", LogOptions{}); err != nil {
		t.Fatal(err)
	}

	removed, err := service.PruneAuditLogs(24 * time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if removed != 1 {
		t.Fatalf("removed = %d, want 1", removed)
	}
	var count int64
	if err := db.Model(&AuditLog{}).Count(&count).Error; err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("remaining = %d, want 1", count)
	}

	// Non-positive retention must be a safe no-op.
	if n, err := service.PruneAuditLogs(0); err != nil || n != 0 {
		t.Fatalf("no-op prune = %d, %v", n, err)
	}
}

func TestMigrationIndexes(t *testing.T) {
	db := testDB(t)
	type indexListRow struct {
		Name string `gorm:"column:name"`
	}
	type indexInfoRow struct {
		Seqno int    `gorm:"column:seqno"`
		Name  string `gorm:"column:name"`
	}
	indexColumns := func(table string) map[string][]string {
		var indexes []indexListRow
		if err := db.Raw("PRAGMA index_list('" + table + "')").Scan(&indexes).Error; err != nil {
			t.Fatal(err)
		}
		out := map[string][]string{}
		for _, idx := range indexes {
			var cols []indexInfoRow
			if err := db.Raw("PRAGMA index_info('" + idx.Name + "')").Scan(&cols).Error; err != nil {
				t.Fatal(err)
			}
			for _, col := range cols {
				out[idx.Name] = append(out[idx.Name], col.Name)
			}
		}
		return out
	}

	auditIndexes := indexColumns("audit_logs")
	hasEntity, hasAction := false, false
	for _, cols := range auditIndexes {
		if len(cols) == 1 && cols[0] == "entity" {
			hasEntity = true
		}
		if len(cols) == 1 && cols[0] == "action" {
			hasAction = true
		}
	}
	if !hasEntity || !hasAction {
		t.Fatalf("audit_logs missing entity/action indexes: %#v", auditIndexes)
	}

	approvalIndexes := indexColumns("approval_statuses")
	cols, ok := approvalIndexes["idx_approval_entity_status"]
	if !ok || len(cols) != 3 || cols[0] != "entity" || cols[1] != "entity_id" || cols[2] != "status" {
		t.Fatalf("idx_approval_entity_status = %#v (all: %#v)", cols, approvalIndexes)
	}
}

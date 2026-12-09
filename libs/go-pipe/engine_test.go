package gopipe

import (
	"context"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/glebarez/sqlite"
	goaudit "github.com/nigussolomon/go-util/libs/go-audit"
	"gorm.io/gorm"
)

// captureSink is a test audit sink that records every Record so we can assert the
// audit ledger carries ONLY action metadata (never Before/After, never payloads)
// and that identifiers are hashed by default.
type captureSink struct {
	mu   sync.Mutex
	recs []goaudit.Record
}

func (c *captureSink) Write(_ context.Context, r goaudit.Record) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.recs = append(c.recs, r)
	return nil
}

func (c *captureSink) records() []goaudit.Record {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]goaudit.Record(nil), c.recs...)
}

func (c *captureSink) find(action string) (goaudit.Record, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, r := range c.recs {
		if r.Action == action {
			return r, true
		}
	}
	return goaudit.Record{}, false
}

func newDB(t *testing.T, name string) *gorm.DB {
	t.Helper()
	dsn := filepath.Join(t.TempDir(), name+".db")
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	return db
}

const tEngineCSV = `
version: 1
name: csv-pipe
source:
  type: csv
  connection:
    path: __PATH__
    hasHeader: true
schema:
  fields:
    - {name: id, type: string, key: natural, required: true}
    - {name: name, type: string}
mapping:
  target: {table: accounts}
  identity: {remote: id, local: id}
  fields:
    - {remote: id, local: id, type: string}
    - {remote: name, local: name, type: string}
policy:
  audit:
    hashIdentifiers: true
    recordLevelSuccess: false
`

func writeCSV(t *testing.T, rows string) string {
	t.Helper()
	dir := t.TempDir()
	p := filepath.Join(dir, "data.csv")
	if err := os.WriteFile(p, []byte(rows), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestEngineFullRunLandsAndAudits(t *testing.T) {
	csv := writeCSV(t, "id,name\n1,Ann\n2,Bob\n3,Cara\n")
	doc := strings.Replace(tEngineCSV, "__PATH__", csv, 1)

	dataDB := newDB(t, "data")
	controlDB := newDB(t, "control")
	sink := &captureSink{}

	eng, err := New(Options{DataDB: dataDB, ControlDB: controlDB, AuditSink: sink, Secrets: fakeSecrets{}})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	defer eng.Close()

	def, err := ParseDefinition([]byte(doc))
	if err != nil {
		t.Fatalf("ParseDefinition: %v", err)
	}
	info, err := eng.Register(context.Background(), def)
	if err != nil {
		t.Fatalf("Register: %v", err)
	}
	if err := eng.Enable(context.Background(), info.ID); err != nil {
		t.Fatalf("Enable: %v", err)
	}

	res, err := eng.Run(context.Background(), info.ID)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if res.Counts.Written != 3 {
		t.Fatalf("expected 3 written, got %d", res.Counts.Written)
	}

	// Idempotent re-run: counts unchanged (upsert on identity PK).
	res2, err := eng.Run(context.Background(), info.ID)
	if err != nil {
		t.Fatalf("Run2: %v", err)
	}
	if res2.Counts.Written != 3 {
		t.Fatalf("re-run expected 3 written, got %d", res2.Counts.Written)
	}

	var n int64
	if err := dataDB.Table("accounts").Count(&n).Error; err != nil {
		t.Fatalf("count: %v", err)
	}
	if n != 3 {
		t.Fatalf("expected 3 rows in landing table, got %d", n)
	}

	// Audit: run-level events present.
	if _, ok := sink.find("pipe.run.started"); !ok {
		t.Fatalf("missing pipe.run.started audit")
	}
	completed, ok := sink.find("pipe.run.completed")
	if !ok {
		t.Fatalf("missing pipe.run.completed audit")
	}

	// Identifier hashing: EntityID must be a 64-char hex sha256, NOT the plaintext id.
	if len(completed.EntityID) != 64 {
		t.Fatalf("hashed identifier should be 64 hex chars, got %q", completed.EntityID)
	}
	if _, err := hex.DecodeString(completed.EntityID); err != nil {
		t.Fatalf("hashed identifier not hex: %v", err)
	}
	if completed.EntityID == info.ID {
		t.Fatalf("identifier was not hashed")
	}

	// Audit must carry NO data: Before/After always nil.
	for _, r := range sink.recs {
		if r.Details.Before != nil || r.Details.After != nil {
			t.Fatalf("audit record %q carried data (Before/After set)", r.Action)
		}
	}

	// recordLevelSuccess false => no per-record events.
	if _, ok := sink.find("record.written"); ok {
		t.Fatalf("record.written should be absent when recordLevelSuccess=false")
	}
}

func TestEngineQuarantinesInvalidRecords(t *testing.T) {
	// 4th row has an empty required id => rejected, run is partial, not failed.
	csv := writeCSV(t, "id,name\n1,Ann\n2,Bob\n3,Cara\n,NoID\n")
	doc := strings.Replace(tEngineCSV, "__PATH__", csv, 1)

	eng, err := New(Options{DataDB: newDB(t, "data"), ControlDB: newDB(t, "control"), AuditSink: &captureSink{}, Secrets: fakeSecrets{}})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	defer eng.Close()

	def, _ := ParseDefinition([]byte(doc))
	info, _ := eng.Register(context.Background(), def)
	_ = eng.Enable(context.Background(), info.ID)

	res, err := eng.Run(context.Background(), info.ID)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if res.Status != "partial" {
		t.Fatalf("expected partial status, got %q", res.Status)
	}
	if res.Counts.Written != 3 || res.Counts.Rejected != 1 {
		t.Fatalf("expected 3 written + 1 rejected, got %+v", res.Counts)
	}

	var qn int64
	if err := eng.opts.DataDB.Table("pipe_quarantine").Count(&qn).Error; err != nil {
		t.Fatalf("quarantine count: %v", err)
	}
	if qn != 1 {
		t.Fatalf("expected 1 quarantined row, got %d", qn)
	}
}

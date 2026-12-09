//go:build e2e

package e2e_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/glebarez/sqlite"
	gopipe "github.com/nigussolomon/go-util/libs/go-pipe"
	"gorm.io/gorm"
)

type secretMap map[string]string

func (s secretMap) Get(_ context.Context, ref string) ([]byte, error) {
	if v, ok := s[ref]; ok {
		return []byte(v), nil
	}
	return nil, fmt.Errorf("no secret %q", ref)
}

type harness struct {
	dataDB    *gorm.DB
	controlDB *gorm.DB
	sink      *durableAuditSink
	secrets   secretMap
	engine    *gopipe.Engine
}

func newGORMDB(t *testing.T, name string) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), name+".db")), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	return db
}

func newHarness(t *testing.T, secrets secretMap) *harness {
	return newHarnessWithLogger(t, secrets, nil)
}

func newHarnessWithLogger(t *testing.T, secrets secretMap, logger *slog.Logger) *harness {
	t.Helper()
	controlDB := newGORMDB(t, "control")
	sink, err := newDurableAuditSink(controlDB)
	if err != nil {
		t.Fatal(err)
	}
	dataDB := newGORMDB(t, "data")
	engine, err := gopipe.New(gopipe.Options{
		DataDB:      dataDB,
		ControlDB:   controlDB,
		AuditSink:   sink,
		AuditReader: sink,
		Secrets:     secrets,
		Logger:      logger,
		Controller:  &gopipe.ControllerOptions{Path: "pipes"},
	})
	if err != nil {
		t.Fatal(err)
	}
	return &harness{dataDB: dataDB, controlDB: controlDB, sink: sink, secrets: secrets, engine: engine}
}

// newEngineWithFreshDataDB simulates discarding the throwaway data plane while
// keeping the durable control plane and audit ledger.
func (h *harness) newEngineWithFreshDataDB(t *testing.T) (*gopipe.Engine, *gorm.DB) {
	t.Helper()
	freshDB := newGORMDB(t, "data-rebuilt")
	eng, err := gopipe.New(gopipe.Options{
		DataDB:      freshDB,
		ControlDB:   h.controlDB,
		AuditSink:   h.sink,
		AuditReader: h.sink,
		Secrets:     h.secrets,
	})
	if err != nil {
		t.Fatal(err)
	}
	return eng, freshDB
}

// --- source fixtures ---------------------------------------------------------

type fixtureRecord struct {
	ExternalID string `json:"external_id"`
	FullName   string `json:"full_name"`
	Balance    string `json:"balance"`
	Status     string `json:"status"`
	LastSeen   string `json:"last_seen"`
}

var fixtureRows = []fixtureRecord{
	{"C-001", "  Alice Smith  ", "1234.56", "ACTIVE", "2026-01-15T10:30:00Z"},
	{"C-002", "  Bob Jones  ", "99.99", "CLOSED", "2026-01-16T11:00:00Z"},
	{"C-003", "  Cara Lee  ", "100000000000.00", "FROZEN", "2026-01-17T12:00:00Z"},
	{"C-004", "  Dan Xu  ", "0.50", "ACTIVE", "2026-01-18T13:00:00Z"},
}

func restSource(t *testing.T, apiKey string, badAuth bool) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if badAuth || r.Header.Get("X-API-Key") != apiKey {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		off, limit := 0, 2
		fmt.Sscanf(r.URL.Query().Get("offset"), "%d", &off)
		if v := r.URL.Query().Get("limit"); v != "" {
			fmt.Sscanf(v, "%d", &limit)
		}
		if off > len(fixtureRows) {
			off = len(fixtureRows)
		}
		end := off + limit
		if end > len(fixtureRows) {
			end = len(fixtureRows)
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(fixtureRows[off:end])
	}))
	t.Cleanup(srv.Close)
	return srv
}

func dbSource(t *testing.T) string {
	t.Helper()
	dsn := filepath.Join(t.TempDir(), "external.db")
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`CREATE TABLE customers (external_id TEXT, full_name TEXT, balance TEXT, status TEXT, last_seen TEXT)`); err != nil {
		t.Fatal(err)
	}
	for _, r := range fixtureRows {
		if _, err := db.Exec(`INSERT INTO customers VALUES (?,?,?,?,?)`,
			r.ExternalID, r.FullName, r.Balance, r.Status, r.LastSeen); err != nil {
			t.Fatal(err)
		}
	}
	return dsn
}

func csvSource(t *testing.T, withBadRow bool) string {
	t.Helper()
	var b []byte
	b = append(b, []byte("external_id,full_name,balance,status,last_seen\n")...)
	for _, r := range fixtureRows {
		b = append(b, []byte(fmt.Sprintf("%s,%s,%s,%s,%s\n",
			r.ExternalID, r.FullName, r.Balance, r.Status, r.LastSeen))...)
	}
	if withBadRow {
		b = append(b, []byte(",Missing Balance,10.00,ACTIVE,2026-01-19T00:00:00Z\n")...)
	}
	path := filepath.Join(t.TempDir(), "customers.csv")
	if err := os.WriteFile(path, b, 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// --- definition builders -----------------------------------------------------

const schemaAndMapping = `
schema:
  fields:
    - {name: external_id, type: string, required: true, key: natural}
    - {name: full_name, type: string, required: true}
    - {name: balance, type: decimal, scale: 2}
    - {name: status, type: enum, values: [ACTIVE, CLOSED, FROZEN]}
    - {name: last_seen, type: datetime}
mapping:
  target: {table: customers}
  identity: {remote: external_id, local: external_id}
  strictUnknownFields: true
  fields:
    - {remote: external_id, local: external_id, type: string}
    - {remote: full_name, local: name, type: string, transform: trim}
    - {remote: balance, local: balance_cents, type: integer, transform: multiply(100)}
    - {remote: status, local: status, type: string, transform: lower}
    - {remote: last_seen, local: updated_at, type: datetime}
policy:
  audit: {recordLevelSuccess: false}
  retry: {maxAttempts: 1, backoff: fixed}
`

func restDefinition(name, baseURL string) string {
	return fmt.Sprintf(`
version: 1
name: %s
source:
  type: rest
  auth: {type: apikey, ref: secret:API_KEY, header: X-API-Key}
  connection: {baseUrl: %s}
  pull: {resource: /customers, pagination: offset, pageSize: 2}
%s`, name, baseURL, schemaAndMapping)
}

func dbDefinition(name, pull string) string {
	return fmt.Sprintf(`
version: 1
name: %s
source:
  type: db
  connection: {driver: sqlite, dsnRef: secret:DB_DSN}
  pull: {%s, pageSize: 2}
%s`, name, pull, schemaAndMapping)
}

func csvDefinition(name, path string) string {
	return fmt.Sprintf(`
version: 1
name: %s
source:
  type: csv
  connection: {path: %s, hasHeader: true, delimiter: ","}
%s`, name, path, schemaAndMapping)
}

// --- assertion helpers -------------------------------------------------------

type customerRow struct {
	ExternalID   string `gorm:"column:external_id"`
	Name         string `gorm:"column:name"`
	BalanceCents int64  `gorm:"column:balance_cents"`
	Status       string `gorm:"column:status"`
}

func queryCustomers(t *testing.T, db *gorm.DB) []customerRow {
	t.Helper()
	var rows []customerRow
	if err := db.Table("customers").Order("external_id asc").Find(&rows).Error; err != nil {
		t.Fatal(err)
	}
	return rows
}

func projection(rows []customerRow) []customerRow {
	out := make([]customerRow, 0, len(rows))
	for _, r := range rows {
		out = append(out, customerRow{ExternalID: r.ExternalID, Name: r.Name, BalanceCents: r.BalanceCents, Status: r.Status})
	}
	return out
}

func registerEnabled(t *testing.T, h *harness, yaml string) gopipe.Pipe {
	t.Helper()
	def, err := gopipe.ParseDefinition([]byte(yaml))
	if err != nil {
		t.Fatal(err)
	}
	pipe, err := h.engine.Register(context.Background(), def)
	if err != nil {
		t.Fatal(err)
	}
	if err := h.engine.Enable(context.Background(), pipe.ID); err != nil {
		t.Fatal(err)
	}
	return *pipe
}

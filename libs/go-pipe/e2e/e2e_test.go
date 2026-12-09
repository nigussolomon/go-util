//go:build e2e

package e2e_test

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	goaudit "github.com/nigussolomon/go-util/libs/go-audit"
	goerror "github.com/nigussolomon/go-util/libs/go-error"
	gopipe "github.com/nigussolomon/go-util/libs/go-pipe"
)

// AC1: REST definition -> upload/validate/enable/run -> mapped rows land.
func TestRestPullEndToEnd(t *testing.T) {
	const apiKey = "e2e-api-key"
	srv := restSource(t, apiKey, false)
	h := newHarness(t, secretMap{"secret:API_KEY": apiKey})
	defer h.engine.Close()

	pipe := registerEnabled(t, h, restDefinition("rest-e2e", srv.URL))
	run, err := h.engine.Run(context.Background(), pipe.ID)
	if err != nil {
		t.Fatal(err)
	}
	if run.Counts.Written != len(fixtureRows) || run.Counts.Rejected != 0 {
		t.Fatalf("counts: %+v", run.Counts)
	}
	rows := queryCustomers(t, h.dataDB)
	if len(rows) != len(fixtureRows) {
		t.Fatalf("landed %d rows, want %d", len(rows), len(fixtureRows))
	}
	first := rows[0]
	if first.ExternalID != "C-001" || first.Name != "Alice Smith" ||
		first.BalanceCents != 123456 || first.Status != "active" {
		t.Fatalf("transformed row wrong: %+v", first)
	}
	// Large decimal must not lose precision: 100000000000.00 * 100 = 1e13 cents.
	var bigRow customerRow
	for _, r := range rows {
		if r.ExternalID == "C-003" {
			bigRow = r
		}
	}
	if bigRow.BalanceCents != 10000000000000 {
		t.Fatalf("decimal precision lost: %+v", bigRow)
	}
}

// AC1: DB source, both query and table pull variants.
func TestDBPullEndToEnd(t *testing.T) {
	dsn := dbSource(t)
	for _, tc := range []struct{ name, pull string }{
		{"query", `query: "SELECT external_id, full_name, balance, status, last_seen FROM customers"`},
		{"table", `table: customers`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t, secretMap{"secret:DB_DSN": dsn})
			defer h.engine.Close()
			pipe := registerEnabled(t, h, dbDefinition("db-"+tc.name, tc.pull))
			run, err := h.engine.Run(context.Background(), pipe.ID)
			if err != nil {
				t.Fatal(err)
			}
			if run.Counts.Written != len(fixtureRows) {
				t.Fatalf("counts: %+v", run.Counts)
			}
			if rows := queryCustomers(t, h.dataDB); len(rows) != len(fixtureRows) {
				t.Fatalf("landed %d rows", len(rows))
			}
		})
	}
}

// AC1: CSV source.
func TestCSVPullEndToEnd(t *testing.T) {
	h := newHarness(t, secretMap{})
	defer h.engine.Close()
	pipe := registerEnabled(t, h, csvDefinition("csv-e2e", csvSource(t, false)))
	run, err := h.engine.Run(context.Background(), pipe.ID)
	if err != nil {
		t.Fatal(err)
	}
	if run.Counts.Written != len(fixtureRows) {
		t.Fatalf("counts: %+v", run.Counts)
	}
	if rows := queryCustomers(t, h.dataDB); len(rows) != len(fixtureRows) {
		t.Fatalf("landed %d rows", len(rows))
	}
}

// AC2: re-running is idempotent.
func TestIdempotentRerun(t *testing.T) {
	apiKey := "e2e-api-key"
	srv := restSource(t, apiKey, false)
	h := newHarness(t, secretMap{"secret:API_KEY": apiKey})
	defer h.engine.Close()
	pipe := registerEnabled(t, h, restDefinition("rerun-e2e", srv.URL))

	first, err := h.engine.Run(context.Background(), pipe.ID)
	if err != nil {
		t.Fatal(err)
	}
	before := queryCustomers(t, h.dataDB)
	second, err := h.engine.Run(context.Background(), pipe.ID)
	if err != nil {
		t.Fatal(err)
	}
	after := queryCustomers(t, h.dataDB)

	if first.Counts.Written != second.Counts.Written || len(before) != len(after) {
		t.Fatalf("re-run changed counts: %+v vs %+v; rows %d vs %d", first.Counts, second.Counts, len(before), len(after))
	}
	if !reflect.DeepEqual(projection(before), projection(after)) {
		t.Fatalf("re-run changed data")
	}
	var links int64
	if err := h.dataDB.Table("pipe_identity_map").Count(&links).Error; err != nil {
		t.Fatal(err)
	}
	if links != int64(len(fixtureRows)) {
		t.Fatalf("identity map has %d rows, want %d", links, len(fixtureRows))
	}
}

// AC2: a rejected record is quarantined and never fails the whole run.
func TestRejectionQuarantined(t *testing.T) {
	h := newHarness(t, secretMap{})
	defer h.engine.Close()
	pipe := registerEnabled(t, h, csvDefinition("quarantine-e2e", csvSource(t, true)))
	run, err := h.engine.Run(context.Background(), pipe.ID)
	if err != nil {
		t.Fatal(err)
	}
	if run.Status != "partial" || run.Counts.Rejected != 1 || run.Counts.Written != len(fixtureRows) {
		t.Fatalf("expected partial run with 1 rejection, got %+v", run)
	}
	var q struct {
		Reason string
		Raw    []byte
	}
	if err := h.dataDB.Table("pipe_quarantine").First(&q).Error; err != nil {
		t.Fatalf("quarantine row missing: %v", err)
	}
	if !strings.Contains(q.Reason, "missing required field") {
		t.Fatalf("quarantine reason = %q", q.Reason)
	}
	if len(q.Raw) == 0 {
		t.Fatal("quarantine raw payload empty")
	}
}

// AC3: discard the data plane, re-pull, and confirm the durable planes survived.
func TestDiscardDataPlaneRebuild(t *testing.T) {
	const apiKey = "e2e-api-key"
	srv := restSource(t, apiKey, false)
	h := newHarness(t, secretMap{"secret:API_KEY": apiKey})
	defer h.engine.Close()
	pipe := registerEnabled(t, h, restDefinition("rebuild-e2e", srv.URL))

	if _, err := h.engine.Run(context.Background(), pipe.ID); err != nil {
		t.Fatal(err)
	}
	before := projection(queryCustomers(t, h.dataDB))
	auditBefore := len(h.sink.records())

	var defsBefore, runsBefore int64
	h.controlDB.Table("pipe_definitions").Count(&defsBefore)
	h.controlDB.Table("pipe_runs").Count(&runsBefore)

	eng2, freshDB := h.newEngineWithFreshDataDB(t)
	defer eng2.Close()
	if _, err := eng2.Run(context.Background(), pipe.ID); err != nil {
		t.Fatal(err)
	}
	after := projection(queryCustomers(t, freshDB))
	if !reflect.DeepEqual(before, after) {
		t.Fatalf("rebuild produced different data: %+v vs %+v", before, after)
	}

	var defsAfter, runsAfter int64
	h.controlDB.Table("pipe_definitions").Count(&defsAfter)
	h.controlDB.Table("pipe_runs").Count(&runsAfter)
	if defsAfter != defsBefore || runsAfter != runsBefore+1 {
		t.Fatalf("durable planes changed: defs %d->%d runs %d->%d", defsBefore, defsAfter, runsBefore, runsAfter)
	}
	if len(h.sink.records()) < auditBefore {
		t.Fatal("audit ledger lost records after data-plane discard")
	}
}

// AC4: the audit ledger holds only action metadata; identifiers are hashed by default.
func TestAuditActionOnlyAndHashed(t *testing.T) {
	const apiKey = "e2e-api-key"
	srv := restSource(t, apiKey, false)
	h := newHarness(t, secretMap{"secret:API_KEY": apiKey})
	pipe := registerEnabled(t, h, restDefinition("audit-e2e", srv.URL))
	if _, err := h.engine.Run(context.Background(), pipe.ID); err != nil {
		t.Fatal(err)
	}
	_ = h.engine.Close() // flush the async audit sink

	recs := h.sink.records()
	if len(recs) == 0 {
		t.Fatal("no audit records persisted")
	}
	for _, r := range recs {
		var details goaudit.Details
		if err := json.Unmarshal(r.Details, &details); err != nil {
			t.Fatal(err)
		}
		if details.Before != nil || details.After != nil {
			t.Fatalf("audit %q carried data (Before/After set)", r.Action)
		}
		blob := string(r.Details)
		for _, sensitive := range []string{"Alice Smith", "1234.56", "C-001", "e2e-api-key"} {
			if strings.Contains(blob, sensitive) {
				t.Fatalf("audit leaked %q", sensitive)
			}
		}
		if r.Action == "record.written" {
			t.Fatal("record.written should be absent with recordLevelSuccess=false")
		}
	}
	// Identifiers are hashed by default (hashIdentifiers omitted from the definition).
	var started auditRecordRow
	for _, r := range recs {
		if r.Action == "pipe.run.started" {
			started = r
		}
	}
	if started.ID == "" {
		t.Fatal("missing pipe.run.started")
	}
	if len(started.EntityID) != 64 {
		t.Fatalf("identifier not hashed: %q (len %d)", started.EntityID, len(started.EntityID))
	}
	if started.EntityID == pipe.ID {
		t.Fatal("audit stored the plaintext pipe id")
	}
}

// AC5: credentials never appear in logs, errors, or audit.
func TestNoSecretLeak(t *testing.T) {
	const apiKey = "SUPER_SECRET_VALUE_XYZ"
	srv := restSource(t, apiKey, true) // always 401
	var logs bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&logs, nil))
	h := newHarnessWithLogger(t, secretMap{"secret:API_KEY": apiKey}, logger)
	defer h.engine.Close()

	pipe := registerEnabled(t, h, restDefinition("noleak-e2e", srv.URL))
	_, err := h.engine.Run(context.Background(), pipe.ID)
	if err == nil {
		t.Fatal("expected auth failure")
	}
	_ = h.engine.Close()
	if strings.Contains(err.Error(), apiKey) {
		t.Fatalf("error leaked secret: %v", err)
	}
	if strings.Contains(logs.String(), apiKey) {
		t.Fatal("logger leaked secret")
	}
	for _, r := range h.sink.records() {
		if strings.Contains(string(r.Details), apiKey) {
			t.Fatal("audit leaked secret")
		}
	}
}

// Security checklist: field-level encryption at rest with round-trip.
func TestEncryptionAtRest(t *testing.T) {
	const apiKey = "e2e-api-key"
	const encPass = "field-encryption-passphrase"
	srv := restSource(t, apiKey, false)
	h := newHarness(t, secretMap{"secret:API_KEY": apiKey, "secret:ENC_KEY": encPass})
	defer h.engine.Close()

	yaml := strings.Replace(restDefinition("encrypt-e2e", srv.URL),
		"policy:\n",
		"policy:\n  encryption: {keyRef: secret:ENC_KEY, fields: [name]}\n", 1)
	pipe := registerEnabled(t, h, yaml)
	if _, err := h.engine.Run(context.Background(), pipe.ID); err != nil {
		t.Fatal(err)
	}

	var cipherText string
	if err := h.dataDB.Table("customers").Select("name").
		Where("external_id = ?", "C-001").Scan(&cipherText).Error; err != nil {
		t.Fatal(err)
	}
	if cipherText == "Alice Smith" || cipherText == "" {
		t.Fatalf("name stored in plaintext or empty: %q", cipherText)
	}
	sealed, err := base64.StdEncoding.DecodeString(cipherText)
	if err != nil {
		t.Fatalf("ciphertext not base64: %v", err)
	}
	key := sha256.Sum256([]byte(encPass))
	block, err := aes.NewCipher(key[:])
	if err != nil {
		t.Fatal(err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		t.Fatal(err)
	}
	if len(sealed) < gcm.NonceSize() {
		t.Fatal("ciphertext too short")
	}
	nonce, ct := sealed[:gcm.NonceSize()], sealed[gcm.NonceSize():]
	plain, err := gcm.Open(nil, nonce, ct, nil)
	if err != nil {
		t.Fatalf("decrypt failed: %v", err)
	}
	var name string
	if err := json.Unmarshal(plain, &name); err != nil {
		t.Fatal(err)
	}
	if name != "Alice Smith" {
		t.Fatalf("decrypted name = %q", name)
	}
}

// Security checklist: SSRF egress allowlist.
func TestSSRFAllowlist(t *testing.T) {
	const apiKey = "e2e-api-key"
	srv := restSource(t, apiKey, false)
	h := newHarness(t, secretMap{"secret:API_KEY": apiKey})
	defer h.engine.Close()
	u, err := url.Parse(srv.URL)
	if err != nil {
		t.Fatal(err)
	}

	yaml := restDefinition("ssrf-e2e", srv.URL)
	bad, err := gopipe.ParseDefinition([]byte(yaml))
	if err != nil {
		t.Fatal(err)
	}
	bad.Source.Connection.AllowedHosts = []string{"allowed.example.com"}
	p1, err := h.engine.Register(context.Background(), bad)
	if err != nil {
		t.Fatal(err)
	}
	if err := h.engine.Enable(context.Background(), p1.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := h.engine.Run(context.Background(), p1.ID); err == nil {
		t.Fatal("expected disallowed host to fail")
	} else if app, ok := goerror.As(err); !ok || app.Key != gopipe.PipeSourceUnreachable {
		t.Fatalf("expected PipeSourceUnreachable, got %v", err)
	}

	good, err := gopipe.ParseDefinition([]byte(yaml))
	if err != nil {
		t.Fatal(err)
	}
	good.Source.Connection.AllowedHosts = []string{u.Host}
	p2, err := h.engine.Register(context.Background(), good)
	if err != nil {
		t.Fatal(err)
	}
	if err := h.engine.Enable(context.Background(), p2.ID); err != nil {
		t.Fatal(err)
	}
	run, err := h.engine.Run(context.Background(), p2.ID)
	if err != nil {
		t.Fatal(err)
	}
	if run.Counts.Written == 0 {
		t.Fatal("allowed host did not pull records")
	}
}

type denyAuthorizer struct{}

func (denyAuthorizer) Require(string) gin.HandlerFunc {
	return func(c *gin.Context) { c.AbortWithStatus(http.StatusForbidden) }
}

// AC6/routes: drive the admin HTTP surface end-to-end, including RBAC.
func TestHTTPAdminFlow(t *testing.T) {
	gin.SetMode(gin.TestMode)
	const apiKey = "e2e-api-key"
	srv := restSource(t, apiKey, false)
	h := newHarness(t, secretMap{"secret:API_KEY": apiKey})
	defer h.engine.Close()

	router := gin.New()
	h.engine.RegisterRoutes(router.Group("/"), gopipe.RouteOptions{})

	// Upload (valid definition).
	w := httptest.NewRecorder()
	req, _ := http.NewRequest(http.MethodPost, "/pipes", bytes.NewBufferString(restDefinition("http-e2e", srv.URL)))
	router.ServeHTTP(w, req)
	if w.Code != http.StatusCreated {
		t.Fatalf("upload: expected 201, got %d: %s", w.Code, w.Body.String())
	}
	var pipe gopipe.Pipe
	if err := json.Unmarshal(w.Body.Bytes(), &pipe); err != nil {
		t.Fatal(err)
	}

	// Enable.
	w = httptest.NewRecorder()
	req, _ = http.NewRequest(http.MethodPost, "/pipes/"+pipe.ID+"/enable", nil)
	router.ServeHTTP(w, req)
	if w.Code != http.StatusNoContent {
		t.Fatalf("enable: expected 204, got %d", w.Code)
	}

	// Run.
	w = httptest.NewRecorder()
	req, _ = http.NewRequest(http.MethodPost, "/pipes/"+pipe.ID+"/run", nil)
	router.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("run: expected 200, got %d: %s", w.Code, w.Body.String())
	}
	var run gopipe.Run
	if err := json.Unmarshal(w.Body.Bytes(), &run); err != nil {
		t.Fatal(err)
	}
	if run.Counts.Written == 0 {
		t.Fatal("HTTP run wrote no records")
	}

	// Get run (this route previously 404'd on a param-name mismatch).
	w = httptest.NewRecorder()
	req, _ = http.NewRequest(http.MethodGet, fmt.Sprintf("/pipes/%s/runs/%s", pipe.ID, run.ID), nil)
	router.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("get-run: expected 200, got %d", w.Code)
	}

	// Cross-pipe run lookup must be rejected.
	w = httptest.NewRecorder()
	req, _ = http.NewRequest(http.MethodGet, fmt.Sprintf("/pipes/other/runs/%s", run.ID), nil)
	router.ServeHTTP(w, req)
	if w.Code != http.StatusNotFound {
		t.Fatalf("cross-pipe get-run: expected 404, got %d", w.Code)
	}

	// Invalid upload.
	w = httptest.NewRecorder()
	req, _ = http.NewRequest(http.MethodPost, "/pipes", bytes.NewBufferString("version: 99\nname: x\n"))
	router.ServeHTTP(w, req)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("invalid upload: expected 400, got %d", w.Code)
	}

	// Flush audit, then read it back through the admin API.
	_ = h.engine.Close()
	w = httptest.NewRecorder()
	req, _ = http.NewRequest(http.MethodGet, "/pipes/"+pipe.ID+"/audit", nil)
	router.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("read-audit: expected 200, got %d: %s", w.Code, w.Body.String())
	}
	var auditBody struct {
		Records []goaudit.Record `json:"records"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &auditBody); err != nil {
		t.Fatal(err)
	}
	if len(auditBody.Records) == 0 {
		t.Fatal("read-audit returned no records")
	}

	// RBAC: a deny authorizer blocks the list endpoint.
	denyEng, err := gopipe.New(gopipe.Options{
		DataDB: newGORMDB(t, "deny-data"), ControlDB: newGORMDB(t, "deny-control"),
		AuditSink: h.sink, Secrets: h.secrets, Authorizer: denyAuthorizer{},
		Controller: &gopipe.ControllerOptions{Path: "pipes"},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer denyEng.Close()
	denyRouter := gin.New()
	denyEng.RegisterRoutes(denyRouter.Group("/"), gopipe.RouteOptions{})
	w = httptest.NewRecorder()
	req, _ = http.NewRequest(http.MethodGet, "/pipes", nil)
	denyRouter.ServeHTTP(w, req)
	if w.Code != http.StatusForbidden {
		t.Fatalf("RBAC: expected 403, got %d", w.Code)
	}
}

// Phase: preprocessing — N:1 mapping, anonymize + group, landed in the data plane.
func TestPreprocessingPipeline(t *testing.T) {
	dir := t.TempDir()
	csv := filepath.Join(dir, "people.csv")
	content := "id,first_name,last_name,dept,balance\n" +
		"1,Alice,Smith,eng,\"12.50\"\n" +
		"2,Bob,Jones,eng,\"5.00\"\n" +
		"3,Cara,Lee,sales,\"3.00\"\n"
	if err := os.WriteFile(csv, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	doc := fmt.Sprintf(`
version: 1
name: e2e-preprocess
source: {type: csv, connection: {path: %s, hasHeader: true, delimiter: ","}}
schema:
  fields:
    - {name: id, type: string, key: natural}
    - {name: first_name, type: string}
    - {name: last_name, type: string}
    - {name: dept, type: string}
    - {name: balance, type: decimal, scale: 2}
pipeline:
  stages:
    - type: anonymize
      fields:
        - {name: first_name, strategy: hash, keyRef: secret:ANON_SALT}
    - type: group
      by: [dept]
      aggregates:
        - {name: total, op: sum, field: balance}
        - {name: n, op: count}
mapping:
  target: {table: stg_preprocess}
  fields:
    - {remote: dept, local: dept, type: string}
    - {remote: total, local: total, type: float}
    - {remote: n, local: n, type: integer}
    - {remote: [first_name, last_name], local: sample, type: string, transform: "concat(\" \")"}
`, csv)
	eng, err := gopipe.New(gopipe.Options{
		DataDB: newGORMDB(t, "data"), ControlDB: newGORMDB(t, "control"),
		AuditSink: &durableAuditSink{}, Secrets: secretMap{"secret:PIPE_SECRET_KEY": "bootstrap", "secret:ANON_SALT": "salt"},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer eng.Close()
	info, err := eng.Register(context.Background(), mustParseE2E(t, doc))
	if err != nil {
		t.Fatal(err)
	}
	if err := eng.Enable(context.Background(), info.ID); err != nil {
		t.Fatal(err)
	}
	run, err := eng.Run(context.Background(), info.ID)
	if err != nil || run.Counts.Written != 2 {
		t.Fatalf("preprocess run: %+v %v", run, err)
	}
}

func mustParseE2E(t *testing.T, doc string) gopipe.PipeDefinition {
	t.Helper()
	def, err := gopipe.ParseDefinition([]byte(doc))
	if err != nil {
		t.Fatal(err)
	}
	return def
}

// Enveloped JSON responses: data.items + data.total, parsed via explicit paths.
func TestEnvelopedRESTResponseE2E(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-API-Key") != "env-key" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"message":"Resource Request successful successfully","data":{"items":[{"id":"1","full_name":"  Ada Lovelace  ","status":"ACTIVE","balance":"10.00","last_seen":"2026-01-01T00:00:00Z"}],"total":1,"page":1,"limit":2},"status":"success"}`)
	}))
	defer srv.Close()

	doc := fmt.Sprintf(`
version: 1
name: e2e-envelope
source:
  type: rest
  auth: {type: apikey, ref: secret:KEY, header: X-API-Key}
  connection: {baseUrl: %s}
  pull:
    resource: /items
    pagination: offset
    pageSize: 2
    recordsPath: data.items
    totalField: data.total
schema:
  fields:
    - {name: id, type: string, key: natural}
    - {name: full_name, type: string, required: true}
    - {name: status, type: string}
    - {name: balance, type: decimal, scale: 2}
    - {name: last_seen, type: datetime}
mapping:
  target: {table: stg_envelope}
  identity: {remote: id, local: id}
  fields:
    - {remote: id, local: id, type: string}
    - {remote: full_name, local: name, type: string, transform: trim}
    - {remote: balance, local: cents, type: integer, transform: multiply(100)}
    - {remote: status, local: status, type: string, transform: lower}
    - {remote: last_seen, local: updated_at, type: datetime}
`, srv.URL)

	eng, err := gopipe.New(gopipe.Options{
		DataDB: newGORMDB(t, "data"), ControlDB: newGORMDB(t, "control"),
		AuditSink: &durableAuditSink{}, Secrets: secretMap{"secret:PIPE_SECRET_KEY": "bootstrap", "secret:KEY": "env-key"},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer eng.Close()
	info, err := eng.Register(context.Background(), mustParseE2E(t, doc))
	if err != nil {
		t.Fatal(err)
	}
	if err := eng.Enable(context.Background(), info.ID); err != nil {
		t.Fatal(err)
	}
	run, err := eng.Run(context.Background(), info.ID)
	if err != nil || run.Counts.Written != 1 {
		t.Fatalf("envelope e2e: %+v %v", run, err)
	}
}

// Projects group pipes in the durable control plane. Deleting a project
// unassigns its pipes rather than deleting them.
func TestProjectsGroupingE2E(t *testing.T) {
	gin.SetMode(gin.TestMode)
	srv := restSource(t, "e2e-api-key", false)
	h := newHarness(t, secretMap{"secret:API_KEY": "e2e-api-key"})
	defer h.engine.Close()

	router := gin.New()
	h.engine.RegisterRoutes(router.Group("/"), gopipe.RouteOptions{})

	request := func(method, path, body string, want int) []byte {
		t.Helper()
		w := httptest.NewRecorder()
		req, _ := http.NewRequest(method, path, bytes.NewBufferString(body))
		router.ServeHTTP(w, req)
		if w.Code != want {
			t.Fatalf("%s %s: want %d, got %d: %s", method, path, want, w.Code, w.Body.String())
		}
		return w.Body.Bytes()
	}

	created := request(http.MethodPost, "/projects",
		`{"name":"Analytics","description":"training pulls","color":"#8b95e8"}`, http.StatusCreated)
	var project gopipe.ProjectInfo
	if err := json.Unmarshal(created, &project); err != nil {
		t.Fatal(err)
	}
	if project.ID == "" || project.Name != "Analytics" {
		t.Fatalf("project: %+v", project)
	}

	pipe := registerEnabled(t, h, restDefinition("project-pipe", srv.URL))
	assigned := request(http.MethodPut, "/pipes/"+pipe.ID+"/project",
		`{"projectId":"`+project.ID+`"}`, http.StatusOK)
	var assignedPipe gopipe.Pipe
	if err := json.Unmarshal(assigned, &assignedPipe); err != nil {
		t.Fatal(err)
	}
	if assignedPipe.ProjectID != project.ID {
		t.Fatalf("project assignment: %+v", assignedPipe)
	}

	// Filtered list shows only the grouped pipe; ungrouped pipes stay visible.
	filtered := request(http.MethodGet, "/pipes?projectId="+project.ID, "", http.StatusOK)
	if !bytes.Contains(filtered, []byte(`"Name":"project-pipe"`)) {
		t.Fatalf("filtered pipes: %s", filtered)
	}

	// Deleting the project unassigns the pipe — it still exists.
	request(http.MethodDelete, "/projects/"+project.ID, "", http.StatusNoContent)
	list := request(http.MethodGet, "/pipes", "", http.StatusOK)
	if !bytes.Contains(list, []byte(`"Name":"project-pipe"`)) {
		t.Fatalf("pipe was deleted with its project: %s", list)
	}
	check, err := h.engine.GetPipe(context.Background(), pipe.ID)
	if err != nil || check.ProjectID != "" {
		t.Fatalf("pipe after project delete: %+v %v", check, err)
	}
}

// Multi-source pipes land normalized tables in one namespace; pseudonym domains
// preserve joins across those tables, and the data explorer reads them read-only.
func TestMultiSourceNamespaceE2E(t *testing.T) {
	gin.SetMode(gin.TestMode)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-API-Key") != "e2e-key" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/profiles":
			fmt.Fprint(w, `[{"id":"p1","full_name":"Ada"}]`)
		case "/orders":
			fmt.Fprint(w, `[{"id":"o1","profile_id":"p1"},{"id":"o2","profile_id":"p1"}]`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	doc := fmt.Sprintf(`
version: 1
name: e2e-multi-source
streams:
  - name: profile
    source:
      type: rest
      auth: {type: apikey, ref: secret:KEY, header: X-API-Key}
      connection: {baseUrl: %s}
      pull: {resource: /profiles, pagination: none}
    schema:
      fields: [{name: id, type: string, key: natural}, {name: full_name, type: string}]
    mapping:
      target: {table: profile}
      identity: {remote: id, local: id}
      fields: [{remote: id, local: id, type: string}, {remote: full_name, local: name, type: string}]
  - name: order
    source:
      type: rest
      auth: {type: apikey, ref: secret:KEY, header: X-API-Key}
      connection: {baseUrl: %s}
      pull: {resource: /orders, pagination: none}
    schema:
      fields: [{name: id, type: string, key: natural}, {name: profile_id, type: string}]
    mapping:
      target: {table: order}
      identity: {remote: id, local: id}
      fields: [{remote: id, local: id, type: string}, {remote: profile_id, local: profile_id, type: string}]
      references: [{table: profile, key: profile_id}]
policy:
  pseudonym:
    - name: profile_id
      keyRef: secret:ANON_KEY
      fields: [profile.id, order.profile_id]
`, srv.URL, srv.URL)

	controlDB := newGORMDB(t, "control")
	sink, err := newDurableAuditSink(controlDB)
	if err != nil {
		t.Fatal(err)
	}
	eng, err := gopipe.New(gopipe.Options{
		DataDB: newGORMDB(t, "data"), ControlDB: controlDB,
		AuditSink: sink, AuditReader: sink,
		Secrets: secretMap{
			"secret:PIPE_SECRET_KEY": "bootstrap", "secret:KEY": "e2e-key", "secret:ANON_KEY": "anon",
		},
		Namespaces:   true,
		NamespaceDir: filepath.Join(t.TempDir(), "ns"),
		Controller:   &gopipe.ControllerOptions{Path: "pipes"},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer eng.Close()

	router := gin.New()
	eng.RegisterRoutes(router.Group("/"), gopipe.RouteOptions{})

	request := func(method, path, body string, want int) []byte {
		t.Helper()
		w := httptest.NewRecorder()
		req, _ := http.NewRequest(method, path, bytes.NewBufferString(body))
		router.ServeHTTP(w, req)
		if w.Code != want {
			t.Fatalf("%s %s: want %d, got %d: %s", method, path, want, w.Code, w.Body.String())
		}
		return w.Body.Bytes()
	}

	created := request(http.MethodPost, "/pipes", doc, http.StatusCreated)
	var pipe gopipe.Pipe
	if err := json.Unmarshal(created, &pipe); err != nil {
		t.Fatal(err)
	}
	request(http.MethodPost, "/pipes/"+pipe.ID+"/enable", "", http.StatusNoContent)
	runBody := request(http.MethodPost, "/pipes/"+pipe.ID+"/run", "", http.StatusOK)
	var run gopipe.Run
	if err := json.Unmarshal(runBody, &run); err != nil {
		t.Fatal(err)
	}
	if run.Counts.Written != 3 {
		t.Fatalf("written=%d, want 3: %+v", run.Counts.Written, run)
	}

	// Table listing is scoped to the pipe's namespace.
	tablesBody := request(http.MethodGet, "/data/tables?pipeId="+pipe.ID, "", http.StatusOK)
	if !bytes.Contains(tablesBody, []byte(`"name":"profile"`)) || !bytes.Contains(tablesBody, []byte(`"name":"order"`)) {
		t.Fatalf("tables: %s", tablesBody)
	}

	// A read-time join across the two pseudonymized tables works.
	query := `SELECT p.name, COUNT(*) AS n FROM profile p JOIN "order" o ON o.profile_id = p.id GROUP BY p.name`
	queryBody, _ := json.Marshal(map[string]string{"sql": query})
	res := request(http.MethodPost, "/data/query?pipeId="+pipe.ID, string(queryBody), http.StatusOK)
	if !bytes.Contains(res, []byte(`["Ada",2]`)) {
		t.Fatalf("join result: %s", res)
	}

	// Writes remain rejected.
	bad, _ := json.Marshal(map[string]string{"sql": "DELETE FROM profile"})
	request(http.MethodPost, "/data/query?pipeId="+pipe.ID, string(bad), http.StatusBadRequest)
}

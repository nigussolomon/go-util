package gopipe

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	goerror "github.com/nigussolomon/go-util/libs/go-error"
	"gorm.io/gorm"
)

func TestGetRunRouteScoping(t *testing.T) {
	gin.SetMode(gin.TestMode)
	csv := writeCSV(t, "id,name\n1,Ann\n")
	def, _ := ParseDefinition([]byte(strings.Replace(tEngineCSV, "__PATH__", csv, 1)))

	eng := newTestEngine(t, fakeAuthorizer{})
	info, _ := eng.Register(context.Background(), def)
	_ = eng.Enable(context.Background(), info.ID)
	res, err := eng.Run(context.Background(), info.ID)
	if err != nil {
		t.Fatal(err)
	}

	r := gin.New()
	eng.RegisterRoutes(r.Group("/"), RouteOptions{})

	// Correct path returns the run.
	w := httptest.NewRecorder()
	req, _ := http.NewRequest(http.MethodGet, "/pipes/"+info.ID+"/runs/"+res.ID, nil)
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", w.Code)
	}

	// A different pipe id must NOT resolve this run.
	w = httptest.NewRecorder()
	req, _ = http.NewRequest(http.MethodGet, "/pipes/other/runs/"+res.ID, nil)
	r.ServeHTTP(w, req)
	if w.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for cross-pipe run, got %d", w.Code)
	}
}

func TestMultiplyExactPrecision(t *testing.T) {
	// 90071992547409.93 * 100 = 9007199254740993 (2^53+1) cannot round-trip float64.
	v, err := applyTransform("90071992547409.93", "multiply(100)", nil)
	if err != nil {
		t.Fatal(err)
	}
	if v != "9007199254740993" {
		t.Fatalf("multiply precision lost: got %v", v)
	}

	if got, _ := multiplyExact("12.50", "100"); got != "1250" {
		t.Fatalf("12.50*100 = %q", got)
	}
	if got, _ := multiplyExact("12.5", "0.01"); got != "0.125" {
		t.Fatalf("12.5*0.01 = %q", got)
	}
	if got, _ := multiplyExact("-1.5", "2"); got != "-3" {
		t.Fatalf("-1.5*2 = %q", got)
	}
}

func TestValidateAuthOAuth2AndMTLSNoRef(t *testing.T) {
	// OAuth2 and mTLS must validate without a meaningless "ref".
	oauth := mustParse(t, `
version: 1
name: o
source:
  type: rest
  auth:
    type: oauth2-client-credentials
    clientId: cid
    clientSecretRef: secret:CS
    tokenUrl: https://auth.example.com/token
  connection: {baseUrl: https://x}
  pull: {resource: /a}
schema:
  fields: [{name: id, type: string, key: natural}]
mapping:
  target: {table: t}
  identity: {remote: id, local: id}
  fields: [{remote: id, local: id, type: string}]
`)
	if oauth.Source.Auth.Type != "oauth2-client-credentials" {
		t.Fatalf("bad parse")
	}

	mtls := mustParse(t, `
version: 1
name: m
source:
  type: rest
  auth:
    type: mtls
    certRef: secret:CERT
    keyRef: secret:KEY
  connection: {baseUrl: https://x}
  pull: {resource: /a}
schema:
  fields: [{name: id, type: string, key: natural}]
mapping:
  target: {table: t}
  identity: {remote: id, local: id}
  fields: [{remote: id, local: id, type: string}]
`)
	if mtls.Source.Auth.Type != "mtls" {
		t.Fatalf("bad parse")
	}
}

func TestValidateAuthRejectsIncompleteAndUnknown(t *testing.T) {
	// oauth2 missing clientSecretRef
	mustFail(t, `
version: 1
name: x
source:
  type: rest
  auth:
    type: oauth2-client-credentials
    clientId: cid
    tokenUrl: https://auth.example.com/token
  connection: {baseUrl: https://x}
  pull: {resource: /a}
schema:
  fields: [{name: id, type: string, key: natural}]
mapping:
  target: {table: t}
  identity: {remote: id, local: id}
  fields: [{remote: id, local: id, type: string}]
`)
	// unknown auth type
	mustFail(t, `
version: 1
name: x
source:
  type: rest
  auth: {type: weird, ref: secret:T}
  connection: {baseUrl: https://x}
  pull: {resource: /a}
schema:
  fields: [{name: id, type: string, key: natural}]
mapping:
  target: {table: t}
  identity: {remote: id, local: id}
  fields: [{remote: id, local: id, type: string}]
`)
}

func TestRunDisabledPipeFails(t *testing.T) {
	csv := writeCSV(t, "id,name\n1,Ann\n")
	def, _ := ParseDefinition([]byte(strings.Replace(tEngineCSV, "__PATH__", csv, 1)))
	eng, err := New(Options{DataDB: newDB(t, "data"), ControlDB: newDB(t, "control"), AuditSink: &captureSink{}, Secrets: fakeSecrets{}})
	if err != nil {
		t.Fatal(err)
	}
	defer eng.Close()

	info, _ := eng.Register(context.Background(), def) // registered as disabled
	if _, err := eng.Run(context.Background(), info.ID); err == nil {
		t.Fatal("expected a disabled pipe to refuse to run")
	} else if app, ok := goerror.As(err); !ok || app.Key != PipeDisabled || app.StatusCode != http.StatusConflict {
		t.Fatalf("expected PipeDisabled/409, got %v", err)
	}

	// After enabling it runs.
	_ = eng.Enable(context.Background(), info.ID)
	if _, err := eng.Run(context.Background(), info.ID); err != nil {
		t.Fatalf("enabled pipe should run: %v", err)
	}
}

func TestUploadCapRejected(t *testing.T) {
	gin.SetMode(gin.TestMode)
	eng := newTestEngine(t, fakeAuthorizer{})
	eng.opts.MaxUploadBytes = 10

	r := gin.New()
	eng.RegisterRoutes(r.Group("/"), RouteOptions{})

	w := httptest.NewRecorder()
	req, _ := http.NewRequest(http.MethodPost, "/pipes", bytes.NewBufferString(strings.Repeat("x", 100)))
	r.ServeHTTP(w, req)
	if w.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("expected 413 for oversized upload, got %d", w.Code)
	}
}

func TestRESTConnectorRejectsResourceHostBypass(t *testing.T) {
	baseDef := PipeDefinition{
		Source: Source{
			Type: SourceREST,
			Connection: ConnectionConfig{
				BaseURL:      "https://good.example.com",
				AllowedHosts: []string{"good.example.com"},
			},
		},
	}

	for _, resource := range []string{"@evil.com/data", ".evil.com/data"} {
		def := baseDef
		def.Source.Pull.Resource = resource
		_, err := newRESTConnector(def, fakeSecrets{})
		if err == nil {
			t.Fatalf("expected resource %q to be rejected by host allowlist", resource)
		}
		if app, ok := goerror.As(err); !ok || app.Key != PipeSourceUnreachable {
			t.Fatalf("resource %q err = %v, want PipeSourceUnreachable", resource, err)
		}
	}

	validDef := baseDef
	validDef.Source.Pull.Resource = "/valid/path"
	if _, err := newRESTConnector(validDef, fakeSecrets{}); err != nil {
		t.Fatalf("expected valid resource to succeed, got %v", err)
	}
}

func TestSinkUpsertBatchCancelAndSeparateNamespaceLinksFallback(t *testing.T) {
	def := PipeDefinition{
		Mapping: Mapping{
			Target:   SinkTarget{Table: "items"},
			Identity: IdentityConfig{Remote: FieldRef{"id"}, Local: FieldRef{"id"}},
			Fields: []FieldMap{
				{Remote: FieldRef{"id"}, Local: "id", Type: "string"},
				{Remote: FieldRef{"name"}, Local: "name", Type: "string"},
			},
		},
	}
	items := []upsertItem{
		{row: map[string]any{"id": "1", "name": "one"}, idVal: "1", extID: "1"},
		{row: map[string]any{"id": "2", "name": "two"}, idVal: "2", extID: "2"},
	}

	t.Run("cancel after landing commits does not quarantine landed rows", func(t *testing.T) {
		rootDB := newDB(t, "sink-cancel-root")
		nsDB := newDB(t, "sink-cancel-ns")
		ns := &namespace{db: nsDB, dialect: "sqlite"}
		sk := newSink(rootDB, def, fakeSecrets{}, "pipe-1", ns)
		if err := sk.EnsureTable(context.Background()); err != nil {
			t.Fatal(err)
		}

		ctx, cancel := context.WithCancel(context.Background())
		cbName := "test:cancel_on_links"
		if err := rootDB.Callback().Create().Before("gorm:create").Register(cbName, func(tx *gorm.DB) {
			if tx.Statement.Table == "pipe_identity_map" {
				cancel()
				tx.AddError(context.Canceled)
			}
		}); err != nil {
			t.Fatal(err)
		}
		defer func() {
			_ = rootDB.Callback().Create().Remove(cbName)
		}()

		written, failures := sk.UpsertBatch(ctx, items)
		if len(written) != 0 || len(failures) != 0 {
			t.Fatalf("expected short-circuit with no failures on cancel, got written=%v failures=%v", written, failures)
		}
		var count int64
		if err := nsDB.Table("items").Count(&count).Error; err != nil {
			t.Fatal(err)
		}
		if count != 2 {
			t.Fatalf("landed row count = %d, want 2", count)
		}
	})

	t.Run("separate namespace retries only writeLinks without re-upserting landing", func(t *testing.T) {
		rootDB := newDB(t, "sink-retry-root")
		nsDB := newDB(t, "sink-retry-ns")
		ns := &namespace{db: nsDB, dialect: "sqlite"}
		sk := newSink(rootDB, def, fakeSecrets{}, "pipe-2", ns)
		if err := sk.EnsureTable(context.Background()); err != nil {
			t.Fatal(err)
		}

		landingWrites := 0
		nsCB := "test:count_landing_writes"
		if err := nsDB.Callback().Create().Before("gorm:create").Register(nsCB, func(tx *gorm.DB) {
			if tx.Statement.Table == "items" {
				landingWrites++
			}
		}); err != nil {
			t.Fatal(err)
		}
		defer func() {
			_ = nsDB.Callback().Create().Remove(nsCB)
		}()

		failedOnce := false
		rootCB := "test:fail_batch_links_once"
		if err := rootDB.Callback().Create().Before("gorm:create").Register(rootCB, func(tx *gorm.DB) {
			if tx.Statement.Table == "pipe_identity_map" && !failedOnce {
				failedOnce = true
				tx.AddError(errors.New("transient link batch failure"))
			}
		}); err != nil {
			t.Fatal(err)
		}
		defer func() {
			_ = rootDB.Callback().Create().Remove(rootCB)
		}()

		written, failures := sk.UpsertBatch(context.Background(), items)
		if len(written) != 2 || len(failures) != 0 {
			t.Fatalf("written=%v failures=%v, want 2 written and 0 failures", written, failures)
		}
		if landingWrites != 1 {
			t.Fatalf("landingWrites = %d, want 1 (must not re-upsert landed rows)", landingWrites)
		}
		var linkCount int64
		if err := rootDB.Model(&identityMapRow{}).Where("pipe_id = ?", "pipe-2").Count(&linkCount).Error; err != nil {
			t.Fatal(err)
		}
		if linkCount != 2 {
			t.Fatalf("linkCount = %d, want 2", linkCount)
		}
	})
}

package gopipe

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	goerror "github.com/nigussolomon/go-util/libs/go-error"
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

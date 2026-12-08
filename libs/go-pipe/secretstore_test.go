package gopipe

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestSecretStoreRoundTripAndIsolation(t *testing.T) {
	db := newDB(t, "control")
	store, err := newSecretStore(db, []byte("master-key"))
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Set("p1", "BASIC_PASS", []byte("s3cr3t")); err != nil {
		t.Fatal(err)
	}
	got, err := store.Get("p1", "BASIC_PASS")
	if err != nil || string(got) != "s3cr3t" {
		t.Fatalf("got %q err %v", got, err)
	}
	keys, err := store.List("p1")
	if err != nil || len(keys) != 1 || keys[0] != "BASIC_PASS" {
		t.Fatalf("keys=%v err=%v", keys, err)
	}
	// Another pipe cannot see it.
	if _, err := store.Get("p2", "BASIC_PASS"); err == nil {
		t.Fatal("secret leaked across pipes")
	}
	// Overwrite and delete.
	_ = store.Set("p1", "BASIC_PASS", []byte("new"))
	got, _ = store.Get("p1", "BASIC_PASS")
	if string(got) != "new" {
		t.Fatalf("overwrite failed: %q", got)
	}
	_ = store.Delete("p1", "BASIC_PASS")
	if _, err := store.Get("p1", "BASIC_PASS"); err == nil {
		t.Fatal("delete failed")
	}
}

func TestSecretStoreWrongKey(t *testing.T) {
	db := newDB(t, "control-a")
	s1, _ := newSecretStore(db, []byte("key-one"))
	_ = s1.Set("p", "K", []byte("value"))
	s2, _ := newSecretStore(db, []byte("key-two"))
	if _, err := s2.Get("p", "K"); err == nil {
		t.Fatal("wrong master key decrypted a secret")
	}
}

func TestPipeScopedSecretsFallback(t *testing.T) {
	db := newDB(t, "control")
	store, _ := newSecretStore(db, []byte("master-key"))
	_ = store.Set("p1", "FROM_STORE", []byte("stored"))
	scoped := &pipeScopedSecrets{pipeID: "p1", store: store, root: fakeSecrets{
		"secret:FROM_STORE": "should-not-be-used", // env must NOT win over the store
		"secret:FROM_ENV":   "env-value",
	}}
	v, err := scoped.Get(context.Background(), "secret:FROM_STORE")
	if err != nil || string(v) != "stored" {
		t.Fatalf("store resolution failed: %q %v", v, err)
	}
	v, err = scoped.Get(context.Background(), "secret:FROM_ENV")
	if err != nil || string(v) != "env-value" {
		t.Fatalf("env fallback failed: %q %v", v, err)
	}

	other := &pipeScopedSecrets{pipeID: "p2", store: store, root: fakeSecrets{"secret:FROM_STORE": "env-fallback"}}
	v, err = other.Get(context.Background(), "secret:FROM_STORE")
	if err != nil || string(v) != "env-fallback" {
		t.Fatalf("cross-pipe isolation failed: %q %v", v, err)
	}
}

func secretAPIDefinition(baseURL string) string {
	return fmt.Sprintf(`
version: 1
name: secret-api
source:
  type: rest
  auth: {type: apikey, ref: secret:API_KEY, header: X-API-Key}
  connection: {baseUrl: %s}
  pull: {resource: /records, pagination: none, pageSize: 2}
schema:
  fields: [{name: id, type: string, key: natural}, {name: name, type: string}]
mapping:
  target: {table: secret_records}
  identity: {remote: id, local: id}
  fields:
    - {remote: id, local: id, type: string}
    - {remote: name, local: name, type: string}
`, baseURL)
}

func TestSecretAdminAPIAndRun(t *testing.T) {
	gin.SetMode(gin.TestMode)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-API-Key") != "k" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		fmt.Fprint(w, `[{"id":"1","name":"Ann"}]`)
	}))
	defer srv.Close()

	eng, err := New(Options{
		DataDB: newDB(t, "data"), ControlDB: newDB(t, "control"),
		AuditSink:  &captureSink{},
		Secrets:    fakeSecrets{"secret:PIPE_SECRET_KEY": "bootstrap-key"},
		Controller: &ControllerOptions{Path: "pipes"},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer eng.Close()
	router := gin.New()
	eng.RegisterRoutes(router.Group("/"), RouteOptions{})

	def, err := ParseDefinition([]byte(secretAPIDefinition(srv.URL)))
	if err != nil {
		t.Fatal(err)
	}
	pipe, err := eng.Register(context.Background(), def)
	if err != nil {
		t.Fatal(err)
	}

	// No secret yet: the store is configured, so resolution falls back to the root
	// resolver, which has no API_KEY -> the run fails.
	if err := eng.Enable(context.Background(), pipe.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := eng.Run(context.Background(), pipe.ID); err == nil {
		t.Fatal("expected run to fail without the secret")
	}

	// Put the secret via the admin API.
	w := httptest.NewRecorder()
	req, _ := http.NewRequest(http.MethodPut, "/pipes/"+pipe.ID+"/secrets/API_KEY", bytes.NewBufferString("k"))
	router.ServeHTTP(w, req)
	if w.Code != http.StatusNoContent {
		t.Fatalf("set secret: %d %s", w.Code, w.Body.String())
	}

	// List returns names only.
	w = httptest.NewRecorder()
	req, _ = http.NewRequest(http.MethodGet, "/pipes/"+pipe.ID+"/secrets", nil)
	router.ServeHTTP(w, req)
	if w.Code != http.StatusOK || !bytes.Contains(w.Body.Bytes(), []byte("API_KEY")) {
		t.Fatalf("list secrets: %d %s", w.Code, w.Body.String())
	}
	if bytes.Contains(w.Body.Bytes(), []byte("k")) {
		t.Fatal("list leaked the secret value")
	}

	// Now the run succeeds using the pipe-scoped secret.
	run, err := eng.Run(context.Background(), pipe.ID)
	if err != nil || run.Counts.Written != 1 {
		t.Fatalf("run with stored secret: %+v %v", run, err)
	}

	// Delete and confirm the run fails again.
	w = httptest.NewRecorder()
	req, _ = http.NewRequest(http.MethodDelete, "/pipes/"+pipe.ID+"/secrets/API_KEY", nil)
	router.ServeHTTP(w, req)
	if w.Code != http.StatusNoContent {
		t.Fatalf("delete secret: %d", w.Code)
	}
	if _, err := eng.Run(context.Background(), pipe.ID); err == nil {
		t.Fatal("expected run to fail after secret deletion")
	}

	_ = eng.Close()
}

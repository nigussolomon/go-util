package gopipe

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	goerror "github.com/nigussolomon/go-util/libs/go-error"
)

type fakeSecrets map[string]string

func (f fakeSecrets) Get(_ context.Context, ref string) ([]byte, error) {
	if v, ok := f[ref]; ok {
		return []byte(v), nil
	}
	return nil, fmt.Errorf("no secret %q", ref)
}

const tRest = `
version: 1
name: rest-pipe
source:
  type: rest
  auth:
    type: bearer
    ref: secret:TOKEN
  connection:
    baseUrl: __BASE__
  pull:
    resource: /accounts
    pagination: offset
    pageSize: 2
schema:
  fields:
    - {name: id, type: string, key: natural}
    - {name: name, type: string}
mapping:
  target: {table: accounts}
  identity: {remote: id, local: id}
  fields:
    - {remote: id, local: id, type: string}
    - {remote: name, local: name, type: string}
`

const tCSV = `
version: 1
name: csv-pipe
source:
  type: csv
  connection:
    path: __PATH__
    hasHeader: true
    delimiter: ","
schema:
  fields:
    - {name: id, type: string, key: natural}
    - {name: name, type: string}
mapping:
  target: {table: accounts}
  identity: {remote: id, local: id}
  fields:
    - {remote: id, local: id, type: string}
    - {remote: name, local: name, type: string}
`

func TestRESTConnectorReadsAndAuthenticates(t *testing.T) {
	var gotAuth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		off := 0
		if r.URL.Query().Get("offset") != "" {
			fmt.Sscanf(r.URL.Query().Get("offset"), "%d", &off)
		}
		all := []map[string]any{
			{"id": "a", "name": "Ann"},
			{"id": "b", "name": "Bob"},
			{"id": "c", "name": "Cara"},
		}
		end := off + 2
		if end > len(all) {
			end = len(all)
		}
		page := all[off:end]
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(page)
	}))
	defer srv.Close()

	doc := strings.Replace(tRest, "__BASE__", srv.URL, 1)
	def := mustParse(t, doc)

	conn, err := NewConnector(def, fakeSecrets{"secret:TOKEN": "tok123"})
	if err != nil {
		t.Fatalf("NewConnector: %v", err)
	}
	defer conn.Close(context.Background())

	if err := conn.TestConnection(context.Background()); err != nil {
		t.Fatalf("TestConnection: %v", err)
	}
	if gotAuth != "Bearer tok123" {
		t.Fatalf("expected bearer auth, got %q", gotAuth)
	}

	ch, err := conn.Read(context.Background(), ReadRequest{PageSize: 2})
	if err != nil {
		t.Fatalf("Read: %v", err)
	}
	seen := map[string]bool{}
	for batch := range ch {
		for _, rec := range batch.Records {
			seen[toString(rec["id"])] = true
		}
	}
	if !seen["a"] || !seen["b"] || !seen["c"] {
		t.Fatalf("missing records, got %v", seen)
	}
}

func TestRESTConnectorUnauthorized(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer srv.Close()

	doc := strings.Replace(tRest, "__BASE__", srv.URL, 1)
	def := mustParse(t, doc)
	conn, err := NewConnector(def, fakeSecrets{"secret:TOKEN": "tok123"})
	if err != nil {
		t.Fatalf("NewConnector: %v", err)
	}
	defer conn.Close(context.Background())
	if err := conn.TestConnection(context.Background()); err == nil {
		t.Fatalf("expected auth failure")
	} else if app, ok := goerror.As(err); !ok || app.StatusCode != http.StatusBadGateway {
		t.Fatalf("upstream auth failure must be 502 (not a session 401), got %v", err)
	}
}

func TestCSVConnectorReads(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "data.csv")
	content := "id,name\n1,Ann\n2,Bob\n3,Cara\n"
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}

	doc := strings.Replace(tCSV, "__PATH__", path, 1)
	def := mustParse(t, doc)

	conn, err := NewConnector(def, fakeSecrets{})
	if err != nil {
		t.Fatalf("NewConnector: %v", err)
	}
	defer conn.Close(context.Background())
	if err := conn.TestConnection(context.Background()); err != nil {
		t.Fatalf("TestConnection: %v", err)
	}
	ch, err := conn.Read(context.Background(), ReadRequest{PageSize: 10})
	if err != nil {
		t.Fatalf("Read: %v", err)
	}
	seen := map[string]bool{}
	for batch := range ch {
		for _, rec := range batch.Records {
			seen[toString(rec["id"])] = true
		}
	}
	if !seen["1"] || !seen["2"] || !seen["3"] {
		t.Fatalf("csv rows missing: %v", seen)
	}
}

func TestRESTConnectorRejectsDisallowedHost(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	defer srv.Close()

	doc := strings.Replace(tRest, "__BASE__", srv.URL, 1)
	def := mustParse(t, doc)
	def.Source.Connection.AllowedHosts = []string{"api.allowed.example"}

	_, err := NewConnector(def, fakeSecrets{"secret:TOKEN": "tok123"})
	if err == nil {
		t.Fatalf("expected SSRF allowlist rejection for %q", srv.URL)
	}
}

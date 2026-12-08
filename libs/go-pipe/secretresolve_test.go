package gopipe

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestSecretRefsResolveAnywhereInDefinition(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-API-Key") != "k" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		fmt.Fprint(w, `[{"id":"1","name":"Ann"}]`)
	}))
	defer srv.Close()

	// baseUrl and header are ordinary fields, not dedicated credential refs.
	doc := secretAPIDefinition("secret:BASE_URL")
	doc = strings.Replace(doc, "header: X-API-Key", "header: secret:HEADER", 1)
	def, err := ParseDefinition([]byte(doc))
	if err != nil {
		t.Fatal(err)
	}

	eng, err := New(Options{
		DataDB: newDB(t, "data"), ControlDB: newDB(t, "control"),
		AuditSink: &captureSink{},
		Secrets: fakeSecrets{
			"secret:PIPE_SECRET_KEY": "bootstrap",
			"secret:BASE_URL":        srv.URL,
			"secret:HEADER":          "X-API-Key",
			"secret:API_KEY":         "k",
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer eng.Close()

	pipe, err := eng.Register(context.Background(), def)
	if err != nil {
		t.Fatal(err)
	}
	if err := eng.Enable(context.Background(), pipe.ID); err != nil {
		t.Fatal(err)
	}
	run, err := eng.Run(context.Background(), pipe.ID)
	if err != nil || run.Counts.Written != 1 {
		t.Fatalf("run with refs in ordinary fields: %+v %v", run, err)
	}

	// The stored definition still contains only refs, never resolved values.
	stored, err := eng.GetDefinition(context.Background(), pipe.ID)
	if err != nil {
		t.Fatal(err)
	}
	if stored.Source.Connection.BaseURL != "secret:BASE_URL" ||
		stored.Source.Auth.Header != "secret:HEADER" {
		t.Fatalf("stored definition was mutated with secrets: %+v", stored.Source)
	}
	data, _ := eng.control.getPipeModel(context.Background(), pipe.ID)
	if strings.Contains(string(data.Definition), srv.URL) {
		t.Fatal("resolved URL leaked into stored definition")
	}
}

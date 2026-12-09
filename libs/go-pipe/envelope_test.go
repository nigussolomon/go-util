package gopipe

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func envelopeDefinition(baseURL string, extra string) string {
	return fmt.Sprintf(`
version: 1
name: envelope
source:
  type: rest
  auth: {type: apikey, ref: secret:K, header: X-API-Key}
  connection: {baseUrl: %s}
  pull:
    resource: /items
    pagination: offset
    pageSize: 2
    %s
schema:
  fields:
    - {name: id, type: string, key: natural}
    - {name: name, type: string}
mapping:
  target: {table: stg_envelope}
  identity: {remote: id, local: id}
  fields:
    - {remote: id, local: id, type: string}
    - {remote: name, local: name, type: string}
`, baseURL, extra)
}

func envelopeServer(t *testing.T, body string) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-API-Key") != "k" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, body)
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestRESTEnvelopeWithRecordsPath(t *testing.T) {
	body := `{"message":"Resource Request successful successfully","data":{"items":[{"id":"1","name":"Ann"},{"id":"2","name":"Bob"}],"total":2,"page":1,"limit":2},"status":"success"}`
	srv := envelopeServer(t, body)
	eng, err := New(Options{
		DataDB: newDB(t, "data"), ControlDB: newDB(t, "control"),
		AuditSink: &captureSink{}, Secrets: fakeSecrets{"secret:PIPE_SECRET_KEY": "bootstrap", "secret:K": "k"},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer eng.Close()

	def, err := ParseDefinition([]byte(envelopeDefinition(srv.URL, "recordsPath: data.items\n    totalField: data.total")))
	if err != nil {
		t.Fatal(err)
	}
	pipe, err := eng.Register(context.Background(), def)
	if err != nil {
		t.Fatal(err)
	}
	if err := eng.Enable(context.Background(), pipe.ID); err != nil {
		t.Fatal(err)
	}
	run, err := eng.Run(context.Background(), pipe.ID)
	if err != nil || run.Counts.Written != 2 {
		t.Fatalf("envelope run: %+v %v", run, err)
	}
	var names []string
	eng.opts.DataDB.Table("stg_envelope").Order("id").Pluck("name", &names)
	if len(names) != 2 || names[0] != "Ann" {
		t.Fatalf("names=%v", names)
	}
}

func TestRESTEnvelopeRecursiveFallback(t *testing.T) {
	body := `{"data":{"items":[{"id":"1","name":"Ann"}],"total":1},"status":"success"}`
	srv := envelopeServer(t, body)
	eng, err := New(Options{
		DataDB: newDB(t, "data"), ControlDB: newDB(t, "control"),
		AuditSink: &captureSink{}, Secrets: fakeSecrets{"secret:PIPE_SECRET_KEY": "bootstrap", "secret:K": "k"},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer eng.Close()
	def, err := ParseDefinition([]byte(envelopeDefinition(srv.URL, "")))
	if err != nil {
		t.Fatal(err)
	}
	pipe, _ := eng.Register(context.Background(), def)
	_ = eng.Enable(context.Background(), pipe.ID)
	run, err := eng.Run(context.Background(), pipe.ID)
	if err != nil || run.Counts.Written != 1 {
		t.Fatalf("recursive envelope run: %+v %v", run, err)
	}
}

func TestMalformedEnvelopeFailsRun(t *testing.T) {
	body := `{"data":"not-an-array","status":"success"}`
	srv := envelopeServer(t, body)
	sink := &captureSink{}
	eng, err := New(Options{
		DataDB: newDB(t, "data"), ControlDB: newDB(t, "control"),
		AuditSink: sink, Secrets: fakeSecrets{"secret:PIPE_SECRET_KEY": "bootstrap", "secret:K": "k"},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer eng.Close()
	def, err := ParseDefinition([]byte(envelopeDefinition(srv.URL, "")))
	if err != nil {
		t.Fatal(err)
	}
	pipe, _ := eng.Register(context.Background(), def)
	_ = eng.Enable(context.Background(), pipe.ID)
	if _, err := eng.Run(context.Background(), pipe.ID); err == nil {
		t.Fatal("malformed envelope must fail the run, not silently succeed")
	}
	rm, err := eng.GetRun(context.Background(), mustRunIDForPipe(t, eng, pipe.ID))
	if err != nil {
		t.Fatal(err)
	}
	if rm.Status != "failed" {
		t.Fatalf("status=%q, want failed", rm.Status)
	}
	if rm.Error == "" {
		t.Fatal("run error was not persisted")
	}
	if _, ok := sink.find("pipe.run.failed"); !ok {
		t.Fatal("failure was not audited")
	}
	// No plaintext envelope content in audit.
	if data, _ := json.Marshal(sink.records()); strings.Contains(string(data), "not-an-array") {
		t.Fatal("audit leaked source content")
	}
}

func mustRunIDForPipe(t *testing.T, eng *Engine, pipeID string) string {
	t.Helper()
	var runs []runModel
	eng.opts.ControlDB.Where("pipe_id = ?", pipeID).Find(&runs)
	if len(runs) == 0 {
		t.Fatal("no run record")
	}
	return runs[0].ID
}

package gopipe

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	goerror "github.com/nigussolomon/go-util/libs/go-error"
)

// --- cursor pagination -------------------------------------------------------

const tCursorREST = `
version: 1
name: cursor-pipe
source:
  type: rest
  auth: {type: bearer, ref: secret:TOKEN}
  connection: {baseUrl: __BASE__}
  pull:
    resource: /items
    pagination: cursor
    pageSize: 2
schema:
  fields:
    - {name: id, type: string, key: natural}
mapping:
  target: {table: items}
  identity: {remote: id, local: id}
  fields:
    - {remote: id, local: id, type: string}
`

func TestCursorPaginationFollowsNextCursor(t *testing.T) {
	var calls int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if calls == 1 {
			if r.URL.Query().Get("cursor") != "" {
				t.Errorf("first request must not send a cursor")
			}
			fmt.Fprint(w, `{"data":[{"id":"1"},{"id":"2"}],"next_cursor":"c2"}`)
			return
		}
		if r.URL.Query().Get("cursor") != "c2" {
			t.Errorf("second request cursor = %q, want c2", r.URL.Query().Get("cursor"))
		}
		fmt.Fprint(w, `{"data":[{"id":"3"}],"next_cursor":""}`)
	}))
	defer srv.Close()

	def := mustParse(t, strings.Replace(tCursorREST, "__BASE__", srv.URL, 1))
	conn, err := NewConnector(def, fakeSecrets{"secret:TOKEN": "t"})
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(context.Background())

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	ch, err := conn.Read(ctx, ReadRequest{PageSize: 2})
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for batch := range ch {
		for _, rec := range batch.Records {
			seen[toString(rec["id"])] = true
		}
	}
	if ctx.Err() != nil {
		t.Fatal("cursor pagination did not terminate (infinite loop)")
	}
	if !seen["1"] || !seen["2"] || !seen["3"] {
		t.Fatalf("expected all three records, got %v", seen)
	}
	if calls != 2 {
		t.Fatalf("expected 2 requests, got %d", calls)
	}
}

func TestCursorPaginationTerminatesOnNoProgress(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Echo a constant cursor token: without the no-progress guard this loops forever.
		w.Header().Set("X-Next-Cursor", "same")
		fmt.Fprint(w, `[{"id":"1"},{"id":"2"}]`)
	}))
	defer srv.Close()

	def := mustParse(t, strings.Replace(tCursorREST, "__BASE__", srv.URL, 1))
	conn, _ := NewConnector(def, fakeSecrets{"secret:TOKEN": "t"})
	defer conn.Close(context.Background())

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	ch, _ := conn.Read(ctx, ReadRequest{PageSize: 2})
	n := 0
	for batch := range ch {
		n += len(batch.Records)
	}
	if ctx.Err() != nil {
		t.Fatal("no-progress cursor did not terminate")
	}
	if n != 2 {
		t.Fatalf("expected a single page of 2 records, got %d", n)
	}
}

// --- decimal precision -------------------------------------------------------

func TestDecimalKeeps18DigitPrecision(t *testing.T) {
	// 2^53+1 cannot be represented exactly by float64; the decimal type must keep it.
	got, err := coerceValue("9007199254740993.00", Field{Type: "decimal", Scale: 2})
	if err != nil {
		t.Fatal(err)
	}
	if got != "9007199254740993.00" {
		t.Fatalf("precision lost: got %q", got)
	}
}

func TestDecimalRoundingIsExact(t *testing.T) {
	got, err := coerceValue("99999999999999999999.999", Field{Type: "decimal", Scale: 2})
	if err != nil {
		t.Fatal(err)
	}
	if got != "100000000000000000000.00" {
		t.Fatalf("rounding carry lost: got %q", got)
	}
}

// --- encrypted column DDL ----------------------------------------------------

func TestEncryptedNumericColumnIsText(t *testing.T) {
	def := mustParse(t, `
version: 1
name: x
source: {type: rest, auth: {type: bearer, ref: secret:T}, connection: {baseUrl: https://x}, pull: {resource: /a}}
schema:
  fields:
    - {name: id, type: string, key: natural}
    - {name: amount, type: decimal, scale: 2}
mapping:
  target: {table: t}
  identity: {remote: id, local: id}
  fields:
    - {remote: id, local: id, type: string}
    - {remote: amount, local: amount, type: integer}
policy:
  encryption: {fields: [amount]}
`)
	ddl := landingTableDDL(def)
	if !strings.Contains(ddl, `"amount" TEXT`) {
		t.Fatalf("encrypted integer column must be TEXT, got DDL:\n%s", ddl)
	}
}

// --- admin audit + failed-run error + 404 -----------------------------------

func TestAdminMutationsAreAudited(t *testing.T) {
	csv := writeCSV(t, "id,name\n1,Ann\n")
	def, _ := ParseDefinition([]byte(strings.Replace(tEngineCSV, "__PATH__", csv, 1)))
	sink := &captureSink{}
	eng, err := New(Options{DataDB: newDB(t, "data"), ControlDB: newDB(t, "control"), AuditSink: sink, Secrets: fakeSecrets{}})
	if err != nil {
		t.Fatal(err)
	}

	info, err := eng.Register(context.Background(), def)
	if err != nil {
		t.Fatal(err)
	}
	if err := eng.Enable(context.Background(), info.ID); err != nil {
		t.Fatal(err)
	}
	if err := eng.Disable(context.Background(), info.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := eng.Register(context.Background(), def); err != nil {
		t.Fatal(err)
	}
	_ = eng.Close()

	for _, action := range []string{"pipe.created", "pipe.enabled", "pipe.disabled", "pipe.updated"} {
		if _, ok := sink.find(action); !ok {
			t.Fatalf("missing audit action %q", action)
		}
	}
}

func TestFailedRunPersistsError(t *testing.T) {
	// Closed server -> TestConnection fails -> run is failed with an error detail.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	doc := strings.Replace(tRest, "__BASE__", srv.URL, 1)
	srv.Close()

	def, _ := ParseDefinition([]byte(doc))
	eng, err := New(Options{DataDB: newDB(t, "data"), ControlDB: newDB(t, "control"), AuditSink: &captureSink{}, Secrets: fakeSecrets{"secret:TOKEN": "t"}})
	if err != nil {
		t.Fatal(err)
	}
	defer eng.Close()
	info, _ := eng.Register(context.Background(), def)
	_ = eng.Enable(context.Background(), info.ID)

	if _, err := eng.Run(context.Background(), info.ID); err == nil {
		t.Fatal("expected run to fail")
	}
	run, err := eng.GetRun(context.Background(), mustLastRunID(t, eng, info.ID))
	if err != nil {
		t.Fatal(err)
	}
	if run.Status != "failed" {
		t.Fatalf("status = %q", run.Status)
	}
	if run.Error == "" {
		t.Fatal("failed run did not persist its error")
	}
}

func mustLastRunID(t *testing.T, eng *Engine, pipeID string) string {
	t.Helper()
	var runs []runModel
	if err := eng.control.db.Where("pipe_id = ?", pipeID).Find(&runs).Error; err != nil {
		t.Fatal(err)
	}
	if len(runs) == 0 {
		t.Fatal("no run record")
	}
	return runs[0].ID
}

func TestEnableMissingPipeIsNotFound(t *testing.T) {
	eng, err := New(Options{DataDB: newDB(t, "data"), ControlDB: newDB(t, "control"), AuditSink: &captureSink{}, Secrets: fakeSecrets{}})
	if err != nil {
		t.Fatal(err)
	}
	defer eng.Close()
	err = eng.Enable(context.Background(), "does-not-exist")
	if err == nil {
		t.Fatal("expected an error for a missing pipe")
	}
	if app, ok := goerror.As(err); !ok || app.StatusCode != http.StatusNotFound {
		t.Fatalf("expected 404, got %v", err)
	}
}

// --- second-round review fixes ----------------------------------------------

func TestHashIdentifiersDefaultsOn(t *testing.T) {
	// Unset must mean ON; explicit false is the only way to disable hashing.
	if !(AuditPolicy{}).ShouldHashIdentifiers() {
		t.Fatal("unset hashIdentifiers must default to ON")
	}
	no := false
	if (AuditPolicy{HashIdentifiers: &no}).ShouldHashIdentifiers() {
		t.Fatal("explicit false must disable hashing")
	}

	// A definition that omits the field must still hash the audit identifier.
	def, err := ParseDefinition([]byte(`
version: 1
name: no-hash-field
source: {type: rest, auth: {type: bearer, ref: secret:T}, connection: {baseUrl: https://x}, pull: {resource: /a}}
schema:
  fields:
    - {name: id, type: string, key: natural}
mapping:
  target: {table: t}
  identity: {remote: id, local: id}
  fields:
    - {remote: id, local: id, type: string}
policy:
  audit: {}
`))
	if err != nil {
		t.Fatal(err)
	}
	sink := &captureSink{}
	eng, err := New(Options{DataDB: newDB(t, "data"), ControlDB: newDB(t, "control"), AuditSink: sink, Secrets: fakeSecrets{}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := eng.Register(context.Background(), def); err != nil {
		t.Fatal(err)
	}
	_ = eng.Close()
	rec, ok := sink.find("pipe.created")
	if !ok {
		t.Fatal("missing pipe.created audit")
	}
	if len(rec.EntityID) != 64 {
		t.Fatalf("identifier should be hashed (64 hex), got %q len=%d", rec.EntityID, len(rec.EntityID))
	}
}

func TestVersionStampingMonotonic(t *testing.T) {
	csv := writeCSV(t, "id,name\n1,Ann\n")
	def, _ := ParseDefinition([]byte(strings.Replace(tEngineCSV, "__PATH__", csv, 1)))
	eng, err := New(Options{DataDB: newDB(t, "data"), ControlDB: newDB(t, "control"), AuditSink: &captureSink{}, Secrets: fakeSecrets{}})
	if err != nil {
		t.Fatal(err)
	}
	defer eng.Close()

	want := []int{1, 2, 3}
	for i, v := range want {
		pipe, err := eng.Register(context.Background(), def)
		if err != nil {
			t.Fatal(err)
		}
		if pipe.Version != v {
			t.Fatalf("registration %d: version=%d want=%d", i+1, pipe.Version, v)
		}
	}
}

func TestDecodePageNullDataIsEmpty(t *testing.T) {
	page, err := decodePage(
		strings.NewReader(`{"data": null, "next_cursor": null}`),
		http.Header{},
		PullConfig{Pagination: PaginationCursor},
	)
	if err != nil {
		t.Fatalf("null data should be an empty page, got: %v", err)
	}
	records, cursor := page.Records, page.Cursor
	if len(records) != 0 || cursor != "" {
		t.Fatalf("records=%v cursor=%q", records, cursor)
	}
}

func TestOffsetPaginationPageCap(t *testing.T) {
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		// Always a full page with a fresh record, ignoring the offset entirely.
		fmt.Fprintf(w, `[{"id":"%d"},{"id":"%d"}]`, calls*2-1, calls*2)
	}))
	defer srv.Close()

	def := mustParse(t, strings.Replace(tRest, "__BASE__", srv.URL, 1))
	conn, _ := NewConnector(def, fakeSecrets{"secret:TOKEN": "t"})
	defer conn.Close(context.Background())

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	ch, _ := conn.Read(ctx, ReadRequest{PageSize: 2})
	n := 0
	for batch := range ch {
		n += len(batch.Records)
	}
	if ctx.Err() != nil {
		t.Fatal("page cap did not terminate")
	}
	if calls != maxPages {
		t.Fatalf("expected %d requests, got %d", maxPages, calls)
	}
	if n != maxPages*2 {
		t.Fatalf("expected %d records, got %d", maxPages*2, n)
	}
}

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

	"github.com/gin-gonic/gin"
	goerror "github.com/nigussolomon/go-util/libs/go-error"
)

func csvWith(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "data.csv")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func pipelineEngine(t *testing.T) *Engine {
	t.Helper()
	eng, err := New(Options{
		DataDB: newDB(t, "data"), ControlDB: newDB(t, "control"),
		AuditSink: &captureSink{}, Secrets: fakeSecrets{"secret:PIPE_SECRET_KEY": "bootstrap"},
		Controller: &ControllerOptions{Path: "pipes"},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = eng.Close() })
	return eng
}

func registerEnableRun(t *testing.T, eng *Engine, yaml string) Run {
	t.Helper()
	def, err := ParseDefinition([]byte(yaml))
	if err != nil {
		if app, ok := goerror.As(err); ok {
			t.Fatalf("parse: %v params=%v", app.Key, app.Params)
		}
		t.Fatalf("parse: %v", err)
	}
	pipe, err := eng.Register(context.Background(), def)
	if err != nil {
		t.Fatalf("register: %v", err)
	}
	if err := eng.Enable(context.Background(), pipe.ID); err != nil {
		t.Fatal(err)
	}
	run, err := eng.Run(context.Background(), pipe.ID)
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	return run
}

func TestNToOneMapping(t *testing.T) {
	path := csvWith(t, "first_name,last_name,balance\nAlice,Smith,\"12.50\"\nBob,Jones,\"5.00\"\n")
	doc := fmt.Sprintf(`
version: 1
name: n-to-one
source:
  type: csv
  connection: {path: %s, hasHeader: true, delimiter: ","}
schema:
  fields:
    - {name: first_name, type: string, key: natural}
    - {name: last_name, type: string}
    - {name: balance, type: decimal, scale: 2}
mapping:
  target: {table: stg_people}
  identity: {remote: first_name, local: person_key}
  fields:
    - {remote: [first_name, last_name], local: full_name, type: string, transform: "concat(\" \")"}
    - {remote: first_name, local: person_key, type: string}
    - {remote: balance, local: cents, type: integer, transform: multiply(100)}
`, path)
	eng := pipelineEngine(t)
	run := registerEnableRun(t, eng, doc)
	if run.Counts.Written != 2 {
		t.Fatalf("counts=%+v", run.Counts)
	}
	var rows []struct {
		FullName string `gorm:"column:full_name"`
		Cents    int64  `gorm:"column:cents"`
	}
	eng.opts.DataDB.Table("stg_people").Order("full_name").Find(&rows)
	if len(rows) != 2 || rows[0].FullName != "Alice Smith" || rows[0].Cents != 1250 {
		t.Fatalf("rows=%+v", rows)
	}
}

func TestPipelineAnonymizeFilterDerive(t *testing.T) {
	path := csvWith(t, "id,first_name,last_name,status\n1,Alice,Smith,active\n2,Bob,Jones,deleted\n")
	doc := fmt.Sprintf(`
version: 1
name: anon-pipeline
source:
  type: csv
  connection: {path: %s, hasHeader: true, delimiter: ","}
schema:
  fields:
    - {name: id, type: string, key: natural}
    - {name: first_name, type: string}
    - {name: last_name, type: string}
    - {name: status, type: string}
pipeline:
  stages:
    - type: filter
      where: status != "deleted"
    - type: anonymize
      fields:
        - {name: first_name, strategy: hash, keyRef: secret:SALT}
    - type: derive
      name: label
      expression: concat(first_name, "-", status)
mapping:
  target: {table: stg_anon}
  identity: {remote: id, local: id}
  fields:
    - {remote: id, local: id, type: string}
    - {remote: first_name, local: hashed, type: string}
    - {remote: label, local: label, type: string}
`, path)
	eng := pipelineEngine(t)
	eng.opts.Secrets = fakeSecrets{"secret:PIPE_SECRET_KEY": "bootstrap", "secret:SALT": "pepper"}
	run := registerEnableRun(t, eng, doc)
	if run.Counts.Written != 1 {
		t.Fatalf("filter should drop one row: %+v", run.Counts)
	}
	var row struct {
		ID     string `gorm:"column:id"`
		Hashed string `gorm:"column:hashed"`
		Label  string `gorm:"column:label"`
	}
	eng.opts.DataDB.Table("stg_anon").First(&row)
	if row.ID != "1" || len(row.Hashed) != 64 || !strings.HasSuffix(row.Label, "-active") {
		t.Fatalf("row=%+v", row)
	}
}

func TestPipelineGroupAggregate(t *testing.T) {
	path := csvWith(t, "id,status,balance\n1,active,\"12.50\"\n2,active,\"5.00\"\n3,closed,\"3.00\"\n")
	doc := fmt.Sprintf(`
version: 1
name: grouped
source:
  type: csv
  connection: {path: %s, hasHeader: true, delimiter: ","}
schema:
  fields:
    - {name: id, type: string, key: natural}
    - {name: status, type: string}
    - {name: balance, type: decimal, scale: 2}
pipeline:
  stages:
    - type: group
      by: [status]
      aggregates:
        - {name: total, op: sum, field: balance}
        - {name: n, op: count}
mapping:
  target: {table: stg_grouped}
  fields:
    - {remote: status, local: status, type: string}
    - {remote: total, local: total, type: float}
    - {remote: n, local: n, type: integer}
`, path)
	eng := pipelineEngine(t)
	run := registerEnableRun(t, eng, doc)
	if run.Counts.Written != 2 {
		t.Fatalf("expected 2 groups: %+v", run.Counts)
	}
	var rows []struct {
		Status string  `gorm:"column:status"`
		Total  float64 `gorm:"column:total"`
		N      int64   `gorm:"column:n"`
	}
	eng.opts.DataDB.Table("stg_grouped").Order("status").Find(&rows)
	if len(rows) != 2 || rows[0].Status != "active" || rows[0].Total != 17.5 || rows[0].N != 2 {
		t.Fatalf("rows=%+v", rows)
	}
	// Idempotent re-run: still 2 rows.
	again := registerEnableRun(t, eng, doc)
	if again.Counts.Written != 2 {
		t.Fatalf("re-run changed grouped rows: %+v", again.Counts)
	}
}

func TestExpressionEvaluator(t *testing.T) {
	row := map[string]any{"a": 12.0, "b": 5.0, "name": "Ann"}
	tests := []struct {
		expr string
		want any
	}{
		{`a + b`, 17.0},
		{`a - b`, 7.0},
		{`a * b`, 60.0},
		{`a > b`, true},
		{`b > a`, false},
		{`name == "Ann"`, true},
		{`a > b and name == "Ann"`, true},
		{`concat(upper(name), "-", "X")`, "ANN-X"},
		{`if(a > b, "yes", "no")`, "yes"},
	}
	known := map[string]bool{"a": true, "b": true, "name": true}
	for _, tc := range tests {
		got, err := evalExpression(tc.expr, row, known)
		if err != nil {
			t.Errorf("%s: %v", tc.expr, err)
			continue
		}
		if fmt.Sprint(got) != fmt.Sprint(tc.want) {
			t.Errorf("%s = %v, want %v", tc.expr, got, tc.want)
		}
	}
	if err := validateExpression(`unknown > 1`, known); err == nil {
		t.Fatal("unknown field should fail validation")
	}
}

func TestPipelineValidation(t *testing.T) {
	base := fmt.Sprintf(`
version: 1
name: bad-stage
source: {type: csv, connection: {path: %s, hasHeader: true}}
schema:
  fields: [{name: id, type: string, key: natural}]
mapping:
  target: {table: t}
  identity: {remote: id, local: id}
  fields: [{remote: id, local: id, type: string}]
`, csvWith(t, "id\n1\n"))
	if _, err := ParseDefinition([]byte(strings.Replace(base, "source:", "pipeline:\n  stages: [{type: bogus}]\nsource:", 1))); err == nil {
		t.Fatal("unknown stage should be rejected")
	}
	if _, err := ParseDefinition([]byte(strings.Replace(base, "source:", "pipeline:\n  stages: [{type: filter, where: missing != 1}]\nsource:", 1))); err == nil {
		t.Fatal("unknown field in expression should be rejected")
	}
}

func TestPipelineHTTP(t *testing.T) {
	gin.SetMode(gin.TestMode)
	eng := pipelineEngine(t)
	router := gin.New()
	eng.RegisterRoutes(router.Group("/"), RouteOptions{})
	w := httptest.NewRecorder()
	req, _ := http.NewRequest(http.MethodGet, "/data/tables", nil)
	router.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("data routes: %d", w.Code)
	}
	b, _ := json.Marshal(map[string]any{"ok": true})
	_ = b
}

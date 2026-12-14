package gopipe

import (
	"context"
	"testing"
	"time"

	goerror "github.com/nigussolomon/go-util/libs/go-error"
)

func TestRunWithTriggerReturnsExistingCompletedRun(t *testing.T) {
	path := csvWith(t, "id,name\n1,Alice\n")
	eng := pipelineEngine(t)
	def, err := ParseDefinition([]byte(`
version: 1
name: trigger-dedup
source:
  type: csv
  connection: {path: ` + path + `, hasHeader: true, delimiter: ","}
schema:
  fields:
    - {name: id, type: string, key: natural}
    - {name: name, type: string}
mapping:
  target: {table: trigger_dedup}
  identity: {remote: id, local: id}
  fields:
    - {remote: id, local: id, type: string}
    - {remote: name, local: name, type: string}
`))
	if err != nil {
		if app, ok := goerror.As(err); ok {
			t.Fatalf("parse: %v params=%v", app.Key, app.Params)
		}
		t.Fatal(err)
	}
	pipe, err := eng.Register(context.Background(), def)
	if err != nil {
		t.Fatal(err)
	}
	if err := eng.Enable(context.Background(), pipe.ID); err != nil {
		t.Fatal(err)
	}

	first, err := eng.RunWithTrigger(context.Background(), pipe.ID, "trigger-1")
	if err != nil {
		t.Fatal(err)
	}
	second, err := eng.RunWithTrigger(context.Background(), pipe.ID, "trigger-1")
	if err != nil {
		t.Fatal(err)
	}
	if first.ID != second.ID || first.Status != "succeeded" {
		t.Fatalf("first = %+v, second = %+v", first, second)
	}
	runs, err := eng.ListRuns(context.Background(), pipe.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(runs) != 1 {
		t.Fatalf("runs = %d, want 1", len(runs))
	}
}

func TestRunLeaseCanBeReclaimed(t *testing.T) {
	db := newDB(t, "control")
	store := newControlStore(db)
	if err := store.autoMigrate(context.Background()); err != nil {
		t.Fatal(err)
	}
	first, execute, err := store.reserveRun(context.Background(), "pipe-1", "trigger-1")
	if err != nil || !execute {
		t.Fatalf("first reserve = %+v, %v, execute=%v", first, err, execute)
	}
	second, execute, err := store.reserveRun(context.Background(), "pipe-1", "trigger-1")
	if err != nil || execute || second.ID != first.ID {
		t.Fatalf("active duplicate = %+v, %v, execute=%v", second, err, execute)
	}
	expired := time.Now().UTC().Add(-time.Minute)
	if err := db.Model(&runModel{}).Where("id = ?", first.ID).
		Updates(map[string]any{"lease_expires_at": expired}).Error; err != nil {
		t.Fatal(err)
	}
	third, execute, err := store.reserveRun(context.Background(), "pipe-1", "trigger-1")
	if err != nil || !execute || third.ID != first.ID || third.Attempt != 2 {
		t.Fatalf("reclaim = %+v, %v, execute=%v", third, err, execute)
	}
}

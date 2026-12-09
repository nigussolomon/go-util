package gopipe

import (
	"encoding/json"
	"testing"

	"gopkg.in/yaml.v3"
)

func TestFieldRefEmptyStringIsUnset(t *testing.T) {
	var ref FieldRef
	if err := json.Unmarshal([]byte(`""`), &ref); err != nil {
		t.Fatal(err)
	}
	if len(ref) != 0 {
		t.Fatalf("empty JSON string should be unset, got %#v", ref)
	}
	if err := yaml.Unmarshal([]byte(`""`), &ref); err != nil {
		t.Fatal(err)
	}
	if len(ref) != 0 {
		t.Fatalf("empty YAML string should be unset, got %#v", ref)
	}
}

func TestGroupedPipeEmptyIdentityDerivesKeys(t *testing.T) {
	def, err := ParseDefinition([]byte(`
version: 1
name: grouped-empty-identity
source: {type: csv, connection: {path: /tmp/x.csv, hasHeader: true}}
schema:
  fields:
    - {name: id, type: string, key: natural}
    - {name: dept, type: string}
    - {name: amount, type: decimal, scale: 2}
pipeline:
  stages:
    - type: group
      by: [dept]
      aggregates:
        - {name: total, op: sum, field: amount}
mapping:
  target: {table: stg}
  identity: {remote: "", local: ""}
  fields:
    - {remote: dept, local: dept, type: string}
    - {remote: total, local: total, type: float}
`))
	if err != nil {
		t.Fatal(err)
	}
	remote, local := identityColumns(def)
	if len(remote) != 1 || remote[0] != "dept" || len(local) != 1 || local[0] != "dept" {
		t.Fatalf("derived identity remote=%v local=%v", remote, local)
	}
	// Round-tripping through JSON must keep the identity unset.
	data, _ := json.Marshal(def)
	var copyDef PipeDefinition
	if err := json.Unmarshal(data, &copyDef); err != nil {
		t.Fatal(err)
	}
	remote, local = identityColumns(copyDef)
	if len(remote) != 1 || remote[0] != "dept" || len(local) != 1 || local[0] != "dept" {
		t.Fatalf("identity after JSON round-trip remote=%v local=%v", remote, local)
	}
}

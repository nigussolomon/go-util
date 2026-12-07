package gopipe

import "testing"

func TestTransformParse(t *testing.T) {
	cases := []struct {
		spec  string
		name  string
		nargs int
		err   bool
	}{
		{"trim", "trim", 0, false},
		{"upper", "upper", 0, false},
		{"default(0)", "default", 1, false},
		{"enum-map(a:b,c:d)", "enum-map", 2, false},
		{"multiply(100)", "multiply", 1, false},
		{"bogus", "", 0, true},
		{"bogus(1)", "", 0, true},
		{"default(", "", 0, true},
	}
	for _, c := range cases {
		name, args, err := parseTransform(c.spec)
		if c.err {
			if err == nil {
				t.Fatalf("spec %q expected error", c.spec)
			}
			continue
		}
		if err != nil {
			t.Fatalf("spec %q unexpected err: %v", c.spec, err)
		}
		if name != c.name || len(args) != c.nargs {
			t.Fatalf("spec %q: got name=%q args=%d", c.spec, name, len(args))
		}
	}
}

func TestTransformTrimUpperLower(t *testing.T) {
	if v, _ := applyTransform("  Hi  ", "trim", nil); v != "Hi" {
		t.Fatalf("trim: %v", v)
	}
	if v, _ := applyTransform("hi", "upper", nil); v != "HI" {
		t.Fatalf("upper: %v", v)
	}
	if v, _ := applyTransform("HI", "lower", nil); v != "hi" {
		t.Fatalf("lower: %v", v)
	}
}

func TestTransformDefault(t *testing.T) {
	if v, _ := applyTransform(nil, "default(0)", nil); v != "0" {
		t.Fatalf("default nil: %v", v)
	}
	if v, _ := applyTransform("x", "default(0)", nil); v != "x" {
		t.Fatalf("default non-nil: %v", v)
	}
}

func TestTransformEnumMap(t *testing.T) {
	v, err := applyTransform("a", "enum-map(a:b,c:d)", nil)
	if err != nil || v != "b" {
		t.Fatalf("enum-map: got %v err %v", v, err)
	}
	// unmapped passes through
	v, _ = applyTransform("z", "enum-map(a:b,c:d)", nil)
	if v != "z" {
		t.Fatalf("enum-map passthrough: %v", v)
	}
}

func TestTransformMultiply(t *testing.T) {
	v, err := applyTransform(int64(5), "multiply(10)", nil)
	if err != nil || v != "50" {
		t.Fatalf("multiply int: got %v (%T) err %v", v, v, err)
	}
}

func TestTransformHash(t *testing.T) {
	v, err := applyTransform("secret-id", "hash", nil)
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	s, ok := v.(string)
	if !ok || len(s) != 64 {
		t.Fatalf("hash: got %v (%T)", v, v)
	}
}

func TestStrictUnknownRejection(t *testing.T) {
	def := mustParse(t, `
version: 1
name: x
source:
  type: rest
  auth: {type: bearer, ref: secret:T}
  connection: {baseUrl: https://x}
  pull: {resource: /a}
schema:
  fields:
    - {name: id, type: string, key: natural}
    - {name: name, type: string}
mapping:
  target: {table: t}
  identity: {remote: id, local: id}
  strictUnknownFields: true
  fields:
    - {remote: id, local: id, type: string}
    - {remote: name, local: name, type: string}
`)
	if _, _, err := mapRecord(def, RawRecord{"id": "1", "name": "n", "extra": "x"}); err == nil {
		t.Fatalf("expected strict-unknown rejection")
	}
	// without strict, extra is ignored
	def.Mapping.StrictUnknownFields = false
	if _, _, err := mapRecord(def, RawRecord{"id": "1", "name": "n", "extra": "x"}); err != nil {
		t.Fatalf("non-strict should ignore extra: %v", err)
	}
}

func TestMapRecordCoercesAndPrices(t *testing.T) {
	def := mustParse(t, `
version: 1
name: x
source:
  type: rest
  auth: {type: bearer, ref: secret:T}
  connection: {baseUrl: https://x}
  pull: {resource: /a}
schema:
  fields:
    - {name: id, type: string, key: natural}
    - {name: amt, type: decimal, scale: 2}
mapping:
  target: {table: t}
  identity: {remote: id, local: id}
  fields:
    - {remote: id, local: id, type: string}
    - {remote: amt, local: amount, type: decimal}
`)
	row, id, err := mapRecord(def, RawRecord{"id": "acct-1", "amt": "12.5"})
	if err != nil {
		t.Fatalf("mapRecord err: %v", err)
	}
	if id != "acct-1" {
		t.Fatalf("identity: %v", id)
	}
	if row["amount"] != "12.50" {
		t.Fatalf("amount scaled: %v", row["amount"])
	}
}

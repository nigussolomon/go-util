package gopipe

import (
	"testing"
	"time"
)

func TestCoerceString(t *testing.T) {
	got, err := coerceValue("abc", Field{Type: "string"})
	if err != nil || got != "abc" {
		t.Fatalf("string: got %v err %v", got, err)
	}
	// JSON numbers arrive as float64; strings must render without a decimal part.
	got, _ = coerceValue(float64(42), Field{Type: "string"})
	if got != "42" {
		t.Fatalf("string from float: got %v", got)
	}
}

func TestCoerceInteger(t *testing.T) {
	got, err := coerceValue("123", Field{Type: "integer"})
	if err != nil || got != int64(123) {
		t.Fatalf("integer: got %v (%T) err %v", got, got, err)
	}
	if _, err := coerceValue("12.5", Field{Type: "integer"}); err == nil {
		t.Fatalf("expected integer rejection of 12.5")
	}
}

func TestCoerceDecimalKeepsPrecision(t *testing.T) {
	// money must never be a float; it stays a canonical scaled string.
	got, err := coerceValue("1234.567", Field{Type: "decimal", Scale: 3})
	if err != nil {
		t.Fatalf("decimal err: %v", err)
	}
	s, ok := got.(string)
	if !ok {
		t.Fatalf("decimal must be string, got %T", got)
	}
	if s != "1234.567" {
		t.Fatalf("decimal precision lost: got %q", s)
	}
}

func TestCoerceDecimalFromFloatScales(t *testing.T) {
	got, err := coerceValue(float64(10.005), Field{Type: "decimal", Scale: 2})
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	if got != "10.00" && got != "10.01" {
		// rounding to 2 dp; either is acceptable, just must be scaled exactly
		t.Fatalf("unexpected scaled decimal: %v", got)
	}
}

func TestCoerceFloat(t *testing.T) {
	got, err := coerceValue("3.14", Field{Type: "float"})
	if err != nil || got != float64(3.14) {
		t.Fatalf("float: got %v err %v", got, err)
	}
}

func TestCoerceBoolean(t *testing.T) {
	for _, in := range []any{true, "true", "1", "yes", 1} {
		got, err := coerceValue(in, Field{Type: "boolean"})
		if err != nil || got != true {
			t.Fatalf("boolean true from %v: got %v err %v", in, got, err)
		}
	}
	got, _ := coerceValue("false", Field{Type: "boolean"})
	if got != false {
		t.Fatalf("boolean false: got %v", got)
	}
}

func TestCoerceDate(t *testing.T) {
	got, err := coerceValue("2026-01-15", Field{Type: "date"})
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	ts, ok := got.(time.Time)
	if !ok {
		t.Fatalf("date must be time.Time, got %T", got)
	}
	if ts.Year() != 2026 || ts.Month() != time.January || ts.Day() != 15 {
		t.Fatalf("date parse: %v", ts)
	}
}

func TestCoerceDatetime(t *testing.T) {
	got, err := coerceValue("2026-01-15T10:30:00Z", Field{Type: "datetime"})
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	if _, ok := got.(time.Time); !ok {
		t.Fatalf("datetime must be time.Time, got %T", got)
	}
}

func TestCoerceEnum(t *testing.T) {
	f := Field{Type: "enum", Values: []string{"A", "B"}}
	if _, err := coerceValue("A", f); err != nil {
		t.Fatalf("enum A err: %v", err)
	}
	if _, err := coerceValue("C", f); err == nil {
		t.Fatalf("expected enum rejection of C")
	}
}

func TestCoerceUUID(t *testing.T) {
	got, err := coerceValue("abc-123", Field{Type: "uuid"})
	if err != nil || got != "abc-123" {
		t.Fatalf("uuid: got %v err %v", got, err)
	}
}

func TestCoerceBinaryPassesThrough(t *testing.T) {
	got, err := coerceValue("aGVsbG8=", Field{Type: "binary"})
	if err != nil || got != "aGVsbG8=" {
		t.Fatalf("binary: got %v err %v", got, err)
	}
}

package example

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/nigussolomon/go-util/libs/go-pipe"
)

// TestExampleTemplateValid keeps the shipped template honest: it must always parse
// and pass strict validation.
func TestExampleTemplateValid(t *testing.T) {
	path := filepath.Join("pipe.example.yaml")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read example: %v", err)
	}
	def, err := gopipe.ParseDefinition(raw)
	if err != nil {
		t.Fatalf("example must validate: %v", err)
	}
	if def.Version != 1 {
		t.Fatalf("version: %d", def.Version)
	}
	if def.Name != "external-accounts" {
		t.Fatalf("name: %q", def.Name)
	}
	if def.Source.Type != gopipe.SourceREST {
		t.Fatalf("source type: %q", def.Source.Type)
	}
	// the schema must declare exactly one natural key
	natural := 0
	for _, f := range def.Schema.Fields {
		if f.Key == "natural" {
			natural++
		}
	}
	if natural != 1 {
		t.Fatalf("expected exactly one natural key, got %d", natural)
	}
	if !def.Policy.Audit.ShouldHashIdentifiers() {
		t.Fatalf("hashIdentifiers should default on")
	}
	if len(def.Policy.Encryption.Fields) == 0 {
		t.Fatalf("example should demonstrate field encryption")
	}
}

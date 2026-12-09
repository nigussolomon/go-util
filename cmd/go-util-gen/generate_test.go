package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func fullProject() Project {
	return Project{
		Name:         "acme-api",
		Module:       "github.com/acme/acme-api",
		Title:        "Acme API",
		LibsVersion:  "v0.1.0",
		LocalLibsDir: "../libs",
		DB:           "postgres",
		Feature:      Feature{Auth: true, CRUD: true, Files: true, Pipes: true, Swagger: true},
	}
}

func contains(files []string, want string) bool {
	for _, f := range files {
		if f == want {
			return true
		}
	}
	return false
}

func TestGenerateMinimal(t *testing.T) {
	p := fullProject()
	p.Feature = Feature{Auth: true}
	dir := t.TempDir()
	files, err := Generate(p, dir, false, false)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"main.go", "go.mod", "skill.md", "AGENTS.md", ".env.example", "README.md",
		"internal/app/app.go", "internal/app/registry.go", "internal/routes/deps.go",
	} {
		if !contains(files, want) {
			t.Errorf("missing %s", want)
		}
	}
	for _, unwanted := range []string{
		"internal/app/modules/posts/post.controller.go",
		"internal/routes/posts.go", "internal/routes/swagger.go",
		"internal/app/util-config/config_pipe.go",
	} {
		if contains(files, unwanted) {
			t.Errorf("unexpected %s in minimal project", unwanted)
		}
	}
	data, err := os.ReadFile(filepath.Join(dir, "go.mod"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "github.com/nigussolomon/go-util/libs/go-pipe") {
		t.Error("minimal go.mod should not require go-pipe")
	}
	if !strings.Contains(string(data), "replace github.com/nigussolomon/go-util/libs/go-auth") {
		t.Error("local-libs-dir should emit replace directives")
	}
}

func TestGenerateFull(t *testing.T) {
	p := fullProject()
	dir := t.TempDir()
	files, err := Generate(p, dir, false, false)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"internal/app/modules/posts/post.service.go",
		"internal/app/modules/posts/post.controller.go",
		"internal/routes/posts.go", "internal/routes/files.go",
		"internal/routes/pipes.go", "internal/routes/swagger.go",
		"docs/docs.go", "Makefile",
	} {
		if !contains(files, want) {
			t.Errorf("missing %s", want)
		}
	}
	// Module path and feature gating must be rendered, not left as template text.
	for _, rel := range []string{"main.go", "internal/app/registry.go", "internal/routes/deps.go"} {
		data, err := os.ReadFile(filepath.Join(dir, rel))
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(data), "{{") {
			t.Errorf("%s contains unrendered template actions", rel)
		}
		if !strings.Contains(string(data), p.Module) && rel != "main.go" {
			t.Errorf("%s does not use the rendered module path", rel)
		}
	}
	skill, err := os.ReadFile(filepath.Join(dir, "skill.md"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(skill), p.Title) || !strings.Contains(string(skill), "crud: yes") {
		t.Error("skill.md did not reflect project features")
	}
}

func TestDryRunWritesNothing(t *testing.T) {
	dir := t.TempDir()
	files, err := Generate(fullProject(), dir, false, true)
	if err != nil {
		t.Fatal(err)
	}
	if len(files) == 0 {
		t.Fatal("dry run produced no file list")
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatal("dry run wrote files")
	}
}

func TestGeneratePublishedVersionsByDefault(t *testing.T) {
	p := fullProject()
	p.LocalLibsDir = ""
	dir := t.TempDir()
	if _, err := Generate(p, dir, false, false); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(dir, "go.mod"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "github.com/nigussolomon/go-util/libs/go-auth v0.1.0") {
		t.Error("expected published version requirement")
	}
	if strings.Contains(string(data), "=> ../libs") {
		t.Error("default generation should not emit replace directives")
	}
}

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestZodGeneration(t *testing.T) {
	dir := t.TempDir()
	dtoDir := filepath.Join(dir, "internal", "app", "modules", "posts")
	if err := os.MkdirAll(dtoDir, 0o755); err != nil {
		t.Fatal(err)
	}
	source := `package posts

import "time"

type Address struct {
	City string ` + "`json:\"city\"`" + `
}

type CreatePostDTO struct {
	Title     string    ` + "`json:\"title\"`" + `
	Content   string    ` + "`json:\"content,omitempty\"`" + `
	AuthorID  uint      ` + "`json:\"authorId,omitempty\"`" + `
	Address   *Address  ` + "`json:\"address,omitempty\"`" + `
	Tags      []string  ` + "`json:\"tags\"`" + `
	Meta      map[string]any ` + "`json:\"meta,omitempty\"`" + `
	CreatedAt time.Time ` + "`json:\"createdAt\"`" + `
	Internal  string    ` + "`json:\"-\"`" + `
}
`
	if err := os.WriteFile(filepath.Join(dtoDir, "posts.dto.go"), []byte(source), 0o644); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(dir, "web", "schemas")
	if err := runZod([]string{"--dir", dir, "--out", out}); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(out, "posts.ts"))
	if err != nil {
		t.Fatal(err)
	}
	text := string(data)
	for _, want := range []string{
		`import { z } from "zod";`,
		`export const createPostSchema = z.object({`,
		`title: z.string(),`,
		`content: z.string().optional(),`,
		`authorId: z.number().optional(),`,
		`address: z.object({`,
		`tags: z.array(z.string()),`,
		`meta: z.record(z.string(), z.unknown()).optional(),`,
		`createdAt: z.coerce.date(),`,
	} {
		if !strings.Contains(text, want) {
			t.Errorf("missing %q in output", want)
		}
	}
	if strings.Contains(text, "internal:") {
		t.Error("json:\"-\" field should be skipped")
	}
	idx, err := os.ReadFile(filepath.Join(out, "index.ts"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(idx), `export * from "./posts";`) {
		t.Error("index missing re-export")
	}
}

func TestGeneratedProjectHasWrapperAndDTOFile(t *testing.T) {
	p := fullProject()
	p.Feature.CRUD = true
	dir := t.TempDir()
	if _, err := Generate(p, dir, false, false); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(filepath.Join(dir, "tools", "gen"))
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm()&0o100 == 0 {
		t.Error("tools/gen should be executable")
	}
	if _, err := os.Stat(filepath.Join(dir, "internal/app/modules/posts/posts.dto.go")); err != nil {
		t.Fatal(err)
	}
	mk, err := os.ReadFile(filepath.Join(dir, "Makefile"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(mk), "zod:") {
		t.Error("Makefile missing zod target")
	}
}

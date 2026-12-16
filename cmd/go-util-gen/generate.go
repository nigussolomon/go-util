package main

import (
	"bytes"
	"embed"
	"fmt"
	"go/format"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"text/template"
)

//go:embed all:templates
var templateFS embed.FS

var funcs = template.FuncMap{
	"upper":      strings.ToUpper,
	"lower":      strings.ToLower,
	"title":      strings.Title,
	"replace":    strings.ReplaceAll,
	"join":       strings.Join,
	"quote":      strconv.Quote,
	"lowerFirst": lowerFirst,
	"pluralize":  pluralize,
}

// skipped reports whether a template should be omitted for this project's
// feature set. Templates are keyed by their path relative to templates/.
func skipped(rel string, p Project) bool {
	switch {
	case !p.Feature.CRUD && strings.HasPrefix(rel, "internal/app/modules/posts/"):
		return true
	case !p.Feature.CRUD && rel == "internal/routes/posts.go.tmpl":
		return true
	case !p.Feature.CRUD && rel == "internal/model/post.go.tmpl":
		return true
	case !p.Feature.Files && rel == "internal/app/util-config/config_files.go.tmpl":
		return true
	case !p.Feature.Files && rel == "internal/app/util-config/file_cleanup.go.tmpl":
		return true
	case !p.Feature.Files && rel == "internal/routes/files.go.tmpl":
		return true
	case !p.Feature.Notify && rel == "internal/app/util-config/config_notify.go.tmpl":
		return true
	case !p.Feature.Notify && rel == "internal/routes/notify.go.tmpl":
		return true
	case !p.Feature.Pipes && rel == "internal/app/util-config/config_pipe.go.tmpl":
		return true
	case !p.Feature.Pipes && rel == "internal/routes/pipes.go.tmpl":
		return true
	case !p.Feature.Swagger && rel == "internal/routes/swagger.go.tmpl":
		return true
	case !p.Feature.Swagger && (rel == "docs.go.tmpl" || rel == "docs/docs.go.tmpl"):
		return true
	case rel == "docker-compose.yml.tmpl" && p.DB != "postgres" && !p.Feature.Files:
		return true
	case strings.HasPrefix(rel, "module/"):
		return true
	case strings.HasPrefix(rel, "client/"):
		return true
	case rel == "client-endpoint.ts.tmpl":
		return true
	}
	return false
}

// render parses and executes one template with a Project.
func render(rel string, p Project) ([]byte, error) {
	return renderWith(rel, p)
}

type moduleData struct {
	Project Project
	Module  Module
}

// renderWith parses and executes one template with arbitrary template data.
func renderWith(rel string, data any) ([]byte, error) {
	raw, err := templateFS.ReadFile("templates/" + rel)
	if err != nil {
		return nil, err
	}
	tmpl, err := template.New(rel).Delims("[[", "]]").Funcs(funcs).Parse(string(raw))
	if err != nil {
		return nil, fmt.Errorf("parse %s: %w", rel, err)
	}
	var buf bytes.Buffer
	if err := tmpl.Execute(&buf, data); err != nil {
		return nil, fmt.Errorf("render %s: %w", rel, err)
	}
	out := buf.Bytes()
	// Template conditionals can leave struct fields misaligned; gofmt every
	// rendered Go file so every feature combination is canonical.
	if strings.HasSuffix(rel, ".go.tmpl") {
		formatted, err := format.Source(out)
		if err != nil {
			return nil, fmt.Errorf("format %s: %w", rel, err)
		}
		out = formatted
	}
	return out, nil
}

// Generate writes the rendered project tree into outDir. dryRun only lists files.
func Generate(p Project, outDir string, force, dryRun bool) ([]string, error) {
	if err := p.validate(); err != nil {
		return nil, err
	}
	if p.LibsVersion == "" {
		p.LibsVersion = "v0.1.16"
	}
	if p.DB == "" {
		p.DB = "postgres"
	}
	if p.GenVersion == "" {
		p.GenVersion = "v0.1.47"
	}
	var files []string
	err := fs.WalkDir(templateFS, "templates", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel := strings.TrimPrefix(path, "templates/")
		target := strings.TrimSuffix(rel, ".tmpl")
		if skipped(rel, p) {
			return nil
		}
		files = append(files, target)
		if dryRun {
			return nil
		}
		content, err := render(rel, p)
		if err != nil {
			return err
		}
		dest := filepath.Join(outDir, target)
		if !force {
			if _, err := os.Stat(dest); err == nil {
				return fmt.Errorf("refusing to overwrite %s (use --force)", dest)
			}
		}
		if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
			return err
		}
		mode := os.FileMode(0o644)
		if strings.HasSuffix(target, ".sh") || rel == "tools/gen.tmpl" {
			mode = 0o755
		}
		return os.WriteFile(dest, content, mode)
	})
	if err != nil {
		return nil, err
	}

	// Copy the frozen client monorepo verbatim. Template delimiters in
	// frontend files (Tailwind/CSS) make text/template unsafe here.
	if p.Client.Enabled {
		err := fs.WalkDir(templateFS, "templates/client", func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return err
			}
			rel := strings.TrimPrefix(path, "templates/client/")
			target := filepath.Join("clients", rel)
			files = append(files, target)
			if dryRun {
				return nil
			}
			content, err := templateFS.ReadFile(path)
			if err != nil {
				return err
			}
			dest := filepath.Join(outDir, target)
			if !force {
				if _, err := os.Stat(dest); err == nil {
					return fmt.Errorf("refusing to overwrite %s (use --force)", dest)
				}
			}
			if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
				return err
			}
			return os.WriteFile(dest, content, 0o644)
		})
		if err != nil {
			return nil, err
		}
	}

	// Render one module folder per generated module.
	for _, mod := range p.Modules {
		targets := map[string]string{
			"module/dto.go.tmpl":        filepath.Join("internal/app/modules", mod.Package, mod.Package+".dto.go"),
			"module/service.go.tmpl":    filepath.Join("internal/app/modules", mod.Package, lowerFirst(mod.Name)+".service.go"),
			"module/controller.go.tmpl": filepath.Join("internal/app/modules", mod.Package, lowerFirst(mod.Name)+".controller.go"),
			"module/routes.go.tmpl":     filepath.Join("internal/routes", mod.Package+".go"),
		}
		for rel, target := range targets {
			files = append(files, target)
			if dryRun {
				continue
			}
			content, err := renderWith(rel, moduleData{Project: p, Module: mod})
			if err != nil {
				return nil, err
			}
			dest := filepath.Join(outDir, target)
			if !force {
				if _, err := os.Stat(dest); err == nil {
					return nil, fmt.Errorf("refusing to overwrite %s (use --force)", dest)
				}
			}
			if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
				return nil, err
			}
			if err := os.WriteFile(dest, content, 0o644); err != nil {
				return nil, err
			}
		}
	}

	sort.Strings(files)
	return files, nil
}

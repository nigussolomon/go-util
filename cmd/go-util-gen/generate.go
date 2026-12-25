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
	case !p.Feature.Pipes && rel == "internal/app/util-config/audit.go.tmpl":
		return true
	case !p.Feature.Pipes && rel == "internal/app/util-config/config_pipe.go.tmpl":
		return true
	case !p.Feature.Pipes && rel == "internal/routes/pipes.go.tmpl":
		return true
	case !p.Feature.Bots && rel == "internal/app/util-config/config_bot.go.tmpl":
		return true
	case !p.Feature.Bots && rel == "internal/routes/bot.go.tmpl":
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
		p.LibsVersion = "v0.1.24"
	}
	if p.DB == "" {
		p.DB = "postgres"
	}
	if p.GenVersion == "" {
		p.GenVersion = "v0.1.59"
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

	// Copy the client monorepo verbatim, except files ending in .tmpl (which are
	// rendered with [[ ]] delimiters so project branding stays clean) and build
	// output directories that may be left behind locally.
	if p.Client.Enabled {
		err := fs.WalkDir(templateFS, "templates/client", func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() {
				switch d.Name() {
				case "node_modules", ".turbo", "dist":
					return fs.SkipDir
				}
				return nil
			}
			rel := strings.TrimPrefix(path, "templates/client/")
			isTemplate := strings.HasSuffix(rel, ".tmpl")
			target := filepath.Join("clients", strings.TrimSuffix(rel, ".tmpl"))
			files = append(files, target)
			if dryRun {
				return nil
			}
			var content []byte
			if isTemplate {
				content, err = render(strings.TrimPrefix(path, "templates/"), p)
			} else {
				content, err = templateFS.ReadFile(path)
			}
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
		targets := moduleTemplateTargets(mod)
		for _, item := range targets {
			files = append(files, item.target)
			if dryRun {
				continue
			}
			content, err := renderWith(item.rel, moduleData{Project: p, Module: mod})
			if err != nil {
				return nil, err
			}
			dest := filepath.Join(outDir, item.target)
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

	// Re-emit module client endpoints, generated index, and Zod schemas so
	// regenerating with --manifest --force never wipes client module wiring.
	if p.Client.Enabled && !dryRun && len(p.Modules) > 0 {
		for _, mod := range p.Modules {
			rel, err := writeModuleClientEndpoint(mod, outDir, true)
			if err != nil {
				return nil, err
			}
			files = append(files, rel)
		}
		if err := writeGeneratedClientIndex(p, outDir); err != nil {
			return nil, err
		}
		modulesDir := filepath.Join(outDir, "internal", "app", "modules")
		schemasDir := filepath.Join(outDir, "clients", "packages", "schemas", "src")
		if _, err := os.Stat(modulesDir); err == nil {
			if err := runZod([]string{"--dir", modulesDir, "--out", schemasDir}); err != nil {
				return nil, err
			}
		}
	}

	sort.Strings(files)
	return files, nil
}

type templateTarget struct {
	rel    string
	target string
}

func moduleTemplateTargets(mod Module) []templateTarget {
	return []templateTarget{
		{"module/dto.go.tmpl", filepath.Join("internal/app/modules", mod.Package, mod.Package+".dto.go")},
		{"module/service.go.tmpl", filepath.Join("internal/app/modules", mod.Package, lowerFirst(mod.Name)+".service.go")},
		{"module/custom.go.tmpl", filepath.Join("internal/app/modules", mod.Package, lowerFirst(mod.Name)+".custom.go")},
		{"module/controller.go.tmpl", filepath.Join("internal/app/modules", mod.Package, lowerFirst(mod.Name)+".controller.go")},
		{"module/routes.go.tmpl", filepath.Join("internal/routes", mod.Package+".go")},
	}
}

// writeModuleFiles writes ONLY the files owned by `go-util-gen module`: the
// manifest, the target module's package and route file, and the dedicated
// *_gen.go wiring files. Hand-edited app files and client apps are never touched.
func writeModuleFiles(p Project, mod Module, outDir string, force, dryRun bool) ([]string, error) {
	if err := p.validate(); err != nil {
		return nil, err
	}
	wiringTargets := []templateTarget{
		{"go-util-gen.yaml.tmpl", manifestName},
		{"internal/app/registry_modules_gen.go.tmpl", "internal/app/registry_modules_gen.go"},
		{"internal/routes/routes_modules_gen.go.tmpl", "internal/routes/routes_modules_gen.go"},
		{"internal/config/database_modules_gen.go.tmpl", "internal/config/database_modules_gen.go"},
	}
	moduleTargets := moduleTemplateTargets(mod)

	// Check all target module files for existence before writing any wiring
	// files or manifest so a refused overwrite leaves the project untouched.
	if !force && !dryRun {
		for _, item := range moduleTargets {
			dest := filepath.Join(outDir, item.target)
			if _, err := os.Stat(dest); err == nil {
				return nil, fmt.Errorf("refusing to overwrite %s (use --force)", dest)
			}
		}
	}

	var files []string
	writeRendered := func(rel, target string, data any, allowOverwrite bool) error {
		files = append(files, target)
		if dryRun {
			return nil
		}
		dest := filepath.Join(outDir, target)
		if !allowOverwrite {
			if _, err := os.Stat(dest); err == nil {
				return fmt.Errorf("refusing to overwrite %s (use --force)", dest)
			}
		}
		content, err := renderWith(rel, data)
		if err != nil {
			return err
		}
		if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
			return err
		}
		return os.WriteFile(dest, content, 0o644)
	}

	// Generated wiring files & manifest are always owned by go-util-gen.
	for _, item := range wiringTargets {
		if err := writeRendered(item.rel, item.target, p, true); err != nil {
			return nil, err
		}
	}

	// Target module files respect --force so existing modules aren't clobbered.
	// custom.go.tmpl is an extension seam created ONCE and never overwritten.
	for _, item := range moduleTargets {
		allowOverwrite := force
		if item.rel == "module/custom.go.tmpl" {
			if _, err := os.Stat(filepath.Join(outDir, item.target)); err == nil {
				continue
			}
			allowOverwrite = false
		}
		if err := writeRendered(item.rel, item.target, moduleData{Project: p, Module: mod}, allowOverwrite); err != nil {
			return nil, err
		}
	}
	sort.Strings(files)
	return files, nil
}

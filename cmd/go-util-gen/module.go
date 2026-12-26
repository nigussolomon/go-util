package main

import (
	"flag"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
)

const manifestName = "go-util-gen.yaml"

// runModule generates a full module from a hand-written Go model file.
func runModule(args []string) error {
	fs := flag.NewFlagSet("go-util-gen module", flag.ContinueOnError)
	var projectDir string
	var force, dryRun bool
	fs.StringVar(&projectDir, "project", ".", "project root containing go-util-gen.yaml")
	fs.BoolVar(&force, "force", false, "replace an existing module with the same name")
	fs.BoolVar(&dryRun, "dry-run", false, "list files without writing")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 1 {
		return fmt.Errorf("usage: go-util-gen module [--project DIR] [--force] [--dry-run] MODEL.go")
	}
	modelArg := filepath.ToSlash(fs.Arg(0))

	p, err := loadManifest(filepath.Join(projectDir, manifestName))
	if err != nil {
		return err
	}
	modelPath := modelArg
	if !filepath.IsAbs(modelPath) {
		modelPath = filepath.Join(projectDir, modelPath)
	}
	mod, err := parseModel(p.Module, filepath.ToSlash(modelPath))
	if err != nil {
		return err
	}
	if !filepath.IsAbs(modelArg) {
		mod.ModelPath = modelArg
	} else {
		rel, err := filepath.Rel(projectDir, modelPath)
		if err != nil {
			return err
		}
		mod.ModelPath = filepath.ToSlash(rel)
	}
	mod.ModelImport = modelImportFor(p.Module, mod.ModelPath)

	for i, existing := range p.Modules {
		if existing.Name == mod.Name || existing.Package == mod.Package || existing.Resource == mod.Resource {
			if !force {
				return fmt.Errorf("module %s (%s) already exists; use --force to replace", existing.Name, existing.Resource)
			}
			p.Modules = append(p.Modules[:i], p.Modules[i+1:]...)
			break
		}
	}
	p.Modules = append(p.Modules, mod)

	if err := refreshModules(&p, projectDir); err != nil {
		return err
	}

	files, err := writeModuleFiles(p, mod, projectDir, force, dryRun)
	if err != nil {
		return err
	}
	if dryRun {
		fmt.Printf("would generate module %s (%d files would be updated)\n", mod.Name, len(files))
		return nil
	}

	if p.Client.Enabled {
		rel, err := writeModuleClientEndpoint(mod, projectDir, force)
		if err != nil {
			return err
		}
		if err := writeGeneratedClientIndex(p, projectDir); err != nil {
			return err
		}
		fmt.Printf("generated %s\n", rel)
	}
	schemasDir := filepath.Join(projectDir, "web", "schemas")
	if p.Client.Enabled {
		schemasDir = filepath.Join(projectDir, "clients", "packages", "schemas", "src")
	}
	modulesDir := filepath.Join(projectDir, "internal", "app", "modules")
	if err := runZod([]string{"--dir", modulesDir, "--out", schemasDir}); err != nil {
		return err
	}
	fmt.Printf("generated module %s: %d files updated\n", mod.Name, len(files))
	return nil
}

// loadManifest parses the small, generated YAML subset we emit.
func loadManifest(path string) (Project, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return Project{}, fmt.Errorf("read %s: %w (run go-util-gen new first)", path, err)
	}
	p := Project{}
	section := ""
	for _, raw := range strings.Split(string(data), "\n") {
		line := strings.TrimSpace(raw)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		indent := len(raw) - len(strings.TrimLeft(raw, " \t"))
		if indent == 0 {
			if line == "features:" {
				section = "features"
				continue
			}
			if line == "modules:" {
				section = "modules"
				continue
			}
			if line == "client:" {
				section = "client"
				continue
			}
			section = "project"
			key, value, ok := splitKV(line)
			if !ok {
				continue
			}
			switch key {
			case "name":
				p.Name = unquote(value)
			case "module":
				p.Module = unquote(value)
			case "title":
				p.Title = unquote(value)
			case "libsVersion":
				p.LibsVersion = unquote(value)
			case "genVersion":
				p.GenVersion = unquote(value)
			case "localLibsDir":
				p.LocalLibsDir = unquote(value)
			case "db":
				p.DB = unquote(value)
			}
			continue
		}
		if section == "features" {
			key, value, ok := splitKV(line)
			if !ok {
				continue
			}
			enabled, _ := strconv.ParseBool(value)
			switch key {
			case "auth":
				p.Feature.Auth = enabled
			case "crud":
				p.Feature.CRUD = enabled
			case "files":
				p.Feature.Files = enabled
			case "notify":
				p.Feature.Notify = enabled
			case "pipes":
				p.Feature.Pipes = enabled
			case "bots":
				p.Feature.Bots = enabled
			case "swagger":
				p.Feature.Swagger = enabled
			}
			continue
		}
		if section == "client" {
			key, value, ok := splitKV(line)
			if !ok {
				continue
			}
			switch key {
			case "enabled":
				p.Client.Enabled, _ = strconv.ParseBool(value)
			case "preset":
				p.Client.Preset = unquote(value)
			case "base":
				p.Client.Base = unquote(value)
			}
			continue
		}
		if section == "modules" {
			line = strings.TrimPrefix(line, "- ")
			key, value, ok := splitKV(line)
			if !ok {
				continue
			}
			if key == "name" && strings.HasPrefix(strings.TrimSpace(raw), "- ") {
				p.Modules = append(p.Modules, Module{})
			}
			if len(p.Modules) == 0 {
				continue
			}
			m := &p.Modules[len(p.Modules)-1]
			switch key {
			case "name":
				m.Name = unquote(value)
			case "package":
				m.Package = unquote(value)
			case "resource":
				m.Resource = unquote(value)
			case "table":
				m.Table = unquote(value)
			case "modelPath":
				m.ModelPath = unquote(value)
			case "modelImport":
				m.ModelImport = unquote(value)
			case "modelAlias":
				m.ModelAlias = unquote(value)
			case "entity":
				m.Entity = unquote(value)
			case "owner":
				m.Owner = unquote(value)
			case "ownerCustom":
				m.OwnerCustom, _ = strconv.ParseBool(value)
			case "includes":
				m.Includes = parseInlineList(value)
			case "readOnly":
				m.ReadOnly = parseInlineList(value)
			case "bypass":
				m.Bypass = parseInlineList(value)
			case "filters":
				m.Filters = parseInlineList(value)
			case "sorts":
				m.Sorts = parseInlineList(value)
			}
		}
	}
	return p, nil
}

func splitKV(line string) (string, string, bool) {
	parts := strings.SplitN(line, ":", 2)
	if len(parts) != 2 {
		return "", "", false
	}
	return strings.TrimSpace(parts[0]), strings.TrimSpace(parts[1]), true
}

func unquote(value string) string {
	value = strings.TrimSpace(value)
	if len(value) >= 2 && value[0] == '"' && value[len(value)-1] == '"' {
		if decoded, err := strconv.Unquote(value); err == nil {
			return decoded
		}
	}
	return value
}

func parseInlineList(value string) []string {
	value = strings.TrimSpace(value)
	value = strings.TrimPrefix(value, "[")
	value = strings.TrimSuffix(value, "]")
	var out []string
	for _, part := range strings.Split(value, ",") {
		if trimmed := strings.TrimSpace(part); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}

func modelImportFor(projectModule, modelPath string) string {
	dir := path.Clean(pathDir(normalizeSlash(modelPath)))
	dir = strings.TrimPrefix(dir, "./")
	if dir == "." || dir == "/" || dir == "" {
		return projectModule
	}
	return projectModule + "/" + strings.TrimPrefix(dir, "/")
}

func normalizeSlash(p string) string { return strings.ReplaceAll(p, "\\", "/") }

func pathDir(p string) string {
	if idx := strings.LastIndex(p, "/"); idx >= 0 {
		return p[:idx]
	}
	return "."
}

// refreshModules reparses each module's hand-written model so regeneration is
// deterministic from the model files plus manifest metadata.
func refreshModules(p *Project, projectDir string) error {
	for i, m := range p.Modules {
		source := m.ModelPath
		if !filepath.IsAbs(source) {
			source = filepath.Join(projectDir, source)
		}
		refreshed, err := parseModel(p.Module, filepath.ToSlash(source))
		if err != nil {
			return err
		}
		refreshed.ModelPath = m.ModelPath
		refreshed.ModelImport = modelImportFor(p.Module, m.ModelPath)
		p.Modules[i] = refreshed
	}
	return nil
}

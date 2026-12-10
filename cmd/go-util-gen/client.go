package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const (
	defaultClientPreset = "b312h4lnDk"
	defaultClientBase   = "radix"
)

// runClient adds the frozen client monorepo to an existing generated project.
func runClient(args []string) error {
	fs := flag.NewFlagSet("go-util-gen client", flag.ContinueOnError)
	var projectDir, preset, base string
	var dryRun bool
	fs.StringVar(&projectDir, "project", ".", "project root containing go-util-gen.yaml")
	fs.StringVar(&preset, "preset", defaultClientPreset, "shadcn preset code recorded in the manifest")
	fs.StringVar(&base, "base", defaultClientBase, "shadcn component base recorded in the manifest")
	fs.BoolVar(&dryRun, "dry-run", false, "list files without writing")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 {
		return fmt.Errorf("usage: go-util-gen client [--project DIR] [--preset CODE] [--base BASE] [--dry-run]")
	}

	p, err := loadManifest(filepath.Join(projectDir, manifestName))
	if err != nil {
		return err
	}
	p.Client.Enabled = true
	if p.Client.Preset == "" {
		p.Client.Preset = preset
	}
	if p.Client.Base == "" {
		p.Client.Base = base
	}
	if err := refreshModules(&p, projectDir); err != nil {
		return err
	}
	files, err := Generate(p, projectDir, true, dryRun)
	if err != nil {
		return err
	}
	if dryRun {
		fmt.Printf("would add client workspace (%d files refreshed)\n", len(files))
		return nil
	}
	for _, mod := range p.Modules {
		rel, err := writeModuleClientEndpoint(mod, projectDir, true)
		if err != nil {
			return err
		}
		fmt.Printf("generated %s\n", rel)
	}
	fmt.Printf("added client workspace (%d files refreshed)\n", len(files))
	return nil
}

// writeModuleClientEndpoint emits a typed RTK Query slice for a generated module.
func writeModuleClientEndpoint(module Module, outDir string, force bool) (string, error) {
	rel := filepath.Join("clients", "packages", "api", "src", "endpoints", module.Package+".ts")
	target := filepath.Join(outDir, rel)
	if !force {
		if _, err := os.Stat(target); err == nil {
			return "", fmt.Errorf("refusing to overwrite %s (use --force)", target)
		}
	}
	content, err := renderWith("client-endpoint.ts.tmpl", moduleData{Module: module})
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return "", err
	}
	if err := os.WriteFile(target, content, 0o644); err != nil {
		return "", err
	}
	indexPath := filepath.Join(outDir, "clients", "packages", "api", "src", "endpoints", "index.ts")
	line := `export * from "./` + module.Package + `"`
	existing, _ := os.ReadFile(indexPath)
	if !strings.Contains(string(existing), line) {
		updated := string(existing)
		if updated != "" && !strings.HasSuffix(updated, "\n") {
			updated += "\n"
		}
		updated += line + "\n"
		if err := os.WriteFile(indexPath, []byte(updated), 0o644); err != nil {
			return "", err
		}
	}
	return rel, nil
}

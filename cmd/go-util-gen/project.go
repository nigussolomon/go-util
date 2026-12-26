package main

import (
	"fmt"
	"strings"
	"unicode"
)

// Feature toggles optional modules and their wiring.
type Feature struct {
	Auth    bool `yaml:"auth"`
	CRUD    bool `yaml:"crud"`
	Files   bool `yaml:"files"`
	Notify  bool `yaml:"notify"`
	Pipes   bool `yaml:"pipes"`
	Bots    bool `yaml:"bots"`
	Swagger bool `yaml:"swagger"`
}

// Module describes a project module generated from a hand-written Go model.
// Computed fields are stored in the manifest so regeneration needs no AST pass
// over the model file.
type DTOField struct {
	GoName   string `yaml:"goName"`
	Type     string `yaml:"type"`
	JSON     string `yaml:"json"`
	Required bool   `yaml:"required,omitempty"`
}

type RelationSpec struct {
	Property string `yaml:"property"`
	Model    string `yaml:"model"`
}

type Module struct {
	Name         string         `yaml:"name"`
	Package      string         `yaml:"package"`
	Resource     string         `yaml:"resource"`
	Table        string         `yaml:"table"`
	ModelPath    string         `yaml:"modelPath"`
	ModelImport  string         `yaml:"modelImport"`
	ModelAlias   string         `yaml:"modelAlias"`
	Entity       string         `yaml:"entity"`
	Owner        string         `yaml:"owner,omitempty"`
	OwnerCustom  bool           `yaml:"ownerCustom,omitempty"`
	Filters      []string       `yaml:"filters,omitempty"`
	Sorts        []string       `yaml:"sorts,omitempty"`
	Relations    []RelationSpec `yaml:"relations,omitempty"`
	Includes     []string       `yaml:"includes,omitempty"`
	ReadOnly     []string       `yaml:"readOnly,omitempty"`
	Bypass       []string       `yaml:"bypass,omitempty"`
	NeedsTime    bool           `yaml:"needsTime,omitempty"`
	CreateFields []DTOField     `yaml:"createFields,omitempty"`
	UpdateFields []DTOField     `yaml:"updateFields,omitempty"`
}

// ClientConfig controls the generated client monorepo.
type ClientConfig struct {
	Enabled bool   `yaml:"enabled"`
	Preset  string `yaml:"preset,omitempty"`
	Base    string `yaml:"base,omitempty"`
}

// Project is the data model every template renders from.
type Project struct {
	Name         string       `yaml:"name"`
	Module       string       `yaml:"module"`
	Title        string       `yaml:"title"`
	LibsVersion  string       `yaml:"libsVersion"`
	GenVersion   string       `yaml:"genVersion"`
	LocalLibsDir string       `yaml:"localLibsDir,omitempty"`
	DB           string       `yaml:"db"`
	Feature      Feature      `yaml:"features"`
	Client       ClientConfig `yaml:"client"`
	Modules      []Module     `yaml:"modules"`
}

func (p Project) validate() error {
	if p.Name == "" {
		return fmt.Errorf("--name is required")
	}
	for i, r := range p.Name {
		if unicode.IsLetter(r) || r == '-' || (i > 0 && unicode.IsDigit(r)) {
			continue
		}
		return fmt.Errorf("invalid project name %q: use letters, digits and hyphens", p.Name)
	}
	if p.Module == "" {
		return fmt.Errorf("--module is required")
	}
	if p.LibsVersion == "" {
		p.LibsVersion = "v0.1.25"
	}
	if p.DB == "" {
		p.DB = "postgres"
	}
	if p.DB != "postgres" && p.DB != "sqlite" {
		return fmt.Errorf("unknown --db %q", p.DB)
	}
	if p.GenVersion == "" {
		p.GenVersion = "v0.1.60"
	}
	return nil
}

// applyPreset sets feature flags for a named preset. Individual --with-* flags
// are applied after the preset, so both styles compose.
func (p *Project) applyPreset(name string) error {
	switch name {
	case "":
		return nil
	case "full":
		p.Feature = Feature{Auth: true, Files: true, Notify: true, Pipes: true, Bots: true, Swagger: true}
	case "minimal":
		p.Feature = Feature{Auth: true}
	default:
		return fmt.Errorf("unknown preset %q", name)
	}
	return nil
}

func titleFromName(name string) string {
	words := strings.FieldsFunc(name, func(r rune) bool { return r == '-' || r == '_' })
	for i, w := range words {
		runes := []rune(w)
		if len(runes) > 0 {
			runes[0] = unicode.ToUpper(runes[0])
		}
		words[i] = string(runes)
	}
	return strings.Join(words, " ") + " API"
}

func lowerFirst(s string) string {
	if s == "" {
		return s
	}
	runes := []rune(s)
	runes[0] = unicode.ToLower(runes[0])
	return string(runes)
}

func pluralize(s string) string {
	if strings.HasSuffix(s, "s") || strings.HasSuffix(s, "x") {
		return s + "es"
	}
	return s + "s"
}

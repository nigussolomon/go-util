package main

import (
	"fmt"
	"strings"
	"unicode"
)

// Feature toggles optional modules and their wiring.
type Feature struct {
	Auth    bool
	CRUD    bool
	Files   bool
	Pipes   bool
	Swagger bool
}

// Project is the data model every template renders from.
type Project struct {
	Name         string
	Module       string
	Title        string
	LibsVersion  string
	GenVersion   string
	LocalLibsDir string
	DB           string
	Feature      Feature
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
		p.LibsVersion = "v0.1.0"
	}
	if p.DB == "" {
		p.DB = "postgres"
	}
	if p.DB != "postgres" && p.DB != "sqlite" {
		return fmt.Errorf("unknown --db %q", p.DB)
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
		p.Feature = Feature{Auth: true, Files: true, Pipes: true, Swagger: true}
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

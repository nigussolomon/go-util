package main

import (
	"bytes"
	"fmt"
	"go/ast"
	"go/parser"
	"go/printer"
	"go/token"
	"path"
	"reflect"
	"strings"
)

// parseModel reads a hand-written Go model and derives a Module definition.
// Annotations are simple line comments above the struct:
//
//	// @gen:resource orders
//	// @gen:owner authorId
//	// @gen:filters title,status
//	// @gen:sorts createdAt,title
//	// @gen:table orders
func parseModel(projectModule, modelPath string) (Module, error) {
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, modelPath, nil, parser.ParseComments)
	if err != nil {
		return Module{}, fmt.Errorf("parse %s: %w", modelPath, err)
	}

	annotations := map[string]string{}
	for _, group := range file.Comments {
		for _, line := range group.List {
			text := strings.TrimSpace(strings.TrimPrefix(line.Text, "//"))
			if !strings.HasPrefix(text, "@gen:") {
				continue
			}
			parts := strings.SplitN(strings.TrimPrefix(text, "@gen:"), " ", 2)
			if len(parts) == 2 {
				annotations[parts[0]] = strings.TrimSpace(parts[1])
			}
		}
	}

	var name string
	var st *ast.StructType
	for _, decl := range file.Decls {
		gd, ok := decl.(*ast.GenDecl)
		if !ok || gd.Tok != token.TYPE {
			continue
		}
		for _, spec := range gd.Specs {
			ts, ok := spec.(*ast.TypeSpec)
			if !ok {
				continue
			}
			candidate, ok := ts.Type.(*ast.StructType)
			if !ok {
				continue
			}
			// Prefer the struct whose name matches the file; otherwise the first one.
			base := strings.TrimSuffix(path.Base(modelPath), ".go")
			if name == "" || strings.EqualFold(ts.Name.Name, base) {
				name = ts.Name.Name
				st = candidate
			}
		}
	}
	if name == "" || st == nil {
		return Module{}, fmt.Errorf("%s: no exported struct type found", modelPath)
	}

	resource := annotations["resource"]
	if resource == "" {
		resource = pluralize(lowerFirst(name))
	}
	table := annotations["table"]
	if table == "" {
		table = resource
	}
	pkg := sanitizePackage(resource)
	alias := lowerFirst(name) + "model"
	dir := path.Dir(filepathToSlash(modelPath))
	modelImport := projectModule
	if dir != "." && dir != "/" {
		modelImport = projectModule + "/" + strings.TrimPrefix(dir, "/")
	}

	mod := Module{
		Name:        name,
		Package:     pkg,
		Resource:    resource,
		Table:       table,
		ModelPath:   filepathToSlash(modelPath),
		ModelImport: modelImport,
		ModelAlias:  alias,
		Entity:      alias + "." + name,
		Owner:       annotations["owner"],
		Filters:     splitAnnotation(annotations["filters"]),
		Sorts:       splitAnnotation(annotations["sorts"]),
	}

	for _, f := range st.Fields.List {
		if len(f.Names) == 0 {
			continue
		}
		var typeName bytes.Buffer
		if err := printer.Fprint(&typeName, fset, f.Type); err != nil {
			return Module{}, fmt.Errorf("field type in %s: %w", modelPath, err)
		}
		fieldType := typeName.String()
		jsonName, omitempty, skip := jsonInfo(f.Tag)
		if skip || jsonName == "" {
			continue
		}
		gormTag := ""
		if f.Tag != nil {
			gormTag = reflect.StructTag(strings.Trim(f.Tag.Value, "`")).Get("gorm")
		}
		goName := f.Names[0].Name
		lower := strings.ToLower(goName)
		readOnly := lower == "id" || lower == "createdat" || lower == "updatedat" || lower == "deletedat" ||
			strings.Contains(fieldType, "DeletedAt") ||
			strings.Contains(gormTag, "primaryKey") || strings.Contains(gormTag, "autoCreateTime") ||
			strings.Contains(gormTag, "autoUpdateTime")
		if readOnly {
			continue
		}
		if strings.Contains(fieldType, "time.") {
			mod.NeedsTime = true
		}
		field := DTOField{GoName: goName, Type: fieldType, JSON: jsonName, Required: !omitempty}
		mod.CreateFields = append(mod.CreateFields, field)
		update := field
		update.Required = false
		mod.UpdateFields = append(mod.UpdateFields, update)
	}
	return mod, nil
}

func jsonInfo(tag *ast.BasicLit) (name string, omitempty, skip bool) {
	if tag == nil {
		return "", false, false
	}
	value := strings.Trim(tag.Value, "`")
	parsed := reflect.StructTag(value).Get("json")
	if parsed == "" {
		return "", false, false
	}
	parts := strings.Split(parsed, ",")
	if parts[0] == "-" {
		return "", false, true
	}
	for _, part := range parts[1:] {
		if part == "omitempty" {
			omitempty = true
		}
	}
	return parts[0], omitempty, false
}

func splitAnnotation(value string) []string {
	if strings.TrimSpace(value) == "" {
		return nil
	}
	parts := strings.Split(value, ",")
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		if trimmed := strings.TrimSpace(part); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}

func sanitizePackage(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '_':
			b.WriteRune(r)
		case r == '-' || r == ' ':
			b.WriteRune('_')
		}
	}
	out := strings.ToLower(b.String())
	if out == "" {
		return "module"
	}
	return out
}

func filepathToSlash(p string) string {
	return strings.ReplaceAll(p, "\\", "/")
}

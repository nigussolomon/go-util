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
//	// @gen:owner-custom true
//	// @gen:relations Author:User,Project:Project
//	// @gen:includes Author,Project
//	// @gen:filters title,status
//	// @gen:sorts createdAt,title
//	// @gen:readonly total,approvedAt
//	// @gen:bypass admin.access,orders.manage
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
		OwnerCustom: strings.EqualFold(annotations["owner-custom"], "true"),
		Filters:     splitAnnotation(annotations["filters"]),
		Sorts:       splitAnnotation(annotations["sorts"]),
		Includes:    splitAnnotation(annotations["includes"]),
		ReadOnly:    splitAnnotation(annotations["readonly"]),
		Bypass:      splitAnnotation(annotations["bypass"]),
		Relations:   parseRelations(annotations["relations"]),
	}

	readOnlySet := map[string]bool{}
	for _, r := range mod.ReadOnly {
		readOnlySet[strings.ToLower(r)] = true
	}
	ownerLower := strings.ToLower(mod.Owner)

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
		if readOnly || readOnlySet[lower] || readOnlySet[strings.ToLower(jsonName)] {
			continue
		}
		if strings.Contains(fieldType, "time.") {
			mod.NeedsTime = true
		}
		field := DTOField{GoName: goName, Type: fieldType, JSON: jsonName, Required: !omitempty}
		mod.CreateFields = append(mod.CreateFields, field)
		// Never include the @gen:owner field in UpdateDTO to prevent ownership-transfer over-posting.
		if ownerLower != "" && (lower == ownerLower || strings.ToLower(jsonName) == ownerLower) {
			continue
		}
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

func parseRelations(value string) []RelationSpec {
	items := splitAnnotation(value)
	var out []RelationSpec
	for _, item := range items {
		parts := strings.SplitN(item, ":", 2)
		if len(parts) != 2 {
			continue
		}
		prop := strings.TrimSpace(parts[0])
		model := strings.TrimSpace(parts[1])
		if prop != "" && model != "" {
			out = append(out, RelationSpec{Property: prop, Model: model})
		}
	}
	return out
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

package gopipe

import (
	"fmt"
	"sort"
	"strings"
)

// landingColumnType maps a local field type to a deterministic SQL column type.
// Identifiers are validated by isValidIdentifier before they reach this function,
// so the generated DDL can never contain injected SQL.
func landingColumnType(t string) string {
	switch t {
	case "string", "text", "uuid", "enum", "json", "binary":
		return "TEXT"
	case "integer":
		return "BIGINT"
	case "decimal":
		return "NUMERIC(38,6)"
	case "float":
		return "DOUBLE PRECISION"
	case "boolean":
		return "BOOLEAN"
	case "date", "datetime", "time":
		return "TIMESTAMP"
	default:
		return "TEXT"
	}
}

// landingTableDDL returns a deterministic CREATE TABLE statement for the landing
// table. Columns are emitted in sorted (name) order for stable, diffable DDL. The
// identity column is the PRIMARY KEY, which gives idempotent upserts for free.
func landingTableDDL(def PipeDefinition) string {
	enc := map[string]bool{}
	for _, c := range def.Policy.Encryption.Fields {
		enc[c] = true
	}

	names := make([]string, 0, len(def.Mapping.Fields))
	typeToName := map[string]string{}
	for _, m := range def.Mapping.Fields {
		names = append(names, m.Local)
		// Ciphertext is always a base64 string; an encrypted column must be TEXT
		// even when its logical type is numeric/boolean/datetime.
		if enc[m.Local] {
			typeToName[m.Local] = "TEXT"
		} else {
			typeToName[m.Local] = landingColumnType(m.Type)
		}
	}
	sort.Strings(names)

	var b strings.Builder
	fmt.Fprintf(&b, "CREATE TABLE IF NOT EXISTS %q (\n", def.Mapping.Target.Table)
	cols := make([]string, 0, len(names))
	for _, n := range names {
		cols = append(cols, fmt.Sprintf("  %q %s", n, typeToName[n]))
	}
	b.WriteString(strings.Join(cols, ",\n"))
	_, idCols := identityColumns(def)
	pk := make([]string, 0, len(idCols))
	for _, name := range idCols {
		pk = append(pk, fmt.Sprintf("%q", name))
	}
	fmt.Fprintf(&b, ",\n  PRIMARY KEY (%s)\n);", strings.Join(pk, ", "))
	return b.String()
}

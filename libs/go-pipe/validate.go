package gopipe

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"

	"gopkg.in/yaml.v3"
)

// knownFieldTypes is the supported type system (see coercion.go).
var knownFieldTypes = map[string]bool{
	"string": true, "text": true, "integer": true, "decimal": true, "float": true,
	"boolean": true, "date": true, "datetime": true, "time": true, "uuid": true,
	"enum": true, "json": true, "binary": true,
}

// ParseDefinition decodes a YAML (primary) or JSON document into a PipeDefinition
// and validates it. Unknown keys are rejected (fail-closed).
func ParseDefinition(data []byte) (PipeDefinition, error) {
	var def PipeDefinition
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 {
		return def, keyed(http.StatusBadRequest, PipeConfigInvalid, map[string]any{"reason": "empty definition"})
	}
	// JSON sniff: objects/arrays start with { or [.
	if trimmed[0] == '{' || trimmed[0] == '[' {
		dec := json.NewDecoder(bytes.NewReader(data))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&def); err != nil {
			return def, keyed(http.StatusBadRequest, PipeConfigInvalid, map[string]any{"reason": err.Error()})
		}
	} else {
		dec := yaml.NewDecoder(bytes.NewReader(data))
		dec.KnownFields(true)
		if err := dec.Decode(&def); err != nil {
			return def, keyed(http.StatusBadRequest, PipeConfigInvalid, map[string]any{"reason": err.Error()})
		}
	}
	if err := Validate(def); err != nil {
		return def, err
	}
	return def, nil
}

// Validate enforces the frozen v1 contract on a decoded definition. Legacy
// single-source definitions validate exactly as before; multi-stream definitions
// validate every stream plus the cross-stream references and pseudonym domains.
func Validate(def PipeDefinition) error {
	if def.Version != 1 {
		return keyed(http.StatusBadRequest, PipeConfigInvalid, map[string]any{"reason": "unsupported version", "version": def.Version})
	}
	if def.Name == "" {
		return keyed(http.StatusBadRequest, PipeConfigInvalid, map[string]any{"reason": "name is required"})
	}
	streams := def.ExpandedStreams()
	if len(def.Streams) > 0 && len(streams) == 0 {
		return keyed(http.StatusBadRequest, PipeConfigInvalid, map[string]any{"reason": "streams is empty"})
	}
	if err := validateStreamShape(def, streams); err != nil {
		return err
	}
	for _, s := range streams {
		if err := validateOne(def.StreamDefinition(s)); err != nil {
			return err
		}
	}
	if err := validateReferences(def, streams); err != nil {
		return err
	}
	if err := validatePseudonym(def, streams); err != nil {
		return err
	}
	if err := validateOnePolicy(def.Policy); err != nil {
		return err
	}
	return nil
}

// validateStreamShape checks stream and target-table uniqueness, CSV modes, and
// orphan-mode values.
func validateStreamShape(def PipeDefinition, streams []StreamDef) error {
	names := map[string]bool{}
	tables := map[string]bool{}
	for _, s := range streams {
		if s.Name == "" {
			return keyed(http.StatusBadRequest, PipeConfigInvalid, map[string]any{"reason": "stream name required"})
		}
		if names[s.Name] {
			return keyed(http.StatusBadRequest, PipeConfigInvalid, map[string]any{"reason": "duplicate stream name", "stream": s.Name})
		}
		names[s.Name] = true
		if s.Mapping.Target.Table == "" || !isValidIdentifier(s.Mapping.Target.Table) {
			return keyed(http.StatusBadRequest, PipeConfigInvalid, map[string]any{"reason": "invalid or missing stream target table", "stream": s.Name})
		}
		if tables[s.Mapping.Target.Table] {
			return keyed(http.StatusBadRequest, PipeConfigInvalid, map[string]any{"reason": "duplicate stream target table", "table": s.Mapping.Target.Table})
		}
		tables[s.Mapping.Target.Table] = true
		switch s.Orphans {
		case "", OrphansTolerate, OrphansFlag, OrphansCascade:
		default:
			return keyed(http.StatusBadRequest, PipeConfigInvalid, map[string]any{"reason": "unknown orphans mode", "stream": s.Name, "orphans": s.Orphans})
		}
		if s.Source.Type == SourceCSV {
			switch s.Source.Connection.Mode {
			case "", CSVUnion, CSVSplit:
			default:
				return keyed(http.StatusBadRequest, PipeConfigInvalid, map[string]any{"reason": "unknown csv mode", "stream": s.Name, "mode": s.Source.Connection.Mode})
			}
			if len(s.Source.Connection.Files) > 0 {
				for _, f := range s.Source.Connection.Files {
					if f == "" {
						return keyed(http.StatusBadRequest, PipeConfigInvalid, map[string]any{"reason": "empty csv file path", "stream": s.Name})
					}
				}
			}
		}
	}
	return nil
}

// validateReferences requires every reference table to be a declared stream
// table and every referenced local column to be mapped. flag/cascade modes
// require the FK graph, so an empty reference set is rejected for them.
func validateReferences(def PipeDefinition, streams []StreamDef) error {
	tables := map[string]StreamDef{}
	for _, s := range streams {
		tables[s.Mapping.Target.Table] = s
	}
	for _, s := range streams {
		if s.Orphans == OrphansFlag || s.Orphans == OrphansCascade {
			if len(s.Mapping.References) == 0 {
				return keyed(http.StatusBadRequest, PipeConfigInvalid, map[string]any{"reason": "orphans flag/cascade requires references", "stream": s.Name})
			}
		}
		for _, ref := range s.Mapping.References {
			if _, ok := tables[ref.Table]; !ok {
				return keyed(http.StatusBadRequest, PipeConfigInvalid, map[string]any{"reason": "reference.table is not a stream table", "stream": s.Name, "table": ref.Table})
			}
			if !isValidIdentifier(ref.Key) {
				return keyed(http.StatusBadRequest, PipeConfigInvalid, map[string]any{"reason": "invalid reference key", "stream": s.Name, "key": ref.Key})
			}
			mapped := false
			for _, m := range s.Mapping.Fields {
				if m.Local == ref.Key {
					mapped = true
				}
			}
			if !mapped {
				return keyed(http.StatusBadRequest, PipeConfigInvalid, map[string]any{"reason": "reference key is not a mapped column", "stream": s.Name, "key": ref.Key})
			}
		}
	}
	return nil
}

// validatePseudonym enforces the join-safety guardrails: fields must be
// declared stream.field pairs, domains need a key, and join keys may only use
// the deterministic hash strategy.
func validatePseudonym(def PipeDefinition, streams []StreamDef) error {
	fields := map[string]StreamDef{}
	joinKeys := map[string]bool{}
	for _, s := range streams {
		for _, f := range s.Schema.Fields {
			fields[s.Name+"."+f.Name] = s
		}
		for _, ref := range s.Mapping.References {
			joinKeys[s.Name+"."+ref.Key] = true
			// The referenced parent identity is a join key on the parent too.
			if parent, ok := streamByTable(streams, ref.Table); ok {
				_, local := identityColumns(def.StreamDefinition(parent))
				for _, col := range local {
					joinKeys[parent.Name+"."+col] = true
				}
			}
		}
	}
	seen := map[string]bool{}
	for _, d := range def.Policy.Pseudonym {
		if d.Name == "" || d.KeyRef == "" || len(d.Fields) == 0 {
			return keyed(http.StatusBadRequest, PipeConfigInvalid, map[string]any{"reason": "pseudonym domain requires name, keyRef and fields"})
		}
		if seen[d.Name] {
			return keyed(http.StatusBadRequest, PipeConfigInvalid, map[string]any{"reason": "duplicate pseudonym domain", "domain": d.Name})
		}
		seen[d.Name] = true
		for _, f := range d.Fields {
			if _, ok := fields[f]; !ok {
				return keyed(http.StatusBadRequest, PipeConfigInvalid, map[string]any{"reason": "pseudonym field is not a declared stream.field", "field": f})
			}
		}
	}
	for _, s := range streams {
		for _, stage := range s.Pipeline.Stages {
			if stage.Type != "anonymize" {
				continue
			}
			for _, f := range stage.Fields {
				if !joinKeys[s.Name+"."+f.Name] {
					continue
				}
				if f.Strategy != "hash" || f.KeyRef == "" {
					return keyed(http.StatusBadRequest, PipeConfigInvalid, map[string]any{
						"reason": "join keys may only use deterministic hash anonymization with a keyRef",
						"field":  s.Name + "." + f.Name,
					})
				}
			}
		}
	}
	return nil
}

func streamByTable(streams []StreamDef, table string) (StreamDef, bool) {
	for _, s := range streams {
		if s.Mapping.Target.Table == table {
			return s, true
		}
	}
	return StreamDef{}, false
}

// validateOnePolicy checks pipe-level policy values that do not belong to a
// single stream's validation view.
func validateOnePolicy(p Policy) error {
	switch p.Retry.Backoff {
	case "", "exponential", "linear", "fixed":
	default:
		return keyed(http.StatusBadRequest, PipeConfigInvalid, map[string]any{"reason": "unknown retry.backoff", "backoff": p.Retry.Backoff})
	}
	if p.Retry.MaxAttempts < 0 {
		return keyed(http.StatusBadRequest, PipeConfigInvalid, map[string]any{"reason": "retry.maxAttempts must be >= 0"})
	}
	return nil
}

// validateOne enforces the single-source contract on one stream view.
func validateOne(def PipeDefinition) error {
	if def.Version != 1 {
		return keyed(http.StatusBadRequest, PipeConfigInvalid, map[string]any{"reason": "unsupported version", "version": def.Version})
	}
	if def.Name == "" {
		return keyed(http.StatusBadRequest, PipeConfigInvalid, map[string]any{"reason": "name is required"})
	}

	// Source type
	switch def.Source.Type {
	case SourceREST, SourceDB, SourceCSV:
	default:
		return keyed(http.StatusBadRequest, PipeConfigInvalid, map[string]any{"reason": "unknown source type", "type": def.Source.Type})
	}

	// Source type-specific required fields
	switch def.Source.Type {
	case SourceREST:
		if def.Source.Connection.BaseURL == "" {
			return keyed(http.StatusBadRequest, PipeConfigInvalid, map[string]any{"reason": "rest requires connection.baseUrl"})
		}
		if err := validateAuth(def.Source.Auth); err != nil {
			return err
		}
		if def.Source.Pull.Resource == "" {
			return keyed(http.StatusBadRequest, PipeConfigInvalid, map[string]any{"reason": "rest requires pull.resource"})
		}
	case SourceDB:
		if def.Source.Connection.Driver == "" {
			return keyed(http.StatusBadRequest, PipeConfigInvalid, map[string]any{"reason": "db requires connection.driver"})
		}
		if def.Source.Connection.DSNRef == "" && def.Source.Connection.Host == "" {
			return keyed(http.StatusBadRequest, PipeConfigInvalid, map[string]any{"reason": "db requires connection.dsnRef or host"})
		}
		if def.Source.Pull.Query == "" && def.Source.Pull.Table == "" {
			return keyed(http.StatusBadRequest, PipeConfigInvalid, map[string]any{"reason": "db requires pull.query or pull.table"})
		}
	case SourceCSV:
		if (def.Source.Connection.Bucket == "" || def.Source.Connection.Key == "") &&
			def.Source.Connection.Path == "" && len(def.Source.Connection.Files) == 0 {
			return keyed(http.StatusBadRequest, PipeConfigInvalid, map[string]any{"reason": "csv requires connection.bucket+key, path, or files"})
		}
	}

	if err := validatePagination(def.Source.Pull.Pagination); err != nil {
		return err
	}

	// Schema
	if len(def.Schema.Fields) == 0 {
		return keyed(http.StatusBadRequest, PipeConfigInvalid, map[string]any{"reason": "schema.fields is empty"})
	}
	schemaByName := map[string]Field{}
	naturalCount := 0
	for _, f := range def.Schema.Fields {
		if f.Name == "" {
			return keyed(http.StatusBadRequest, PipeConfigInvalid, map[string]any{"reason": "schema field name required"})
		}
		if !knownFieldTypes[f.Type] {
			return keyed(http.StatusBadRequest, PipeConfigInvalid, map[string]any{"reason": "unknown field type", "field": f.Name, "type": f.Type})
		}
		if f.Type == "enum" && len(f.Values) == 0 {
			return keyed(http.StatusBadRequest, PipeConfigInvalid, map[string]any{"reason": "enum requires values", "field": f.Name})
		}
		if _, dup := schemaByName[f.Name]; dup {
			return keyed(http.StatusBadRequest, PipeConfigInvalid, map[string]any{"reason": "duplicate schema field", "field": f.Name})
		}
		schemaByName[f.Name] = f
		if f.Key == "natural" {
			naturalCount++
		}
	}
	if naturalCount != 1 {
		return keyed(http.StatusBadRequest, PipeConfigInvalid, map[string]any{"reason": "exactly one schema field must be key: natural", "found": naturalCount})
	}

	// Mapping
	if def.Mapping.Target.Table == "" {
		return keyed(http.StatusBadRequest, PipeConfigInvalid, map[string]any{"reason": "mapping.target.table required"})
	}
	if !isValidIdentifier(def.Mapping.Target.Table) {
		return keyed(http.StatusBadRequest, PipeConfigInvalid, map[string]any{"reason": "invalid table name", "table": def.Mapping.Target.Table})
	}

	remoteCols := def.Mapping.Identity.RemoteColumns()
	localCols := def.Mapping.Identity.LocalColumns()
	grouped := hasGroupStage(def.Pipeline)
	if !grouped {
		if len(remoteCols) == 0 || len(localCols) == 0 {
			return keyed(http.StatusBadRequest, PipeConfigInvalid, map[string]any{"reason": "identity.remote and identity.local required"})
		}
		if len(remoteCols) != len(localCols) {
			return keyed(http.StatusBadRequest, PipeConfigInvalid, map[string]any{"reason": "identity.remote and local must have the same length"})
		}
		for i, name := range remoteCols {
			idField, ok := schemaByName[name]
			if !ok {
				return keyed(http.StatusBadRequest, PipeConfigInvalid, map[string]any{"reason": "identity.remote not in schema", "remote": name})
			}
			if idField.Key != "natural" {
				return keyed(http.StatusBadRequest, PipeConfigInvalid, map[string]any{"reason": "identity.remote must be key: natural", "remote": name})
			}
			if !isValidIdentifier(localCols[i]) {
				return keyed(http.StatusBadRequest, PipeConfigInvalid, map[string]any{"reason": "invalid identity.local", "local": localCols[i]})
			}
		}
	}

	// Stage-produced fields (derive names, aggregate names) join the schema
	// namespace so mapping can reference them.
	mappingFields := map[string]Field{}
	for name, field := range schemaByName {
		mappingFields[name] = field
	}
	for _, stage := range def.Pipeline.Stages {
		for _, agg := range stage.Aggregates {
			mappingFields[agg.Name] = Field{Name: agg.Name, Type: "float"}
		}
		if stage.Type == "derive" {
			mappingFields[stage.Name] = Field{Name: stage.Name, Type: "string"}
		}
	}

	localNames := map[string]bool{}
	for _, m := range def.Mapping.Fields {
		if len(m.Remote) == 0 || m.Local == "" {
			return keyed(http.StatusBadRequest, PipeConfigInvalid, map[string]any{"reason": "field map requires remote and local"})
		}
		for _, name := range m.Remote {
			if _, ok := mappingFields[name]; !ok {
				return keyed(http.StatusBadRequest, PipeConfigInvalid, map[string]any{"reason": "field map remote not in schema", "remote": name})
			}
		}
		if !isValidIdentifier(m.Local) {
			return keyed(http.StatusBadRequest, PipeConfigInvalid, map[string]any{"reason": "invalid local column name", "local": m.Local})
		}
		if localNames[m.Local] {
			return keyed(http.StatusBadRequest, PipeConfigInvalid, map[string]any{"reason": "duplicate local column", "local": m.Local})
		}
		localNames[m.Local] = true
		if !knownFieldTypes[m.Type] {
			return keyed(http.StatusBadRequest, PipeConfigInvalid, map[string]any{"reason": "unknown mapping type", "local": m.Local, "type": m.Type})
		}
		if m.Transform != "" {
			name, _, err := parseTransform(m.Transform)
			if err != nil {
				return keyed(http.StatusBadRequest, PipeConfigInvalid, map[string]any{"reason": "invalid transform", "local": m.Local, "transform": m.Transform})
			}
			if len(m.Remote) > 1 && !multiValueTransform(name) {
				return keyed(http.StatusBadRequest, PipeConfigInvalid, map[string]any{"reason": "transform does not accept multiple fields", "local": m.Local, "transform": m.Transform})
			}
		} else if len(m.Remote) > 1 {
			return keyed(http.StatusBadRequest, PipeConfigInvalid, map[string]any{"reason": "multiple remote fields require a transform", "local": m.Local})
		}
	}
	if !grouped {
		for _, name := range localCols {
			if !localNames[name] {
				return keyed(http.StatusBadRequest, PipeConfigInvalid, map[string]any{"reason": "identity.local must be one of the mapped fields", "local": name})
			}
		}
	}

	if err := validatePipeline(def, schemaByName, localNames); err != nil {
		return err
	}

	// Policy
	switch def.Policy.Retry.Backoff {
	case "", "exponential", "linear", "fixed":
	default:
		return keyed(http.StatusBadRequest, PipeConfigInvalid, map[string]any{"reason": "unknown retry.backoff", "backoff": def.Policy.Retry.Backoff})
	}
	if def.Policy.Retry.MaxAttempts < 0 {
		return keyed(http.StatusBadRequest, PipeConfigInvalid, map[string]any{"reason": "retry.maxAttempts must be >= 0"})
	}

	return nil
}

// validateAuth checks the credential fields the selected auth type actually uses, so
// e.g. OAuth2 (clientId/clientSecretRef/tokenUrl) and mTLS (certRef/keyRef) are not
// forced to declare a meaningless ref.
func validateAuth(a *AuthConfig) error {
	if a == nil || a.Type == "" {
		return keyed(http.StatusBadRequest, PipeConfigInvalid, map[string]any{"reason": "rest requires auth.type"})
	}
	switch a.Type {
	case "basic", "bearer", "apikey", "hmac":
		if a.Ref == "" {
			return keyed(http.StatusBadRequest, PipeConfigInvalid, map[string]any{"reason": "auth type requires ref", "type": a.Type})
		}
	case "oauth2-client-credentials":
		if a.ClientID == "" || a.ClientSecretRef == "" || a.TokenURL == "" {
			return keyed(http.StatusBadRequest, PipeConfigInvalid, map[string]any{"reason": "oauth2 requires clientId, clientSecretRef and tokenUrl"})
		}
	case "mtls":
		if a.CertRef == "" || a.KeyRef == "" {
			return keyed(http.StatusBadRequest, PipeConfigInvalid, map[string]any{"reason": "mtls requires certRef and keyRef"})
		}
	default:
		return keyed(http.StatusBadRequest, PipeConfigInvalid, map[string]any{"reason": "unknown auth type", "type": a.Type})
	}
	return nil
}

func validatePagination(p string) error {
	switch p {
	case "", PaginationOffset, PaginationCursor, PaginationPage, PaginationNone:
		return nil
	default:
		return keyed(http.StatusBadRequest, PipeConfigInvalid, map[string]any{"reason": "unknown pagination", "pagination": p})
	}
}

// isValidIdentifier rejects any column/table name that is not a safe SQL identifier,
// so config-supplied identifiers can never inject SQL.
func isValidIdentifier(s string) bool {
	if s == "" {
		return false
	}
	for i, r := range s {
		if r == '_' || (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') {
			continue
		}
		if i > 0 && r >= '0' && r <= '9' {
			continue
		}
		return false
	}
	return true
}

func (def PipeDefinition) String() string {
	return fmt.Sprintf("pipe/%s(v%d)", def.Name, def.Version)
}

// schemaFieldSet returns the set of schema field names (used for strict-unknown checks).
func (def PipeDefinition) schemaFieldSet() map[string]bool {
	set := map[string]bool{}
	for _, f := range def.Schema.Fields {
		set[f.Name] = true
	}
	return set
}

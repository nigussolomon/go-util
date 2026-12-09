package gopipe

import "fmt"

// PipeDefinition is the uploadable description of a read-only data pipe. It is
// authored in YAML (primary) or JSON and validated strictly before a run.
type PipeDefinition struct {
	Version     int      `yaml:"version" json:"version"`
	Name        string   `yaml:"name" json:"name"`
	Description string   `yaml:"description" json:"description"`
	Source      Source   `yaml:"source" json:"source"`
	Schema      Schema   `yaml:"schema" json:"schema"`
	Mapping     Mapping  `yaml:"mapping" json:"mapping"`
	Policy      Policy   `yaml:"policy" json:"policy"`
	Pipeline    Pipeline `yaml:"pipeline" json:"pipeline"`

	// Streams is the multi-source form of a pipe. When empty, the legacy
	// source/schema/mapping fields above describe one implicit stream.
	Streams []StreamDef `yaml:"streams" json:"streams"`
}

// StreamDef is one ingress point of a pipe, landing into one table in the
// pipe's namespace. A nil Policy inherits the pipe-level policy.
type StreamDef struct {
	Name     string   `yaml:"name" json:"name"`
	Source   Source   `yaml:"source" json:"source"`
	Schema   Schema   `yaml:"schema" json:"schema"`
	Mapping  Mapping  `yaml:"mapping" json:"mapping"`
	Policy   *Policy  `yaml:"policy" json:"policy"`
	Pipeline Pipeline `yaml:"pipeline" json:"pipeline"`
	// Orphans controls what happens when a parent filter/dedupe removes a row
	// referenced by this stream: tolerate | flag | cascade (default tolerate).
	Orphans string `yaml:"orphans" json:"orphans"`
}

// EffectiveStreams returns the streams to run. Legacy single-source definitions
// are treated as one implicit stream so existing pipes run unchanged.
func (def PipeDefinition) EffectiveStreams() []StreamDef {
	if len(def.Streams) > 0 {
		return def.Streams
	}
	return []StreamDef{{
		Name: def.Name, Source: def.Source, Schema: def.Schema,
		Mapping: def.Mapping, Policy: &def.Policy, Pipeline: def.Pipeline,
	}}
}

// ExpandedStreams expands CSV streams in split mode into one stream per file.
func (def PipeDefinition) ExpandedStreams() []StreamDef {
	base := def.EffectiveStreams()
	out := make([]StreamDef, 0, len(base))
	for _, s := range base {
		if s.Source.Type == SourceCSV && s.Source.Connection.Mode == CSVSplit && len(s.Source.Connection.Files) > 0 {
			for i, file := range s.Source.Connection.Files {
				child := s
				child.Name = fmt.Sprintf("%s_%d", s.Name, i+1)
				child.Source.Connection.Path = file
				child.Source.Connection.Files = nil
				child.Source.Connection.Mode = ""
				child.Mapping.Target.Table = fmt.Sprintf("%s_%d", s.Mapping.Target.Table, i+1)
				out = append(out, child)
			}
			continue
		}
		out = append(out, s)
	}
	return out
}

// EffectivePolicy resolves a stream's policy, inheriting pipe-level values when
// the stream does not declare its own.
func (def PipeDefinition) EffectivePolicy(s StreamDef) Policy {
	if s.Policy != nil {
		return *s.Policy
	}
	return def.Policy
}

// StreamDefinition builds a single-stream view used by validation and the run
// loop, so all existing per-source logic is reused unchanged.
func (def PipeDefinition) StreamDefinition(s StreamDef) PipeDefinition {
	return PipeDefinition{
		Version:  def.Version,
		Name:     def.Name + "." + s.Name,
		Source:   s.Source,
		Schema:   s.Schema,
		Mapping:  s.Mapping,
		Policy:   def.EffectivePolicy(s),
		Pipeline: s.Pipeline,
	}
}

// Reference declares a foreign-key link from this stream's local column Key to
// another stream's table. ParentKey defaults to the parent table's identity.
type Reference struct {
	Table     string `yaml:"table" json:"table"`
	Key       string `yaml:"key" json:"key"`
	ParentKey string `yaml:"parentKey" json:"parentKey"`
}

// PseudonymDomain binds one key to fields (stream.field) across tables. The same
// value in any field of a domain hashes to the same output, preserving joins.
type PseudonymDomain struct {
	Name   string   `yaml:"name" json:"name"`
	KeyRef string   `yaml:"keyRef" json:"keyRef"`
	Fields []string `yaml:"fields" json:"fields"`
}

// Source describes where records come from and how to authenticate.
type Source struct {
	// Type is one of: rest | db | csv.
	Type       string           `yaml:"type" json:"type"`
	Auth       *AuthConfig      `yaml:"auth" json:"auth"`
	Connection ConnectionConfig `yaml:"connection" json:"connection"`
	Pull       PullConfig       `yaml:"pull" json:"pull"`
}

// AuthConfig configures per-system authentication. Credentials are always
// referenced, never inlined; the Secrets resolver materializes them.
type AuthConfig struct {
	Ref string `yaml:"ref" json:"ref"` // generic secret ref (apikey/bearer/basic password)

	// Type is one of: mtls | hmac | oauth2-client-credentials | apikey | bearer | basic.
	Type string `yaml:"type" json:"type"`

	// basic
	Username string `yaml:"username" json:"username"`

	// oauth2-client-credentials
	ClientID        string `yaml:"clientId" json:"clientId"`
	ClientSecretRef string `yaml:"clientSecretRef" json:"clientSecretRef"`
	TokenURL        string `yaml:"tokenUrl" json:"tokenUrl"`
	Scope           string `yaml:"scope" json:"scope"`

	// apikey
	Header string `yaml:"header" json:"header"` // header carrying the key; default X-API-Key

	// hmac
	Algorithm   string `yaml:"algorithm" json:"algorithm"`   // default SHA256
	SignHeader  string `yaml:"signHeader" json:"signHeader"` // header carrying the signature
	TokenHeader string `yaml:"tokenHeader" json:"tokenHeader"`

	// mtls
	CertRef string `yaml:"certRef" json:"certRef"`
	KeyRef  string `yaml:"keyRef" json:"keyRef"`
	CARef   string `yaml:"caRef" json:"caRef"`
}

// ConnectionConfig carries type-specific connection settings. Only the fields
// relevant to Source.Type are read; the rest are ignored.
type ConnectionConfig struct {
	// rest
	BaseURL string `yaml:"baseUrl" json:"baseUrl"`
	// AllowedHosts is an optional SSRF egress allowlist. When non-empty, the REST
	// connector only connects to hosts listed here (fail-closed).
	AllowedHosts []string `yaml:"allowedHosts" json:"allowedHosts"`

	// db
	Driver  string `yaml:"driver" json:"driver"`
	DSNRef  string `yaml:"dsnRef" json:"dsnRef"`
	Host    string `yaml:"host" json:"host"`
	Port    int    `yaml:"port" json:"port"`
	DBName  string `yaml:"dbname" json:"dbname"`
	User    string `yaml:"user" json:"user"`
	PassRef string `yaml:"passRef" json:"passRef"`
	SSLMode string `yaml:"sslMode" json:"sslMode"`

	// csv
	Bucket string `yaml:"bucket" json:"bucket"`
	Key    string `yaml:"key" json:"key"`
	Path   string `yaml:"path" json:"path"`
	// Files lists multiple CSV paths/objects. Mode union concatenates them into
	// one table; mode split expands them into one table per file.
	Files     []string `yaml:"files" json:"files"`
	Mode      string   `yaml:"mode" json:"mode"`
	Delimiter string   `yaml:"delimiter" json:"delimiter"`
	HasHeader bool     `yaml:"hasHeader" json:"hasHeader"`
	Encoding  string   `yaml:"encoding" json:"encoding"`
}

// PullConfig controls how records are fetched.
type PullConfig struct {
	Resource   string `yaml:"resource" json:"resource"`     // rest endpoint
	Query      string `yaml:"query" json:"query"`           // db SQL (parameterized) or table
	Table      string `yaml:"table" json:"table"`           // db table
	Pagination string `yaml:"pagination" json:"pagination"` // offset | cursor | page | none
	PageSize   int    `yaml:"pageSize" json:"pageSize"`
	// CursorHeader / CursorField tell the REST connector where to read the
	// next-page token for pagination: cursor. Header wins; defaults are
	// X-Next-Cursor and next_cursor (also nextCursor/cursor).
	CursorHeader string `yaml:"cursorHeader" json:"cursorHeader"`
	CursorField  string `yaml:"cursorField" json:"cursorField"`
	// RecordsPath / TotalField use dotted paths (e.g. "data.items", "data.total")
	// for enveloped REST responses. Empty values use the default candidates.
	RecordsPath string             `yaml:"recordsPath" json:"recordsPath"`
	TotalField  string             `yaml:"totalField" json:"totalField"`
	Incremental *IncrementalConfig `yaml:"incremental" json:"incremental"` // reserved; ignored in v1
}

// IncrementalConfig is the (currently reserved) delta-read config.
type IncrementalConfig struct {
	Field string `yaml:"field" json:"field"`
}

// Schema enumerates the expected remote fields and their types.
type Schema struct {
	Fields []Field `yaml:"fields" json:"fields"`
}

// Field is one column of the remote schema.
type Field struct {
	Name      string   `yaml:"name" json:"name"`
	Type      string   `yaml:"type" json:"type"` // string|text|integer|decimal|float|boolean|date|datetime|time|uuid|enum|json|binary
	Required  bool     `yaml:"required" json:"required"`
	Key       string   `yaml:"key" json:"key"` // "" | natural
	Precision int      `yaml:"precision" json:"precision"`
	Scale     int      `yaml:"scale" json:"scale"`
	Values    []string `yaml:"values" json:"values"` // enum
	Format    string   `yaml:"format" json:"format"` // datetime format
}

// Mapping maps the remote schema onto local landing columns.
type Mapping struct {
	Target              SinkTarget     `yaml:"target" json:"target"`
	Identity            IdentityConfig `yaml:"identity" json:"identity"`
	Fields              []FieldMap     `yaml:"fields" json:"fields"`
	StrictUnknownFields bool           `yaml:"strictUnknownFields" json:"strictUnknownFields"`
	// References declares this table's foreign keys, used for orphan handling
	// and read-time joins.
	References []Reference `yaml:"references" json:"references"`
}

// SinkTarget is the landing table.
type SinkTarget struct {
	Table string `yaml:"table" json:"table"`
}

// IdentityConfig links the remote natural key to the local identity column(s).
type IdentityConfig struct {
	Remote FieldRef `yaml:"remote" json:"remote"`
	Local  FieldRef `yaml:"local" json:"local"`
}

func (c IdentityConfig) LocalColumns() []string  { return []string(c.Local) }
func (c IdentityConfig) RemoteColumns() []string { return []string(c.Remote) }

// FieldMap is one remote→local field mapping plus an optional transform.
type FieldMap struct {
	Remote    FieldRef `yaml:"remote" json:"remote"` // one remote field, or several combined by the transform
	Local     string   `yaml:"local" json:"local"`
	Type      string   `yaml:"type" json:"type"` // target column type
	Transform string   `yaml:"transform" json:"transform"`
}

// Policy bundles security, audit, and retry behavior.
type Policy struct {
	Encryption EncryptionPolicy  `yaml:"encryption" json:"encryption"`
	Audit      AuditPolicy       `yaml:"audit" json:"audit"`
	Retry      RetryPolicy       `yaml:"retry" json:"retry"`
	Pseudonym  []PseudonymDomain `yaml:"pseudonym" json:"pseudonym"`
}

// EncryptionPolicy selects columns encrypted at rest (AES-GCM).
type EncryptionPolicy struct {
	KeyRef string   `yaml:"keyRef" json:"keyRef"`
	Fields []string `yaml:"fields" json:"fields"`
}

// AuditPolicy controls the audit ledger.
type AuditPolicy struct {
	RecordLevelSuccess bool `yaml:"recordLevelSuccess" json:"recordLevelSuccess"`
	// Pointer so unset defaults to ON; explicit false opts into plaintext.
	HashIdentifiers *bool  `yaml:"hashIdentifiers" json:"hashIdentifiers"`
	HashKeyRef      string `yaml:"hashKeyRef" json:"hashKeyRef"`
}

// ShouldHashIdentifiers reports whether the audit ledger should hash identifiers.
// Hashing is ON by default; an explicit false is required to disable it.
func (p AuditPolicy) ShouldHashIdentifiers() bool {
	return p.HashIdentifiers == nil || *p.HashIdentifiers
}

// RetryPolicy controls transient-failure retries.
type RetryPolicy struct {
	MaxAttempts int    `yaml:"maxAttempts" json:"maxAttempts"`
	Backoff     string `yaml:"backoff" json:"backoff"` // exponential | linear | fixed
}

// Known source/type/pagination constants.
const (
	SourceREST = "rest"
	SourceDB   = "db"
	SourceCSV  = "csv"

	PaginationOffset = "offset"
	PaginationCursor = "cursor"
	PaginationPage   = "page"
	PaginationNone   = "none"

	CSVUnion = "union"
	CSVSplit = "split"

	OrphansTolerate = "tolerate"
	OrphansFlag     = "flag"
	OrphansCascade  = "cascade"
)

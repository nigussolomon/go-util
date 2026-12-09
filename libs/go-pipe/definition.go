package gopipe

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
	Bucket    string `yaml:"bucket" json:"bucket"`
	Key       string `yaml:"key" json:"key"`
	Path      string `yaml:"path" json:"path"`
	Delimiter string `yaml:"delimiter" json:"delimiter"`
	HasHeader bool   `yaml:"hasHeader" json:"hasHeader"`
	Encoding  string `yaml:"encoding" json:"encoding"`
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
	Encryption EncryptionPolicy `yaml:"encryption" json:"encryption"`
	Audit      AuditPolicy      `yaml:"audit" json:"audit"`
	Retry      RetryPolicy      `yaml:"retry" json:"retry"`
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
)

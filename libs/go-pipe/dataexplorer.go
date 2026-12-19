package gopipe

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"time"

	"gorm.io/gorm"
)

// TableInfo / ColumnInfo / QueryResult are the read-only views returned by the
// data explorer. No view ever exposes pipe definitions or secrets.
type TableInfo struct {
	Name          string `json:"name"`
	EstimatedRows int64  `json:"estimatedRows"`
}

type ColumnInfo struct {
	Name       string `json:"name"`
	Type       string `json:"type"`
	Nullable   bool   `json:"nullable"`
	PrimaryKey bool   `json:"primaryKey"`
}

type QueryResult struct {
	Columns   []string `json:"columns"`
	Rows      [][]any  `json:"rows"`
	RowCount  int      `json:"rowCount"`
	Truncated bool     `json:"truncated"`
	Duration  string   `json:"duration"`
}

var (
	identRE      = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
	dangerousSQL = func() []*regexp.Regexp {
		words := []string{
			"INSERT", "UPDATE", "DELETE", "DROP", "ALTER", "CREATE", "TRUNCATE",
			"MERGE", "GRANT", "REVOKE", "ATTACH", "DETACH", "VACUUM", "COPY",
			"CALL", "DO", "SET", "RESET", "PRAGMA", "REPLACE", "UPSERT",
			"BEGIN", "COMMIT", "ROLLBACK", "SAVEPOINT", "LOAD_EXTENSION",
			"READFILE", "WRITEFILE",
		}
		out := make([]*regexp.Regexp, 0, len(words))
		for _, w := range words {
			out = append(out, regexp.MustCompile(`\b`+w+`\b`))
		}
		return out
	}()
)

// dataExplorer reads the disposable data plane through database/sql.
type dataExplorer struct {
	db      *sql.DB
	dialect string
	maxRows int
	ns      *namespace // nil/root means the legacy shared data plane
}

func newDataExplorer(gdb *gorm.DB) (*dataExplorer, error) {
	db, err := gdb.DB()
	if err != nil {
		return nil, err
	}
	return &dataExplorer{db: db, dialect: gdb.Dialector.Name(), maxRows: 10000}, nil
}

// forPipe scopes reads to one pipe's namespace. Each pipe's SQLite namespace is
// a separate database handle, so unqualified names already resolve correctly.
func (d *dataExplorer) forPipe(ns *namespace) (*dataExplorer, error) {
	if ns == nil {
		return d, nil
	}
	db, err := ns.db.DB()
	if err != nil {
		return nil, err
	}
	return &dataExplorer{db: db, dialect: ns.dialect, maxRows: d.maxRows, ns: ns}, nil
}

// query runs a statement in a read-only transaction where supported, falling back
// to a plain query for drivers that do not implement sql.TxOptions.ReadOnly.
func (d *dataExplorer) query(ctx context.Context, statement string, args ...any) (*sql.Rows, func(), error) {
	tx, err := d.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err == nil {
		rows, qerr := tx.QueryContext(ctx, statement, args...)
		if qerr != nil {
			_ = tx.Rollback()
			return nil, func() {}, qerr
		}
		return rows, func() { _ = tx.Rollback() }, nil
	}
	rows, err := d.db.QueryContext(ctx, statement, args...)
	if err != nil {
		return nil, func() {}, err
	}
	return rows, func() {}, nil
}

func quoteIdent(name string) string {
	return `"` + strings.ReplaceAll(name, `"`, `""`) + `"`
}

// checkReadOnlySQL normalizes a user query and rejects anything that is not a single
// SELECT (optionally with WITH CTEs). This is layer one; read-only transactions are
// layer two.
func checkReadOnlySQL(raw string) (string, error) {
	statement := strings.TrimSpace(stripSQLComments(raw))
	statement = strings.TrimSpace(strings.TrimSuffix(statement, ";"))
	if statement == "" {
		return "", keyed(http.StatusBadRequest, PipeQueryRejected, map[string]any{"reason": "empty query"})
	}
	masked, ok := maskSQLLiterals(statement)
	if !ok {
		return "", keyed(http.StatusBadRequest, PipeQueryRejected, map[string]any{"reason": "unterminated string literal"})
	}
	if strings.Contains(masked, ";") {
		return "", keyed(http.StatusBadRequest, PipeQueryRejected, map[string]any{"reason": "multiple statements are not allowed"})
	}
	upper := strings.ToUpper(masked)
	if !strings.HasPrefix(upper, "SELECT") && !strings.HasPrefix(upper, "WITH") {
		return "", keyed(http.StatusBadRequest, PipeQueryRejected, map[string]any{"reason": "only SELECT statements are allowed"})
	}
	if strings.HasPrefix(upper, "WITH") && !strings.Contains(upper, "SELECT") {
		return "", keyed(http.StatusBadRequest, PipeQueryRejected, map[string]any{"reason": "WITH requires a SELECT"})
	}
	for _, re := range dangerousSQL {
		if re.MatchString(upper) {
			return "", keyed(http.StatusBadRequest, PipeQueryRejected, map[string]any{"reason": "query contains a forbidden keyword"})
		}
	}
	return statement, nil
}

func isSQLIdentStart(b byte) bool {
	return (b >= 'A' && b <= 'Z') || (b >= 'a' && b <= 'z') || b == '_'
}

func isSQLIdentPart(b byte) bool {
	return isSQLIdentStart(b) || (b >= '0' && b <= '9')
}

func isEscapeStringStart(s string, pos int) bool {
	if pos+1 >= len(s) {
		return false
	}
	if (s[pos] != 'E' && s[pos] != 'e') || s[pos+1] != '\'' {
		return false
	}
	return pos == 0 || !isSQLIdentPart(s[pos-1])
}

func matchDollarTag(s string, pos int) (string, bool) {
	if pos >= len(s) || s[pos] != '$' {
		return "", false
	}
	j := pos + 1
	if j < len(s) && s[j] == '$' {
		return "$$", true
	}
	if j >= len(s) || !isSQLIdentStart(s[j]) {
		return "", false
	}
	j++
	for j < len(s) && isSQLIdentPart(s[j]) {
		j++
	}
	if j < len(s) && s[j] == '$' {
		return s[pos : j+1], true
	}
	return "", false
}

// stripSQLComments removes -- and /* */ comments while preserving single-quoted
// string literals, PostgreSQL E'...' escape strings, dollar-quoted strings, and
// double-quoted identifiers verbatim.
func stripSQLComments(s string) string {
	var out strings.Builder
	out.Grow(len(s))
	for i := 0; i < len(s); {
		if isEscapeStringStart(s, i) {
			out.WriteByte(s[i])
			out.WriteByte(s[i+1])
			i += 2
			for i < len(s) {
				if s[i] == '\\' {
					out.WriteByte(s[i])
					if i+1 < len(s) {
						out.WriteByte(s[i+1])
						i += 2
						continue
					}
					i++
					break
				}
				out.WriteByte(s[i])
				if s[i] == '\'' {
					if i+1 < len(s) && s[i+1] == '\'' {
						out.WriteByte(s[i+1])
						i += 2
						continue
					}
					i++
					break
				}
				i++
			}
			continue
		}
		if tag, ok := matchDollarTag(s, i); ok {
			out.WriteString(tag)
			i += len(tag)
			if end := strings.Index(s[i:], tag); end >= 0 {
				out.WriteString(s[i : i+end+len(tag)])
				i += end + len(tag)
			} else {
				out.WriteString(s[i:])
				i = len(s)
			}
			continue
		}
		if s[i] == '\'' || s[i] == '"' {
			quote := s[i]
			out.WriteByte(quote)
			i++
			for i < len(s) {
				out.WriteByte(s[i])
				if s[i] == quote {
					if i+1 < len(s) && s[i+1] == quote {
						out.WriteByte(s[i+1])
						i += 2
						continue
					}
					i++
					break
				}
				i++
			}
			continue
		}
		if i+1 < len(s) && s[i] == '-' && s[i+1] == '-' {
			out.WriteByte(' ')
			i += 2
			for i < len(s) && s[i] != '\n' {
				i++
			}
			continue
		}
		if i+1 < len(s) && s[i] == '/' && s[i+1] == '*' {
			out.WriteByte(' ')
			i += 2
			for i+1 < len(s) && !(s[i] == '*' && s[i+1] == '/') {
				i++
			}
			if i+1 < len(s) {
				i += 2
			} else {
				i = len(s)
			}
			continue
		}
		out.WriteByte(s[i])
		i++
	}
	return out.String()
}

// maskSQLLiterals replaces the contents of string literals (standard '...',
// PostgreSQL E'...' escape strings, and $$...$$ / $tag$...$tag$ dollar-quoted
// strings) with empty quotes so keyword and semicolon checks ignore data values,
// while skipping double-quoted identifiers consistently. It returns false if any
// quoted literal or identifier is unterminated.
func maskSQLLiterals(s string) (string, bool) {
	var out strings.Builder
	out.Grow(len(s))
	for i := 0; i < len(s); {
		if isEscapeStringStart(s, i) {
			out.WriteString("''")
			i += 2
			closed := false
			for i < len(s) {
				if s[i] == '\\' {
					if i+1 >= len(s) {
						return "", false
					}
					i += 2
					continue
				}
				if s[i] == '\'' {
					if i+1 < len(s) && s[i+1] == '\'' {
						i += 2
						continue
					}
					i++
					closed = true
					break
				}
				i++
			}
			if !closed {
				return "", false
			}
			continue
		}
		if tag, ok := matchDollarTag(s, i); ok {
			i += len(tag)
			end := strings.Index(s[i:], tag)
			if end < 0 {
				return "", false
			}
			out.WriteString("''")
			i += end + len(tag)
			continue
		}
		if s[i] == '"' {
			out.WriteByte('"')
			i++
			closed := false
			for i < len(s) {
				out.WriteByte(s[i])
				if s[i] == '"' {
					if i+1 < len(s) && s[i+1] == '"' {
						out.WriteByte(s[i+1])
						i += 2
						continue
					}
					i++
					closed = true
					break
				}
				i++
			}
			if !closed {
				return "", false
			}
			continue
		}
		if s[i] == '\'' {
			out.WriteString("''")
			i++
			closed := false
			for i < len(s) {
				if s[i] == '\'' {
					if i+1 < len(s) && s[i+1] == '\'' {
						i += 2
						continue
					}
					i++
					closed = true
					break
				}
				i++
			}
			if !closed {
				return "", false
			}
			continue
		}
		out.WriteByte(s[i])
		i++
	}
	return out.String(), true
}

func (d *dataExplorer) ListTables(ctx context.Context) ([]TableInfo, error) {
	if d.dialect == "postgres" || d.dialect == "pgx" {
		if out, err := d.listTablesPostgresEstimated(ctx); err == nil {
			return out, nil
		}
	}
	schema := d.schemaName()
	statement := `SELECT name FROM sqlite_master WHERE type='table' AND name NOT LIKE 'sqlite_%' ORDER BY name`
	var args []any
	if d.dialect != "sqlite" {
		statement = `SELECT table_name FROM information_schema.tables WHERE table_schema = $1 ORDER BY table_name`
		args = []any{schema}
	}
	rows, done, err := d.query(ctx, statement, args...)
	if err != nil {
		return nil, err
	}
	var names []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			rows.Close()
			done()
			return nil, err
		}
		names = append(names, name)
	}
	err = rows.Err()
	rows.Close()
	done()
	if err != nil {
		return nil, err
	}

	out := make([]TableInfo, 0, len(names))
	for _, name := range names {
		info := TableInfo{Name: name}
		var countStatement string
		if d.dialect == "sqlite" {
			countStatement = fmt.Sprintf(`SELECT COUNT(*) FROM %s`, quoteIdent(name))
		} else if d.ns != nil && d.ns.schema != "" {
			countStatement = fmt.Sprintf(`SELECT COUNT(*) FROM %s`, d.ns.table(name))
		} else {
			countStatement = fmt.Sprintf(`SELECT COUNT(*) FROM %s.%s`, quoteIdent(schema), quoteIdent(name))
		}
		crows, cdone, err := d.query(ctx, countStatement)
		if err != nil {
			return nil, err
		}
		if crows.Next() {
			_ = crows.Scan(&info.EstimatedRows)
		}
		crows.Close()
		cdone()
		out = append(out, info)
	}
	return out, nil
}

func (d *dataExplorer) listTablesPostgresEstimated(ctx context.Context) ([]TableInfo, error) {
	const q = `SELECT t.table_name, GREATEST(COALESCE(c.reltuples, 0), 0)::bigint
FROM information_schema.tables t
LEFT JOIN pg_namespace n ON n.nspname = t.table_schema
LEFT JOIN pg_class c ON c.relnamespace = n.oid AND c.relname = t.table_name AND c.relkind IN ('r', 'p', 'v', 'm')
WHERE t.table_schema = $1
ORDER BY t.table_name`
	rows, done, err := d.query(ctx, q, d.schemaName())
	if err != nil {
		return nil, err
	}
	defer done()
	defer rows.Close()
	out := make([]TableInfo, 0)
	for rows.Next() {
		var info TableInfo
		if err := rows.Scan(&info.Name, &info.EstimatedRows); err != nil {
			return nil, err
		}
		out = append(out, info)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

func (d *dataExplorer) TableSchema(ctx context.Context, table string) ([]ColumnInfo, error) {
	if !identRE.MatchString(table) {
		return nil, keyed(http.StatusBadRequest, PipeQueryRejected, map[string]any{"reason": "invalid table name"})
	}
	if d.dialect == "sqlite" {
		rows, done, err := d.query(ctx, fmt.Sprintf(`PRAGMA table_info(%s)`, quoteIdent(table)))
		if err != nil {
			return nil, err
		}
		defer done()
		defer rows.Close()
		out := make([]ColumnInfo, 0)
		for rows.Next() {
			var cid, notNull, pk int
			var name, typ string
			var dflt any
			if err := rows.Scan(&cid, &name, &typ, &notNull, &dflt, &pk); err != nil {
				return nil, err
			}
			out = append(out, ColumnInfo{Name: name, Type: typ, Nullable: notNull == 0, PrimaryKey: pk > 0})
		}
		return out, nil
	}
	rows, done, err := d.query(ctx,
		`SELECT column_name, data_type, is_nullable FROM information_schema.columns WHERE table_schema=`+d.schemaLiteral()+` AND table_name=$1 ORDER BY ordinal_position`, table)
	if err != nil {
		return nil, err
	}
	defer done()
	defer rows.Close()
	out := make([]ColumnInfo, 0)
	for rows.Next() {
		var name, typ, nullable string
		if err := rows.Scan(&name, &typ, &nullable); err != nil {
			return nil, err
		}
		out = append(out, ColumnInfo{Name: name, Type: typ, Nullable: nullable == "YES"})
	}
	return out, nil
}

func (d *dataExplorer) Rows(ctx context.Context, table string, limit, offset int, orderBy, order string) (QueryResult, error) {
	if !identRE.MatchString(table) {
		return QueryResult{}, keyed(http.StatusBadRequest, PipeQueryRejected, map[string]any{"reason": "invalid table name"})
	}
	if limit <= 0 || limit > d.maxRows {
		limit = 100
	}
	if offset < 0 {
		offset = 0
	}
	order = strings.ToUpper(order)
	if order != "DESC" {
		order = "ASC"
	}
	target := quoteIdent(table)
	if d.dialect != "sqlite" && d.ns != nil && d.ns.schema != "" {
		target = d.ns.table(table)
	}
	statement := fmt.Sprintf(`SELECT * FROM %s`, target)
	if identRE.MatchString(orderBy) {
		statement += fmt.Sprintf(` ORDER BY %s %s`, quoteIdent(orderBy), order)
	}
	if d.dialect != "sqlite" {
		statement += ` LIMIT $1 OFFSET $2`
	} else {
		statement += ` LIMIT ? OFFSET ?`
	}
	return d.execute(ctx, statement, limit, offset)
}

func (d *dataExplorer) RunQuery(ctx context.Context, raw string) (QueryResult, error) {
	statement, err := checkReadOnlySQL(raw)
	if err != nil {
		return QueryResult{}, err
	}
	return d.execute(ctx, statement)
}

func (d *dataExplorer) execute(ctx context.Context, statement string, args ...any) (QueryResult, error) {
	started := time.Now()
	rows, done, err := d.query(ctx, statement, args...)
	if err != nil {
		return QueryResult{}, keyed(http.StatusInternalServerError, PipeQueryFailed, map[string]any{"reason": "query failed"})
	}
	defer done()
	defer rows.Close()

	cols, err := rows.Columns()
	if err != nil {
		return QueryResult{}, err
	}
	result := QueryResult{Columns: cols, Rows: [][]any{}}
	for rows.Next() {
		if len(result.Rows) >= d.maxRows {
			result.Truncated = true
			break
		}
		values := make([]any, len(cols))
		ptrs := make([]any, len(cols))
		for i := range values {
			ptrs[i] = &values[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			return QueryResult{}, err
		}
		row := make([]any, len(values))
		for i, v := range values {
			row[i] = sqlValue(v)
		}
		result.Rows = append(result.Rows, row)
	}
	result.RowCount = len(result.Rows)
	result.Duration = time.Since(started).String()
	return result, nil
}

func sqlValue(v any) any {
	if b, ok := v.([]byte); ok {
		return string(b)
	}
	return v
}

func (d *dataExplorer) schemaName() string {
	if d.ns != nil && d.ns.schema != "" {
		return d.ns.schema
	}
	return "public"
}

func (d *dataExplorer) schemaLiteral() string {
	return quoteLiteral(d.schemaName())
}

// quoteLiteral quotes a value for inclusion in a fixed, server-built SQL string.
func quoteLiteral(s string) string {
	return "'" + strings.ReplaceAll(s, "'", "''") + "'"
}

// auditDataQuery records the action and a hash of the query, never the query text
// or result values.
func (e *Engine) auditDataQuery(ctx context.Context, action, fingerprint string) {
	newAuditor(e.auditSink, true, nil).Record(ctx, action, "data", fingerprint, http.StatusOK)
}

func queryFingerprint(statement string) string {
	sum := sha256.Sum256([]byte(statement))
	return hex.EncodeToString(sum[:])
}

package gopipe

import (
	"bytes"
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	goerror "github.com/nigussolomon/go-util/libs/go-error"
	"gorm.io/gorm"
)

// --- 1. Namespace cache, uncached Drop, Close -------------------------------

func TestNamespaceCachePreservesSchema(t *testing.T) {
	root := newDB(t, "root")
	m := newNamespaceManager(root, "", true)
	m.dialect = "postgres"
	m.dbs[namespaceKey("p1")] = &namespace{id: "p1", db: root, schema: "pipe_p1", dialect: "postgres"}

	ns, err := m.For(context.Background(), "p1")
	if err != nil {
		t.Fatal(err)
	}
	if ns.schema != "pipe_p1" {
		t.Fatalf("expected cached schema pipe_p1, got %q", ns.schema)
	}
	// Mutating the returned copy must not corrupt the cache entry.
	ns.schema = "corrupted"
	ns2, err := m.For(context.Background(), "p1")
	if err != nil {
		t.Fatal(err)
	}
	if ns2.schema != "pipe_p1" {
		t.Fatalf("cache entry mutated: got %q", ns2.schema)
	}
}

func TestNamespaceDropUncachedSQLiteAndIdempotent(t *testing.T) {
	dir := t.TempDir()
	root := newDB(t, "root")
	m := newNamespaceManager(root, dir, true)

	// Create a file simulating a namespace left behind before a restart.
	filePath := filepath.Join(dir, "pipe_ghost.db")
	if err := os.WriteFile(filePath, []byte("stub"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := m.Drop(context.Background(), "ghost"); err != nil {
		t.Fatalf("drop uncached file: %v", err)
	}
	if _, err := os.Stat(filePath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected uncached sqlite file removed, stat err=%v", err)
	}
	// Dropping again (missing file) must succeed cleanly.
	if err := m.Drop(context.Background(), "ghost"); err != nil {
		t.Fatalf("idempotent drop failed: %v", err)
	}
}

func TestNamespaceCloseClosesSQLiteHandlesNotRoot(t *testing.T) {
	root := newDB(t, "root")
	child := newDB(t, "child")
	m := newNamespaceManager(root, "", true)
	m.dbs["child"] = &namespace{id: "child", db: child, dialect: "sqlite"}
	m.dbs["rootref"] = &namespace{id: "rootref", db: root, dialect: "sqlite"}

	if err := m.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	childSQL, _ := child.DB()
	if err := childSQL.Ping(); err == nil {
		t.Fatal("expected cached sqlite child DB to be closed")
	}
	rootSQL, _ := root.DB()
	if err := rootSQL.Ping(); err != nil {
		t.Fatalf("root DB must NOT be closed: %v", err)
	}
}

func TestEngineCloseClosesNamespaces(t *testing.T) {
	eng, err := New(Options{
		DataDB: newDB(t, "data"), ControlDB: newDB(t, "control"),
		AuditSink: &captureSink{}, Secrets: fakeSecrets{},
		Namespaces: true, NamespaceDir: t.TempDir(),
	})
	if err != nil {
		t.Fatal(err)
	}
	ns, err := eng.namespaces.For(context.Background(), "pipe-1")
	if err != nil {
		t.Fatal(err)
	}
	if err := eng.Close(); err != nil {
		t.Fatalf("Engine.Close: %v", err)
	}
	sqlDB, _ := ns.db.DB()
	if err := sqlDB.Ping(); err == nil {
		t.Fatal("expected Engine.Close to close namespace handle")
	}
}

// --- 2. Data Explorer Postgres compatibility & SQL lexer --------------------

func TestCheckReadOnlySQLStringLiteralsAndComments(t *testing.T) {
	good := []string{
		`SELECT '--' AS dash FROM t`,
		`SELECT '/*' AS block_start FROM t`,
		`SELECT '/* not a comment */' FROM t`,
		`SELECT * FROM orders WHERE status = 'DELETE'`,
		`SELECT * FROM orders WHERE note = 'it''s DROP time'`,
		`SELECT 'a;b' AS semi FROM t`,
		`SELECT * FROM accounts /* inline */ WHERE name = 'UPDATE' -- trailing`,
		`SELECT "status" FROM "orders" WHERE status = 'INSERT'`,
	}
	for _, raw := range good {
		got, err := checkReadOnlySQL(raw)
		if err != nil {
			t.Errorf("expected %q accepted, got %v", raw, err)
			continue
		}
		if strings.Contains(raw, `'--'`) && !strings.Contains(got, `'--'`) {
			t.Errorf("literal '--' was corrupted: %q -> %q", raw, got)
		}
		if strings.Contains(raw, `'/* not a comment */'`) && !strings.Contains(got, `'/* not a comment */'`) {
			t.Errorf("literal '/* ... */' was corrupted: %q -> %q", raw, got)
		}
		if strings.Contains(raw, `'DELETE'`) && !strings.Contains(got, `'DELETE'`) {
			t.Errorf("literal 'DELETE' was corrupted: %q -> %q", raw, got)
		}
	}

	bad := []string{
		`SELECT 'ok'; DROP TABLE accounts`,
		`SELECT 'unterminated`,
		`SELECT 'it''s ok' FROM t; DELETE FROM t`,
		`WITH d AS (DELETE FROM t RETURNING *) SELECT * FROM d`,
		`SELECT /* comment */ 1; SELECT 2`,
	}
	for _, raw := range bad {
		if _, err := checkReadOnlySQL(raw); err == nil {
			t.Errorf("expected %q rejected", raw)
		} else if app, ok := goerror.As(err); !ok || app.Key != PipeQueryRejected {
			t.Errorf("expected PipeQueryRejected for %q, got %v", raw, err)
		}
	}
}

type captureQuery struct {
	query string
	args  []any
}

type stubSQLConnector struct {
	mu      sync.Mutex
	queries []captureQuery
	handler func(query string, args []driver.NamedValue) (cols []string, rows [][]driver.Value, err error)
}

func (c *stubSQLConnector) Connect(context.Context) (driver.Conn, error) {
	return &stubSQLConn{parent: c}, nil
}
func (c *stubSQLConnector) Driver() driver.Driver { return stubSQLDriver{} }

type stubSQLDriver struct{}

func (stubSQLDriver) Open(string) (driver.Conn, error) { return nil, errors.New("unused") }

type stubSQLConn struct{ parent *stubSQLConnector }

func (c *stubSQLConn) Prepare(string) (driver.Stmt, error) { return nil, errors.New("unused") }
func (c *stubSQLConn) Close() error                        { return nil }
func (c *stubSQLConn) Begin() (driver.Tx, error)           { return stubSQLTx{}, nil }
func (c *stubSQLConn) BeginTx(context.Context, driver.TxOptions) (driver.Tx, error) {
	return stubSQLTx{}, nil
}
func (c *stubSQLConn) QueryContext(_ context.Context, query string, args []driver.NamedValue) (driver.Rows, error) {
	vals := make([]any, len(args))
	for i, a := range args {
		vals[i] = a.Value
	}
	c.parent.mu.Lock()
	c.parent.queries = append(c.parent.queries, captureQuery{query: query, args: vals})
	c.parent.mu.Unlock()
	cols, rows, err := c.parent.handler(query, args)
	if err != nil {
		return nil, err
	}
	return &stubSQLRows{cols: cols, rows: rows}, nil
}

type stubSQLTx struct{}

func (stubSQLTx) Commit() error   { return nil }
func (stubSQLTx) Rollback() error { return nil }

type stubSQLRows struct {
	cols []string
	rows [][]driver.Value
	idx  int
}

func (r *stubSQLRows) Columns() []string { return r.cols }
func (r *stubSQLRows) Close() error      { return nil }
func (r *stubSQLRows) Next(dest []driver.Value) error {
	if r.idx >= len(r.rows) {
		return io.EOF
	}
	copy(dest, r.rows[r.idx])
	r.idx++
	return nil
}

func TestDataExplorerPostgresDialect(t *testing.T) {
	connector := &stubSQLConnector{
		handler: func(query string, args []driver.NamedValue) ([]string, [][]driver.Value, error) {
			if strings.Contains(query, "pg_class") {
				return []string{"table_name", "estimated"}, [][]driver.Value{{"accounts", int64(42)}}, nil
			}
			return []string{"id"}, [][]driver.Value{{"a1"}}, nil
		},
	}
	db := sql.OpenDB(connector)
	defer db.Close()

	ex := &dataExplorer{
		db: db, dialect: "postgres", maxRows: 100,
		ns: &namespace{id: "p1", schema: "pipe_p1", dialect: "postgres"},
	}

	tables, err := ex.ListTables(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(tables) != 1 || tables[0].Name != "accounts" || tables[0].EstimatedRows != 42 {
		t.Fatalf("unexpected tables: %+v", tables)
	}
	if len(connector.queries) != 1 {
		t.Fatalf("expected single pg_class query (no COUNT(*) loop), got %d queries: %+v", len(connector.queries), connector.queries)
	}
	if !strings.Contains(connector.queries[0].query, "pg_class") ||
		len(connector.queries[0].args) != 1 || connector.queries[0].args[0] != "pipe_p1" {
		t.Fatalf("unexpected ListTables query: %+v", connector.queries[0])
	}

	if _, err := ex.Rows(context.Background(), "accounts", 15, 5, "id", "DESC"); err != nil {
		t.Fatal(err)
	}
	rowQ := connector.queries[len(connector.queries)-1]
	if !strings.Contains(rowQ.query, `LIMIT $1 OFFSET $2`) ||
		!strings.Contains(rowQ.query, `"pipe_p1"."accounts"`) {
		t.Fatalf("expected Postgres placeholders and schema qualification, got %q", rowQ.query)
	}
	if len(rowQ.args) != 2 || rowQ.args[0] != int64(15) || rowQ.args[1] != int64(5) {
		t.Fatalf("unexpected row args: %+v", rowQ.args)
	}
}

func TestDataExplorerPostgresListTablesFallback(t *testing.T) {
	connector := &stubSQLConnector{
		handler: func(query string, args []driver.NamedValue) ([]string, [][]driver.Value, error) {
			if strings.Contains(query, "pg_class") {
				return nil, nil, errors.New("pg_class unavailable")
			}
			if strings.Contains(query, "information_schema.tables") {
				return []string{"table_name"}, [][]driver.Value{{"orders"}}, nil
			}
			if strings.Contains(query, "COUNT(*)") {
				return []string{"count"}, [][]driver.Value{{int64(7)}}, nil
			}
			return nil, nil, fmt.Errorf("unexpected query: %s", query)
		},
	}
	db := sql.OpenDB(connector)
	defer db.Close()

	ex := &dataExplorer{
		db: db, dialect: "postgres", maxRows: 100,
		ns: &namespace{id: "p1", schema: "pipe_p1", dialect: "postgres"},
	}
	tables, err := ex.ListTables(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(tables) != 1 || tables[0].Name != "orders" || tables[0].EstimatedRows != 7 {
		t.Fatalf("unexpected fallback tables: %+v", tables)
	}
	if len(connector.queries) < 2 || !strings.Contains(connector.queries[1].query, "table_schema = $1") ||
		connector.queries[1].args[0] != "pipe_p1" {
		t.Fatalf("fallback did not filter by schema $1: %+v", connector.queries)
	}
}

// --- 3. Connectors: cancel guards, SSRF redirect, libpq quoting -------------

func TestRESTConnectorBlocksDisallowedRedirect(t *testing.T) {
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `[{"id":"secret"}]`)
	}))
	defer target.Close()

	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.URL+"/leak", http.StatusFound)
	}))
	defer srv.Close()

	u, err := url.Parse(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	doc := strings.Replace(tRest, "__BASE__", srv.URL, 1)
	def := mustParse(t, doc)
	def.Source.Connection.AllowedHosts = []string{u.Host}

	conn, err := NewConnector(def, fakeSecrets{"secret:TOKEN": "tok"})
	if err != nil {
		t.Fatalf("NewConnector should accept allowed base host: %v", err)
	}
	defer conn.Close(context.Background())

	if err := conn.TestConnection(context.Background()); err == nil {
		t.Fatal("expected redirect to disallowed host to be blocked")
	}
	ch, err := conn.Read(context.Background(), ReadRequest{PageSize: 10})
	if err != nil {
		t.Fatal(err)
	}
	batch := <-ch
	if batch.Err == nil {
		t.Fatal("expected Read to fail on disallowed redirect")
	}
}

func TestRESTConnectorCancelReleasesProducer(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `[{"id":"1"},{"id":"2"}]`)
	}))
	defer srv.Close()

	doc := strings.Replace(tRest, "__BASE__", srv.URL, 1)
	def := mustParse(t, doc)
	conn, err := NewConnector(def, fakeSecrets{"secret:TOKEN": "tok"})
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(context.Background())

	ctx, cancel := context.WithCancel(context.Background())
	ch, err := conn.Read(ctx, ReadRequest{PageSize: 1})
	if err != nil {
		t.Fatal(err)
	}
	// Cancel without draining the channel; producer goroutine must exit and close ch.
	cancel()
	select {
	case _, ok := <-ch:
		if ok {
			// Wait for channel close on next read.
			select {
			case <-ch:
			case <-time.After(2 * time.Second):
				t.Fatal("REST producer goroutine leaked after ctx cancel")
			}
		}
	case <-time.After(2 * time.Second):
		t.Fatal("REST producer goroutine blocked on send after ctx cancel")
	}
}

type trackingCloser struct {
	io.Reader
	closed atomic.Bool
}

func (tc *trackingCloser) Close() error {
	tc.closed.Store(true)
	return nil
}

func TestCSVConnectorCancelClosesHandleAndExits(t *testing.T) {
	var opened atomic.Int32
	var body *trackingCloser
	c := &csvConnector{
		delimiter: ',',
		hasHeader: true,
		pageSize:  1,
		openers: []func(context.Context) (io.ReadCloser, error){
			func(context.Context) (io.ReadCloser, error) {
				n := opened.Add(1)
				if n == 1 {
					return io.NopCloser(strings.NewReader("id,name\n")), nil
				}
				body = &trackingCloser{Reader: strings.NewReader("id,name\n1,Ann\n2,Bob\n3,Cara\n")}
				return body, nil
			},
		},
	}

	ctx, cancel := context.WithCancel(context.Background())
	ch, err := c.Read(ctx, ReadRequest{PageSize: 1})
	if err != nil {
		t.Fatal(err)
	}
	// Wait briefly so producer reaches the blocked send on ch, then cancel without reading.
	time.Sleep(50 * time.Millisecond)
	cancel()
	select {
	case <-ch:
	case <-time.After(2 * time.Second):
		t.Fatal("CSV producer goroutine blocked on send after ctx cancel")
	}
	if body != nil && !body.closed.Load() {
		t.Fatal("expected CSV reader handle to be closed on cancel")
	}
}

func TestQuoteLibpqValue(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"plain", `'plain'`},
		{"with space", `'with space'`},
		{"p'ass sslmode=disable", `'p\'ass sslmode=disable'`},
		{`back\slash'`, `'back\\slash\''`},
	}
	for _, tc := range cases {
		if got := quoteLibpqValue(tc.in); got != tc.want {
			t.Errorf("quoteLibpqValue(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

// --- 4. Orphan handling: 0 parents & >999 parents ---------------------------

func TestHandleOrphansZeroAndManyParents(t *testing.T) {
	def := PipeDefinition{
		Name: "orphan-test",
		Streams: []StreamDef{
			{
				Name: "profile",
				Mapping: Mapping{
					Target:   SinkTarget{Table: "profile"},
					Identity: IdentityConfig{Local: FieldRef{"id"}},
					Fields:   []FieldMap{{Remote: FieldRef{"id"}, Local: "id", Type: "string"}},
				},
			},
			{
				Name:    "order",
				Orphans: OrphansCascade,
				Mapping: Mapping{
					Target:     SinkTarget{Table: "order"},
					Identity:   IdentityConfig{Local: FieldRef{"id"}},
					Fields:     []FieldMap{{Remote: FieldRef{"id"}, Local: "id", Type: "string"}, {Remote: FieldRef{"profile_id"}, Local: "profile_id", Type: "string"}},
					References: []Reference{{Table: "profile", Key: "profile_id"}},
				},
			},
		},
	}

	t.Run("cascade_zero_parents", func(t *testing.T) {
		db := newDB(t, "orphan-zero")
		db.Exec(`CREATE TABLE "profile" ("id" TEXT PRIMARY KEY)`)
		db.Exec(`CREATE TABLE "order" ("id" TEXT PRIMARY KEY, "profile_id" TEXT)`)
		db.Exec(`INSERT INTO "order" VALUES ('o1', 'p1'), ('o2', 'p2')`)
		eng := &Engine{opts: Options{DataDB: db}, auditSink: &captureSink{}}
		q := newQuarantine(db)
		_ = q.ensure(context.Background())

		if err := eng.handleOrphans(context.Background(), rootNamespace(db), def, def.Streams, q, "pipe1", "run1", newAuditor(eng.auditSink, true, nil)); err != nil {
			t.Fatalf("handleOrphans with 0 parents failed: %v", err)
		}
		var n int64
		db.Table("order").Count(&n)
		if n != 0 {
			t.Fatalf("expected all child rows deleted when 0 parents exist, got %d", n)
		}
	})

	t.Run("cascade_over_999_parents", func(t *testing.T) {
		db := newDB(t, "orphan-many")
		db.Exec(`CREATE TABLE "profile" ("id" TEXT PRIMARY KEY)`)
		db.Exec(`CREATE TABLE "order" ("id" TEXT PRIMARY KEY, "profile_id" TEXT)`)
		tx := db.Begin()
		for i := 0; i < 1200; i++ {
			tx.Exec(`INSERT INTO "profile" VALUES (?)`, fmt.Sprintf("p-%d", i))
		}
		tx.Exec(`INSERT INTO "order" VALUES ('valid', 'p-1199'), ('orphan', 'missing')`)
		tx.Commit()

		eng := &Engine{opts: Options{DataDB: db}, auditSink: &captureSink{}}
		q := newQuarantine(db)
		_ = q.ensure(context.Background())
		if err := eng.handleOrphans(context.Background(), rootNamespace(db), def, def.Streams, q, "pipe1", "run1", newAuditor(eng.auditSink, true, nil)); err != nil {
			t.Fatalf("handleOrphans with 1200 parents failed: %v", err)
		}
		var n int64
		db.Table("order").Count(&n)
		if n != 1 {
			t.Fatalf("expected 1 valid order kept, got %d", n)
		}
	})

	t.Run("flag_zero_and_many_parents", func(t *testing.T) {
		flagDef := def
		flagDef.Streams = []StreamDef{def.Streams[0], def.Streams[1]}
		flagDef.Streams[1].Orphans = OrphansFlag

		db := newDB(t, "orphan-flag")
		db.Exec(`CREATE TABLE "profile" ("id" TEXT PRIMARY KEY)`)
		db.Exec(`CREATE TABLE "order" ("id" TEXT PRIMARY KEY, "profile_id" TEXT)`)
		tx := db.Begin()
		for i := 0; i < 1100; i++ {
			tx.Exec(`INSERT INTO "profile" VALUES (?)`, fmt.Sprintf("p-%d", i))
		}
		tx.Exec(`INSERT INTO "order" VALUES ('valid', 'p-10'), ('orphan', 'missing')`)
		tx.Commit()

		eng := &Engine{opts: Options{DataDB: db}, auditSink: &captureSink{}}
		q := newQuarantine(db)
		_ = q.ensure(context.Background())
		if err := eng.handleOrphans(context.Background(), rootNamespace(db), flagDef, flagDef.Streams, q, "pipe1", "run1", newAuditor(eng.auditSink, true, nil)); err != nil {
			t.Fatalf("handleOrphans flag with 1100 parents failed: %v", err)
		}
		var qn int64
		db.Model(&quarantineRow{}).Where("reason = ?", "orphaned_reference").Count(&qn)
		if qn != 1 {
			t.Fatalf("expected 1 flagged orphan, got %d", qn)
		}
	})
}

// --- 5. Routes & security ---------------------------------------------------

func TestExplorerForRejectsNonExistentPipeWithoutCreatingNamespace(t *testing.T) {
	gin.SetMode(gin.TestMode)
	nsDir := t.TempDir()
	eng, err := New(Options{
		DataDB: newDB(t, "data"), ControlDB: newDB(t, "control"),
		AuditSink: &captureSink{}, Secrets: fakeSecrets{},
		Namespaces: true, NamespaceDir: nsDir,
		Controller: &ControllerOptions{Path: "pipes"},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer eng.Close()

	r := gin.New()
	eng.RegisterRoutes(r.Group("/"), RouteOptions{})

	w := httptest.NewRecorder()
	req, _ := http.NewRequest(http.MethodGet, "/data/tables?pipeId=does-not-exist", nil)
	r.ServeHTTP(w, req)
	if w.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for unknown pipeId, got %d %s", w.Code, w.Body.String())
	}
	if entries := eng.namespaces.List(); len(entries) != 0 {
		t.Fatalf("namespace created for non-existent pipe: %v", entries)
	}
	dirEntries, _ := os.ReadDir(nsDir)
	if len(dirEntries) != 0 {
		t.Fatalf("namespace file created for non-existent pipe: %v", dirEntries)
	}
}

func TestMaxUploadBytesAppliedAcrossMutations(t *testing.T) {
	gin.SetMode(gin.TestMode)
	eng, err := New(Options{
		DataDB: newDB(t, "data"), ControlDB: newDB(t, "control"),
		AuditSink: &captureSink{}, Secrets: fakeSecrets{"secret:PIPE_SECRET_KEY": "k"},
		Controller: &ControllerOptions{Path: "pipes"}, MaxUploadBytes: 16,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer eng.Close()

	r := gin.New()
	eng.RegisterRoutes(r.Group("/"), RouteOptions{})
	big := bytes.Repeat([]byte("a"), 64)

	cases := []struct {
		method string
		path   string
	}{
		{http.MethodPut, "/pipes/p1/definition"},
		{http.MethodPost, "/data/query"},
		{http.MethodPost, "/projects"},
		{http.MethodPut, "/projects/proj1"},
		{http.MethodPut, "/pipes/p1/project"},
	}
	for _, tc := range cases {
		w := httptest.NewRecorder()
		req, _ := http.NewRequest(tc.method, tc.path, bytes.NewReader(big))
		r.ServeHTTP(w, req)
		if w.Code != http.StatusRequestEntityTooLarge {
			t.Errorf("%s %s: expected 413, got %d (%s)", tc.method, tc.path, w.Code, w.Body.String())
		}
	}

	// Secret handler checks pipe existence before reading body, so register one.
	def := mustParse(t, validYAML)
	pipe, err := eng.Register(context.Background(), def)
	if err != nil {
		t.Fatal(err)
	}
	w := httptest.NewRecorder()
	req, _ := http.NewRequest(http.MethodPut, "/pipes/"+pipe.ID+"/secrets/K", bytes.NewReader(big))
	r.ServeHTTP(w, req)
	if w.Code != http.StatusRequestEntityTooLarge {
		t.Errorf("PUT secret: expected 413, got %d (%s)", w.Code, w.Body.String())
	}
}

// --- 6. Performance: AEAD cache, batched upserts, grouped project list ------

type countingSecrets struct {
	calls atomic.Int32
	vals  map[string]string
}

func (c *countingSecrets) Get(_ context.Context, ref string) ([]byte, error) {
	c.calls.Add(1)
	if v, ok := c.vals[ref]; ok {
		return []byte(v), nil
	}
	return nil, errors.New("missing")
}

func TestSinkCachesAEADAndUpsertBatch(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "sink.db")), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	def := PipeDefinition{
		Mapping: Mapping{
			Target:   SinkTarget{Table: "secrets_land"},
			Identity: IdentityConfig{Local: FieldRef{"id"}},
			Fields: []FieldMap{
				{Remote: FieldRef{"id"}, Local: "id", Type: "string"},
				{Remote: FieldRef{"ssn"}, Local: "ssn", Type: "string"},
			},
		},
		Policy: Policy{Encryption: EncryptionPolicy{Fields: []string{"ssn"}, KeyRef: "secret:ENC"}},
	}
	cs := &countingSecrets{vals: map[string]string{"secret:ENC": "super-secret-key"}}
	sk := newSink(db, def, cs, "pipe-1", nil)
	if err := sk.EnsureTable(context.Background()); err != nil {
		t.Fatal(err)
	}

	items := []upsertItem{
		{row: map[string]any{"id": "1", "ssn": "111"}, idVal: "1", extID: "1"},
		{row: map[string]any{"id": "2", "ssn": "222"}, idVal: "2", extID: "2"},
		{row: map[string]any{"id": "3", "ssn": "333"}, idVal: "3", extID: "3"},
	}
	written, failures := sk.UpsertBatch(context.Background(), items)
	if len(written) != 3 || len(failures) != 0 {
		t.Fatalf("written=%v failures=%v", written, failures)
	}
	if cs.calls.Load() != 1 || sk.aead == nil {
		t.Fatalf("expected AEAD cached with 1 secret lookup, calls=%d aead=%v", cs.calls.Load(), sk.aead)
	}
	var count int64
	db.Table("secrets_land").Count(&count)
	if count != 3 {
		t.Fatalf("expected 3 landed rows, got %d", count)
	}
	var idCount int64
	db.Model(&identityMapRow{}).Count(&idCount)
	if idCount != 3 {
		t.Fatalf("expected 3 identity map rows, got %d", idCount)
	}

	// An invalid column in one item must not drop valid siblings.
	mixed := []upsertItem{
		{row: map[string]any{"id": "4", "ssn": "444"}, idVal: "4", extID: "4"},
		{row: map[string]any{"id": "5", "bad col": "x"}, idVal: "5", extID: "5"},
	}
	written, failures = sk.UpsertBatch(context.Background(), mixed)
	if len(written) != 1 || written[0] != "4" || len(failures) != 1 || failures[0].extID != "5" {
		t.Fatalf("unexpected mixed result: written=%v failures=%v", written, failures)
	}
}

func TestSecretStoreCachesAEAD(t *testing.T) {
	db := newDB(t, "secrets")
	store, err := newSecretStore(db, []byte("master-key"))
	if err != nil {
		t.Fatal(err)
	}
	if store.aead == nil {
		t.Fatal("expected secretStore.aead initialized once in constructor")
	}
	firstAEAD := store.aead
	_ = store.Set("p1", "A", []byte("one"))
	_ = store.Set("p1", "B", []byte("two"))
	got, err := store.Get("p1", "B")
	if err != nil || string(got) != "two" {
		t.Fatalf("got=%q err=%v", got, err)
	}
	if store.aead != firstAEAD {
		t.Fatal("expected AEAD instance reused across Set/Get")
	}
}

func TestProjectStoreListGroupedCounts(t *testing.T) {
	eng, err := New(Options{
		DataDB: newDB(t, "data"), ControlDB: newDB(t, "control"),
		AuditSink: &captureSink{}, Secrets: fakeSecrets{},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer eng.Close()

	ctx := context.Background()
	pEmpty, err := eng.CreateProject(ctx, "Alpha", "", "")
	if err != nil {
		t.Fatal(err)
	}
	pTwo, err := eng.CreateProject(ctx, "Beta", "", "")
	if err != nil {
		t.Fatal(err)
	}
	def1 := mustParse(t, strings.Replace(validYAML, "name: demo", "name: pipe-a", 1))
	def2 := mustParse(t, strings.Replace(validYAML, "name: demo", "name: pipe-b", 1))
	pipe1, err := eng.Register(ctx, def1)
	if err != nil {
		t.Fatal(err)
	}
	pipe2, err := eng.Register(ctx, def2)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := eng.AssignPipe(ctx, pipe1.ID, pTwo.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := eng.AssignPipe(ctx, pipe2.ID, pTwo.ID); err != nil {
		t.Fatal(err)
	}

	list, err := eng.ListProjects(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 2 {
		t.Fatalf("expected 2 projects, got %+v", list)
	}
	if list[0].ID != pEmpty.ID || list[0].PipeCount != 0 {
		t.Fatalf("expected Alpha count 0, got %+v", list[0])
	}
	if list[1].ID != pTwo.ID || list[1].PipeCount != 2 {
		t.Fatalf("expected Beta count 2, got %+v", list[1])
	}
}

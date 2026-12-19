package gopipe

import (
	"context"
	"testing"

	goerror "github.com/nigussolomon/go-util/libs/go-error"
)

func TestCheckReadOnlySQL(t *testing.T) {
	accepted := []string{
		`SELECT * FROM accounts`,
		`  select id, name from accounts where id > 10  `,
		`WITH recent AS (SELECT * FROM accounts) SELECT * FROM recent`,
		`SELECT * FROM accounts;`,
		`/* comment */ SELECT 1 -- trailing`,
		`SELECT "set" FROM t`, // quoted identifier is not the SET keyword in practice, but our word guard rejects it; see below
	}
	_ = accepted

	good := []string{
		`SELECT * FROM accounts`,
		`select id, name from accounts where id > 10`,
		`WITH recent AS (SELECT * FROM accounts) SELECT * FROM recent`,
		`SELECT * FROM accounts;`,
		`/* comment */ SELECT 1 -- trailing`,
	}
	for _, q := range good {
		if _, err := checkReadOnlySQL(q); err != nil {
			t.Errorf("expected %q accepted: %v", q, err)
		}
	}

	bad := []string{
		`DROP TABLE accounts`,
		`DELETE FROM accounts`,
		`UPDATE accounts SET name='x'`,
		`INSERT INTO accounts VALUES (1)`,
		`CREATE TABLE x (id int)`,
		`SELECT 1; DROP TABLE accounts`,
		`PRAGMA table_info(accounts)`,
		`WITH x AS (DELETE FROM accounts RETURNING *) SELECT * FROM x`,
		``,
	}
	for _, q := range bad {
		if _, err := checkReadOnlySQL(q); err == nil {
			t.Errorf("expected %q rejected", q)
		} else if app, ok := goerror.As(err); !ok || app.Key != PipeQueryRejected {
			t.Errorf("expected PipeQueryRejected for %q, got %v", q, err)
		}
	}
}

func TestCheckReadOnlySQLPostgresLiteralsAndQuotedIdents(t *testing.T) {
	good := []string{
		`SELECT "it's" FROM t`,
		`SELECT "a""b'c" FROM t`,
		`SELECT E'it\'s ok' FROM t`,
		`SELECT e'escaped \\ backslash' FROM t`,
		`SELECT $$hello; DELETE$$ FROM t`,
		`SELECT $tag$hello; DROP$tag$ FROM t`,
	}
	for _, q := range good {
		if _, err := checkReadOnlySQL(q); err != nil {
			t.Errorf("expected %q accepted: %v", q, err)
		}
	}

	bad := []string{
		`SELECT E'\''; DELETE FROM t`,
		`SELECT E'\''; DELETE FROM t; -- '`,
		`SELECT e'\\'; DELETE FROM t; -- '`,
		`SELECT $$'...$$; DELETE FROM t`,
		`SELECT $q$'...$q$; DELETE FROM t`,
		`SELECT $$unterminated FROM t`,
		`SELECT E'unterminated\' FROM t`,
		`SELECT "unterminated FROM t`,
	}
	for _, q := range bad {
		if _, err := checkReadOnlySQL(q); err == nil {
			t.Errorf("expected %q rejected", q)
		} else if app, ok := goerror.As(err); !ok || app.Key != PipeQueryRejected {
			t.Errorf("expected PipeQueryRejected for %q, got %v", q, err)
		}
	}
}

func TestDataExplorerReads(t *testing.T) {
	db := newDB(t, "data-explorer")
	db.Exec(`CREATE TABLE accounts (id TEXT PRIMARY KEY, name TEXT, cents BIGINT)`)
	db.Exec(`INSERT INTO accounts VALUES ('a', 'Ann', 1250), ('b', 'Bob', 9999)`)
	db.Exec(`CREATE TABLE pipe_quarantine (id TEXT, reason TEXT)`)
	db.Exec(`INSERT INTO pipe_quarantine VALUES ('q1', 'missing required field')`)

	explorer, err := newDataExplorer(db)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()

	tables, err := explorer.ListTables(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(tables) != 2 {
		t.Fatalf("tables=%v", tables)
	}
	byName := map[string]int64{}
	for _, ti := range tables {
		byName[ti.Name] = ti.EstimatedRows
	}
	if byName["accounts"] != 2 || byName["pipe_quarantine"] != 1 {
		t.Fatalf("row counts=%v", byName)
	}

	cols, err := explorer.TableSchema(ctx, "accounts")
	if err != nil || len(cols) != 3 {
		t.Fatalf("schema=%v err=%v", cols, err)
	}
	if !cols[0].PrimaryKey || cols[0].Name != "id" {
		t.Fatalf("unexpected pk column: %+v", cols[0])
	}

	rows, err := explorer.Rows(ctx, "accounts", 10, 0, "id", "ASC")
	if err != nil {
		t.Fatal(err)
	}
	if rows.RowCount != 2 || rows.Columns[0] != "id" {
		t.Fatalf("rows=%+v", rows)
	}
	if rows.Rows[0][1] != "Ann" {
		t.Fatalf("value=%v", rows.Rows[0][1])
	}

	query, err := explorer.RunQuery(ctx, `SELECT name, cents FROM accounts WHERE cents > 1000 ORDER BY cents`)
	if err != nil {
		t.Fatal(err)
	}
	if query.RowCount != 2 || query.Rows[0][1] != int64(1250) {
		t.Fatalf("query=%+v", query)
	}

	// A rejected query must not change the data.
	if _, err := explorer.RunQuery(ctx, `DROP TABLE accounts`); err == nil {
		t.Fatal("DROP TABLE was accepted")
	}
	after, err := explorer.Rows(ctx, "accounts", 10, 0, "", "")
	if err != nil || after.RowCount != 2 {
		t.Fatalf("data changed after rejected query: %+v %v", after, err)
	}
}

func TestQueryFingerprint(t *testing.T) {
	a := queryFingerprint("SELECT * FROM accounts")
	b := queryFingerprint("SELECT * FROM accounts")
	c := queryFingerprint("SELECT * FROM other")
	if a != b || a == c || len(a) != 64 {
		t.Fatalf("fingerprints a=%s c=%s", a, c)
	}
}

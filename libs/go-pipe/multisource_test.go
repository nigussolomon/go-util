package gopipe

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func multiSourceDefinition(baseURL string) string {
	return fmt.Sprintf(`
version: 1
name: orders-domain
streams:
  - name: profile
    source:
      type: rest
      auth: {type: apikey, ref: secret:K, header: X-API-Key}
      connection: {baseUrl: %s}
      pull: {resource: /profiles, pagination: none}
    schema:
      fields:
        - {name: id, type: string, key: natural}
        - {name: name, type: string}
    mapping:
      target: {table: profile}
      identity: {remote: id, local: id}
      fields:
        - {remote: id, local: id, type: string}
        - {remote: name, local: name, type: string}
  - name: order
    source:
      type: rest
      auth: {type: apikey, ref: secret:K, header: X-API-Key}
      connection: {baseUrl: %s}
      pull: {resource: /orders, pagination: none}
    schema:
      fields:
        - {name: id, type: string, key: natural}
        - {name: profile_id, type: string}
    mapping:
      target: {table: order}
      identity: {remote: id, local: id}
      fields:
        - {remote: id, local: id, type: string}
        - {remote: profile_id, local: profile_id, type: string}
      references:
        - {table: profile, key: profile_id}
policy:
  pseudonym:
    - name: profile_id
      keyRef: secret:ANON_KEY
      fields: [profile.id, order.profile_id]
`, baseURL, baseURL)
}

func multiSourceServer(t *testing.T) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-API-Key") != "key" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/profiles":
			fmt.Fprint(w, `[{"id":"p1","name":"Ada"},{"id":"p2","name":"Grace"}]`)
		case "/orders":
			fmt.Fprint(w, `[{"id":"o1","profile_id":"p1"},{"id":"o2","profile_id":"p1"},{"id":"o3","profile_id":"p2"}]`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func multiSourceEngine(t *testing.T) (*Engine, string) {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "ns")
	eng, err := New(Options{
		DataDB: newDB(t, "data"), ControlDB: newDB(t, "control"),
		AuditSink: &captureSink{},
		Secrets: fakeSecrets{
			"secret:PIPE_SECRET_KEY": "bootstrap", "secret:K": "key", "secret:ANON_KEY": "anon-key",
		},
		Namespaces: true, NamespaceDir: dir,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = eng.Close() })
	return eng, dir
}

func TestMultiStreamRunAndPseudonymJoin(t *testing.T) {
	srv := multiSourceServer(t)
	eng, _ := multiSourceEngine(t)
	def, err := ParseDefinition([]byte(multiSourceDefinition(srv.URL)))
	if err != nil {
		t.Fatal(err)
	}
	if len(def.Streams) != 2 {
		t.Fatalf("streams=%d", len(def.Streams))
	}
	pipe, err := eng.Register(context.Background(), def)
	if err != nil {
		t.Fatal(err)
	}
	if err := eng.Enable(context.Background(), pipe.ID); err != nil {
		t.Fatal(err)
	}
	run, err := eng.Run(context.Background(), pipe.ID)
	if err != nil || run.Counts.Written != 5 {
		t.Fatalf("run: %+v %v", run, err)
	}

	ns, err := eng.namespaces.For(context.Background(), pipe.ID)
	if err != nil {
		t.Fatal(err)
	}
	ex, err := eng.data.forPipe(ns)
	if err != nil {
		t.Fatal(err)
	}

	// The join works after pseudonymization: both sides use the same key.
	result, err := ex.RunQuery(context.Background(),
		`SELECT p.name, COUNT(*) AS orders FROM profile p JOIN "order" o ON o.profile_id = p.id GROUP BY p.name ORDER BY p.name`)
	if err != nil {
		t.Fatal(err)
	}
	if result.RowCount != 2 || result.Rows[0][1] != int64(2) {
		t.Fatalf("join result: %+v", result)
	}

	// Raw identifiers never land.
	raw, err := ex.RunQuery(context.Background(), `SELECT id FROM profile`)
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range raw.Rows {
		if row[0] == "p1" || row[0] == "p2" {
			t.Fatalf("raw identifier landed: %v", row[0])
		}
	}
}

func TestMultiStreamValidation(t *testing.T) {
	base := multiSourceDefinition("http://localhost:1")
	// Round-trip through JSON (what the UI does) preserves streams.
	def, err := ParseDefinition([]byte(base))
	if err != nil {
		t.Fatal(err)
	}
	data, _ := json.Marshal(def)
	var copyDef PipeDefinition
	if err := json.Unmarshal(data, &copyDef); err != nil {
		t.Fatal(err)
	}
	if len(copyDef.Streams) != 2 || copyDef.Policy.Pseudonym[0].KeyRef != "secret:ANON_KEY" {
		t.Fatalf("round trip lost streams/pseudonym: %+v", copyDef)
	}

	bad := strings.Replace(base, "{table: profile, key: profile_id}", "{table: missing, key: profile_id}", 1)
	if _, err := ParseDefinition([]byte(bad)); err == nil {
		t.Fatal("reference to undeclared table should be rejected")
	}
	dup := strings.Replace(base, "- name: order", "- name: profile", 1)
	if _, err := ParseDefinition([]byte(dup)); err == nil {
		t.Fatal("duplicate stream name should be rejected")
	}
	badAnon := strings.Replace(base, "  - name: order\n", "  - name: order\n    pipeline:\n      stages:\n        - {type: anonymize, fields: [{name: profile_id, strategy: mask}]}\n", 1)
	if _, err := ParseDefinition([]byte(badAnon)); err == nil {
		t.Fatal("non-deterministic strategy on a join key should be rejected")
	}
}

func TestNamespaceIsolationAndDrop(t *testing.T) {
	eng, _ := multiSourceEngine(t)
	nsA, _ := eng.namespaces.For(context.Background(), "pipeA")
	nsB, _ := eng.namespaces.For(context.Background(), "pipeB")
	for _, ns := range []*namespace{nsA, nsB} {
		if err := ns.db.Exec(landingTableDDLIn(PipeDefinition{
			Mapping: Mapping{
				Target:   SinkTarget{Table: "shared"},
				Identity: IdentityConfig{Local: FieldRef{"id"}},
				Fields:   []FieldMap{{Remote: FieldRef{"id"}, Local: "id", Type: "string"}},
			},
		}, ns)).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := eng.namespaces.Drop(context.Background(), "pipeA"); err != nil {
		t.Fatal(err)
	}
	var count int64
	if err := nsB.db.Table("shared").Count(&count).Error; err != nil || count != 0 {
		t.Fatalf("drop of A affected B: count=%d err=%v", count, err)
	}
	if err := nsA.db.Table("shared").Count(&count).Error; err == nil {
		t.Fatal("table in dropped namespace still exists")
	}
}

func TestCSVUnionAndSplit(t *testing.T) {
	dir := t.TempDir()
	f1 := filepath.Join(dir, "a.csv")
	f2 := filepath.Join(dir, "b.csv")
	os.WriteFile(f1, []byte("id,name\na1,Ann\n"), 0o600)
	os.WriteFile(f2, []byte("id,name\nb1,Bob\n"), 0o600)

	for _, mode := range []string{CSVUnion, CSVSplit} {
		t.Run(mode, func(t *testing.T) {
			eng, _ := multiSourceEngine(t)
			table := "csv_" + mode
			doc := fmt.Sprintf(`
version: 1
name: csv-%s
streams:
  - name: items
    source:
      type: csv
      connection: {files: [%s, %s], mode: %s, hasHeader: true}
    schema:
      fields:
        - {name: id, type: string, key: natural}
        - {name: name, type: string}
    mapping:
      target: {table: %s}
      identity: {remote: id, local: id}
      fields:
        - {remote: id, local: id, type: string}
        - {remote: name, local: name, type: string}
`, mode, f1, f2, mode, table)
			def, err := ParseDefinition([]byte(doc))
			if err != nil {
				t.Fatal(err)
			}
			pipe, err := eng.Register(context.Background(), def)
			if err != nil {
				t.Fatal(err)
			}
			if err := eng.Enable(context.Background(), pipe.ID); err != nil {
				t.Fatal(err)
			}
			if _, err := eng.Run(context.Background(), pipe.ID); err != nil {
				t.Fatal(err)
			}
			ns, _ := eng.namespaces.For(context.Background(), pipe.ID)
			ex, _ := eng.data.forPipe(ns)
			if mode == CSVUnion {
				res, err := ex.RunQuery(context.Background(), `SELECT COUNT(*) FROM `+quoteIdent(table))
				if err != nil || res.Rows[0][0] != int64(2) {
					t.Fatalf("union: %+v %v", res, err)
				}
			} else {
				for _, suffix := range []string{"1", "2"} {
					res, err := ex.RunQuery(context.Background(), `SELECT COUNT(*) FROM `+quoteIdent(table+"_"+suffix))
					if err != nil || res.Rows[0][0] != int64(1) {
						t.Fatalf("split %s: %+v %v", suffix, res, err)
					}
				}
			}
		})
	}
}

func orphanDefinition(orphanMode, filterWhere string) string {
	return fmt.Sprintf(`
version: 1
name: orphan-%s
streams:
  - name: profile
    source: {type: rest, auth: {type: apikey, ref: secret:K, header: X-API-Key}, connection: {baseUrl: {BASE}}, pull: {resource: /profiles, pagination: none}}
    schema:
      fields: [{name: id, type: string, key: natural}, {name: name, type: string}]
    mapping:
      target: {table: profile}
      identity: {remote: id, local: id}
      fields: [{remote: id, local: id, type: string}, {remote: name, local: name, type: string}]
    pipeline:
      stages:
        - {type: filter, where: %s}
  - name: order
    orphans: %s
    source: {type: rest, auth: {type: apikey, ref: secret:K, header: X-API-Key}, connection: {baseUrl: {BASE}}, pull: {resource: /orders, pagination: none}}
    schema:
      fields: [{name: id, type: string, key: natural}, {name: profile_id, type: string}]
    mapping:
      target: {table: order}
      identity: {remote: id, local: id}
      fields: [{remote: id, local: id, type: string}, {remote: profile_id, local: profile_id, type: string}]
      references: [{table: profile, key: profile_id}]
`, orphanMode, filterWhere, orphanMode)
}

func TestOrphanFlagAndCascade(t *testing.T) {
	for _, mode := range []string{OrphansFlag, OrphansCascade} {
		t.Run(mode, func(t *testing.T) {
			srv := multiSourceServer(t)
			eng, _ := multiSourceEngine(t)
			doc := strings.ReplaceAll(orphanDefinition(mode, `id != "p1"`), "{BASE}", srv.URL)
			def, err := ParseDefinition([]byte(doc))
			if err != nil {
				t.Fatal(err)
			}
			pipe, err := eng.Register(context.Background(), def)
			if err != nil {
				t.Fatal(err)
			}
			if err := eng.Enable(context.Background(), pipe.ID); err != nil {
				t.Fatal(err)
			}
			if _, err := eng.Run(context.Background(), pipe.ID); err != nil {
				t.Fatal(err)
			}
			ns, _ := eng.namespaces.For(context.Background(), pipe.ID)
			ex, _ := eng.data.forPipe(ns)
			res, err := ex.RunQuery(context.Background(), `SELECT COUNT(*) FROM "order"`)
			if err != nil {
				t.Fatal(err)
			}
			if mode == OrphansCascade && res.Rows[0][0] != int64(1) {
				t.Fatalf("cascade should leave 1 valid order, got %v", res.Rows[0][0])
			}
			if mode == OrphansFlag && res.Rows[0][0] != int64(3) {
				t.Fatalf("flag should keep 3 orders, got %v", res.Rows[0][0])
			}
			if mode == OrphansFlag {
				var orphans int64
				eng.opts.DataDB.Model(&quarantineRow{}).Where("reason = ?", "orphaned_reference").Count(&orphans)
				if orphans < 1 {
					t.Fatalf("expected orphan quarantine rows, got %d", orphans)
				}
			}
		})
	}
}

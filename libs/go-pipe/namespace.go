package gopipe

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sync"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

// namespace is one pipe's isolated data-plane container. For SQLite it is a
// dedicated database handle (a file, or a shared-cache in-memory DB); for
// schema-based drivers it is a schema inside the root database.
type namespace struct {
	id      string
	db      *gorm.DB
	schema  string
	dialect string
}

// table renders a validated table name qualified with the namespace for raw SQL.
func (n *namespace) table(name string) string {
	if n.schema == "" {
		return quoteIdent(name)
	}
	return quoteIdent(n.schema) + "." + quoteIdent(name)
}

// gormTable renders a table name for GORM's Table() method, which applies its
// own quoting and would double-quote an already-quoted identifier.
func (n *namespace) gormTable(name string) string {
	if n.schema == "" {
		return name
	}
	return n.schema + "." + name
}

// rootNamespace is the legacy view: all tables live in the root data plane.
func rootNamespace(db *gorm.DB) *namespace {
	return &namespace{id: "", db: db, dialect: db.Dialector.Name()}
}

var nsSafe = regexp.MustCompile(`[^A-Za-z0-9_]`)

func namespaceKey(id string) string {
	key := nsSafe.ReplaceAllString(id, "_")
	if key == "" {
		key = "pipe"
	}
	return key
}

// namespaceManager owns one namespace per pipe. When Namespaces is disabled it
// returns the legacy root namespace, so existing definitions and tests are
// unaffected.
type namespaceManager struct {
	root    *gorm.DB
	dialect string
	dir     string
	enabled bool

	mu  sync.Mutex
	dbs map[string]*namespace
}

func newNamespaceManager(root *gorm.DB, dir string, enabled bool) *namespaceManager {
	return &namespaceManager{
		root: root, dialect: root.Dialector.Name(), dir: dir,
		enabled: enabled, dbs: map[string]*namespace{},
	}
}

// For returns the pipe's namespace, creating it on first use.
func (m *namespaceManager) For(ctx context.Context, pipeID string) (*namespace, error) {
	if !m.enabled {
		return rootNamespace(m.root), nil
	}
	key := namespaceKey(pipeID)
	m.mu.Lock()
	defer m.mu.Unlock()
	if ns, ok := m.dbs[key]; ok {
		return &namespace{id: ns.id, db: ns.db, schema: ns.schema, dialect: ns.dialect}, nil
	}

	if m.dialect == "sqlite" {
		dsn := ":memory:"
		if m.dir != "" {
			if err := os.MkdirAll(m.dir, 0o700); err != nil {
				return nil, err
			}
			dsn = filepath.Join(m.dir, "pipe_"+key+".db")
		} else {
			dsn = fmt.Sprintf("file:pipe_%s?mode=memory&cache=shared", key)
		}
		db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{})
		if err != nil {
			return nil, err
		}
		// Serialize connections on per-pipe SQLite namespaces so concurrent
		// split-stream runs never race on schema creation or write locks.
		if sqlDB, err := db.DB(); err == nil {
			sqlDB.SetMaxOpenConns(1)
		}
		ns := &namespace{id: key, db: db, dialect: m.dialect}
		m.dbs[key] = ns
		return &namespace{id: ns.id, db: ns.db, schema: ns.schema, dialect: ns.dialect}, nil
	}

	// Schema-based drivers: create a schema in the root database and qualify
	// every table with it.
	schema := "pipe_" + key
	if err := m.root.WithContext(ctx).Exec(fmt.Sprintf("CREATE SCHEMA IF NOT EXISTS %s", quoteIdent(schema))).Error; err != nil {
		return nil, err
	}
	ns := &namespace{id: key, db: m.root, schema: schema, dialect: m.dialect}
	m.dbs[key] = ns
	return &namespace{id: ns.id, db: ns.db, schema: ns.schema, dialect: ns.dialect}, nil
}

// Drop removes a pipe's data plane. It is the full-refresh seam: every landing
// table in the namespace disappears atomically.
func (m *namespaceManager) Drop(ctx context.Context, pipeID string) error {
	if !m.enabled {
		return nil
	}
	key := namespaceKey(pipeID)
	m.mu.Lock()
	ns, ok := m.dbs[key]
	delete(m.dbs, key)
	m.mu.Unlock()

	if m.dialect == "sqlite" {
		if ok && ns != nil && ns.db != nil && ns.db != m.root {
			if sqlDB, err := ns.db.DB(); err == nil {
				_ = sqlDB.Close()
			}
		}
		if m.dir != "" {
			if err := os.Remove(filepath.Join(m.dir, "pipe_"+key+".db")); err != nil && !errors.Is(err, os.ErrNotExist) {
				return err
			}
		}
		return nil
	}
	schema := "pipe_" + key
	if ok && ns != nil && ns.schema != "" {
		schema = ns.schema
	}
	return m.root.WithContext(ctx).Exec(fmt.Sprintf("DROP SCHEMA IF EXISTS %s CASCADE", quoteIdent(schema))).Error
}

// Close closes all cached SQLite namespace database handles without closing the
// shared root database.
func (m *namespaceManager) Close() error {
	m.mu.Lock()
	dbs := m.dbs
	m.dbs = map[string]*namespace{}
	m.mu.Unlock()

	var errs []error
	for _, ns := range dbs {
		if ns == nil || ns.db == nil || ns.db == m.root {
			continue
		}
		if m.dialect != "sqlite" {
			continue
		}
		sqlDB, err := ns.db.DB()
		if err != nil {
			errs = append(errs, err)
			continue
		}
		if err := sqlDB.Close(); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// List returns the pipe ids that currently have a namespace.
func (m *namespaceManager) List() []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]string, 0, len(m.dbs))
	for key := range m.dbs {
		out = append(out, key)
	}
	return out
}

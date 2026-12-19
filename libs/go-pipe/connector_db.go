package gopipe

import (
	"context"
	"database/sql"
	"fmt"
	"net/http"
	"strings"
)

// dbConnector reads rows from an external SQL database via database/sql. The driver
// is registered by the consumer (go-pipe imports none itself). DSN comes from a
// secret ref or is built from connection fields (Postgres style).
type dbConnector struct {
	driver   string
	dsn      string
	query    string
	table    string
	pageSize int
	db       *sql.DB
}

func newDBConnector(def PipeDefinition, secrets Secrets) (*dbConnector, error) {
	conn := def.Source.Connection
	c := &dbConnector{
		driver:   conn.Driver,
		query:    def.Source.Pull.Query,
		table:    def.Source.Pull.Table,
		pageSize: pageSizeOf(def),
	}
	if conn.DSNRef != "" {
		dsn, err := secrets.Get(context.Background(), conn.DSNRef)
		if err != nil {
			return nil, keyed(http.StatusBadRequest, PipeAuthFailed, map[string]any{"reason": "operation failed"})
		}
		c.dsn = string(dsn)
	} else {
		pass := ""
		if conn.PassRef != "" {
			p, err := secrets.Get(context.Background(), conn.PassRef)
			if err != nil {
				return nil, keyed(http.StatusBadRequest, PipeAuthFailed, map[string]any{"reason": "operation failed"})
			}
			pass = string(p)
		}
		sslmode := conn.SSLMode
		if sslmode == "" {
			sslmode = "require"
		}
		// Postgres-style DSN (first-class target driver for v1) with libpq quoting.
		c.dsn = fmt.Sprintf("host=%s port=%d dbname=%s user=%s password=%s sslmode=%s",
			quoteLibpqValue(conn.Host), conn.Port, quoteLibpqValue(conn.DBName),
			quoteLibpqValue(conn.User), quoteLibpqValue(pass), quoteLibpqValue(sslmode))
	}
	db, err := sql.Open(c.driver, c.dsn)
	if err != nil {
		return nil, keyed(http.StatusBadGateway, PipeSourceUnreachable, map[string]any{"reason": "operation failed"})
	}
	c.db = db
	return c, nil
}

func (c *dbConnector) TestConnection(ctx context.Context) error {
	if err := c.db.PingContext(ctx); err != nil {
		return keyed(http.StatusBadGateway, PipeSourceUnreachable, map[string]any{"reason": "operation failed"})
	}
	return nil
}

func (c *dbConnector) Close(context.Context) error {
	if c.db != nil {
		return c.db.Close()
	}
	return nil
}

func (c *dbConnector) Read(ctx context.Context, req ReadRequest) (<-chan Batch, error) {
	sqlText := c.query
	if sqlText == "" && c.table != "" {
		if !isValidIdentifier(c.table) {
			return nil, keyed(http.StatusBadRequest, PipeConfigInvalid, map[string]any{"reason": "invalid table name", "table": c.table})
		}
		sqlText = "SELECT * FROM " + c.table
	}
	rows, err := c.db.QueryContext(ctx, sqlText)
	if err != nil {
		return nil, keyed(http.StatusBadGateway, PipeSourceUnreachable, map[string]any{"reason": "operation failed"})
	}
	ch := make(chan Batch)
	go func() {
		defer close(ch)
		defer rows.Close()
		cols, err := rows.Columns()
		if err != nil {
			sendBatch(ctx, ch, Batch{Done: true, Err: keyed(http.StatusBadGateway, PipeSourceUnreachable,
				map[string]any{"reason": "cannot read source columns"})})
			return
		}
		batch := make([]RawRecord, 0, req.PageSize)
		for rows.Next() {
			select {
			case <-ctx.Done():
				return
			default:
			}
			vals := make([]any, len(cols))
			ptrs := make([]any, len(cols))
			for i := range vals {
				ptrs[i] = &vals[i]
			}
			if err := rows.Scan(ptrs...); err != nil {
				sendBatch(ctx, ch, Batch{Done: true, Err: keyed(http.StatusBadGateway, PipeSourceUnreachable,
					map[string]any{"reason": "cannot scan source row"})})
				return
			}
			m := make(RawRecord, len(cols))
			for i, col := range cols {
				m[col] = dbNormalize(vals[i])
			}
			batch = append(batch, m)
			if len(batch) >= req.PageSize {
				if !sendBatch(ctx, ch, Batch{Records: batch, Done: false}) {
					return
				}
				batch = make([]RawRecord, 0, req.PageSize)
			}
		}
		if err := rows.Err(); err != nil {
			sendBatch(ctx, ch, Batch{Done: true, Err: keyed(http.StatusBadGateway, PipeSourceUnreachable,
				map[string]any{"reason": "source read failed"})})
			return
		}
		if len(batch) > 0 {
			sendBatch(ctx, ch, Batch{Records: batch, Done: true})
		} else {
			sendBatch(ctx, ch, Batch{Done: true})
		}
	}()
	return ch, nil
}

// quoteLibpqValue quotes a libpq keyword/value connection parameter using single
// quotes and backslash escapes so special characters cannot inject parameters.
func quoteLibpqValue(v string) string {
	r := strings.NewReplacer(`\`, `\\`, `'`, `\'`)
	return "'" + r.Replace(v) + "'"
}

// dbNormalize converts driver []byte columns to strings so downstream coercion is
// predictable (CSV/JSON also arrive as strings).
func dbNormalize(v any) any {
	if b, ok := v.([]byte); ok {
		return string(b)
	}
	return v
}

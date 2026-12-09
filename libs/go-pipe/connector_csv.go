package gopipe

import (
	"context"
	"encoding/csv"
	"fmt"
	"io"
	"net/http"
	"os"
)

// CSVObjectFetcher is the (optional) adapter that returns an object reader for an
// S3/remote CSV. It is nil in v1; wire go-file here to enable bucket/key sources
// without changing the connector. A nil fetcher with bucket/key config yields an
// explicit error so the local-path path stays the default.
var CSVObjectFetcher func(ctx context.Context, bucket, key string) (io.ReadCloser, error)

// maxCSVBytes caps the bytes a single run will read, guarding against an unbounded or
// hostile upload exhausting memory.
const maxCSVBytes = 256 << 20 // 256 MiB

// csvConnector reads rows from a CSV file (local path v1; remote object via the
// optional fetcher). Headers (when present) become the record keys, which line up
// with the schema field names used in the mapping.
type csvConnector struct {
	opener    func(ctx context.Context) (io.ReadCloser, error)
	delimiter rune
	hasHeader bool
	pageSize  int
}

func newCSVConnector(def PipeDefinition, _ Secrets) (*csvConnector, error) {
	conn := def.Source.Connection
	c := &csvConnector{
		delimiter: ',',
		hasHeader: conn.HasHeader,
		pageSize:  pageSizeOf(def),
	}
	if conn.Delimiter != "" {
		c.delimiter = []rune(conn.Delimiter)[0]
	}
	switch {
	case conn.Path != "":
		c.opener = func(context.Context) (io.ReadCloser, error) { return os.Open(conn.Path) }
	case conn.Bucket != "" && conn.Key != "":
		if CSVObjectFetcher == nil {
			return nil, keyed(400, PipeConfigInvalid, map[string]any{
				"reason": "csv bucket/key requires CSVObjectFetcher to be wired (e.g. go-file)",
			})
		}
		bucket, key := conn.Bucket, conn.Key
		c.opener = func(ctx context.Context) (io.ReadCloser, error) { return CSVObjectFetcher(ctx, bucket, key) }
	default:
		return nil, keyed(400, PipeConfigInvalid, map[string]any{"reason": "csv requires path or bucket+key"})
	}
	return c, nil
}

func (c *csvConnector) TestConnection(ctx context.Context) error {
	rc, err := c.opener(ctx)
	if err != nil {
		return keyed(502, PipeSourceUnreachable, map[string]any{"reason": "operation failed"})
	}
	rc.Close()
	return nil
}

func (c *csvConnector) Close(context.Context) error { return nil }

func (c *csvConnector) Read(ctx context.Context, req ReadRequest) (<-chan Batch, error) {
	rc, err := c.opener(ctx)
	if err != nil {
		return nil, keyed(502, PipeSourceUnreachable, map[string]any{"reason": "operation failed"})
	}
	// Enforce the size cap before handing bytes to the CSV parser.
	rc = &limitedReadCloser{Reader: io.LimitReader(rc, maxCSVBytes), Closer: rc}
	ch := make(chan Batch)
	go func() {
		defer close(ch)
		defer rc.Close()
		reader := csv.NewReader(rc)
		reader.Comma = c.delimiter
		reader.FieldsPerRecord = -1

		var header []string
		if c.hasHeader {
			h, err := reader.Read()
			if err != nil {
				ch <- Batch{Done: true, Err: keyed(http.StatusBadGateway, PipeSourceUnreachable,
					map[string]any{"reason": "cannot read csv header"})}
				return
			}
			header = h
		}
		batch := make([]RawRecord, 0, req.PageSize)
		for {
			select {
			case <-ctx.Done():
				return
			default:
			}
			record, err := reader.Read()
			if err == io.EOF {
				break
			}
			if err != nil {
				ch <- Batch{Done: true, Err: keyed(http.StatusBadGateway, PipeSourceUnreachable,
					map[string]any{"reason": "cannot parse csv row"})}
				return
			}
			m := make(RawRecord, len(record))
			if c.hasHeader {
				for i, h := range header {
					if i < len(record) {
						m[h] = record[i]
					}
				}
			} else {
				for i, v := range record {
					m[fmt.Sprintf("col%d", i)] = v
				}
			}
			batch = append(batch, m)
			if len(batch) >= req.PageSize {
				ch <- Batch{Records: batch, Done: false}
				batch = make([]RawRecord, 0, req.PageSize)
			}
		}
		if len(batch) > 0 {
			ch <- Batch{Records: batch, Done: true}
		} else {
			ch <- Batch{Done: true}
		}
	}()
	return ch, nil
}

// limitedReadCloser bounds the bytes read from an underlying ReadCloser.
type limitedReadCloser struct {
	io.Reader
	io.Closer
}

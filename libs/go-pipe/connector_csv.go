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
	openers   []func(ctx context.Context) (io.ReadCloser, error)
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
	paths := conn.Files
	if len(paths) == 0 && conn.Path != "" {
		paths = []string{conn.Path}
	}
	for _, path := range paths {
		p := path
		c.openers = append(c.openers, func(context.Context) (io.ReadCloser, error) { return os.Open(p) })
	}
	if conn.Bucket != "" && conn.Key != "" {
		if CSVObjectFetcher == nil {
			return nil, keyed(400, PipeConfigInvalid, map[string]any{
				"reason": "csv bucket/key requires CSVObjectFetcher to be wired (e.g. go-file)",
			})
		}
		bucket, key := conn.Bucket, conn.Key
		c.openers = append(c.openers, func(ctx context.Context) (io.ReadCloser, error) { return CSVObjectFetcher(ctx, bucket, key) })
	}
	if len(c.openers) == 0 {
		return nil, keyed(400, PipeConfigInvalid, map[string]any{"reason": "csv requires path, files, or bucket+key"})
	}
	return c, nil
}

func (c *csvConnector) TestConnection(ctx context.Context) error {
	for _, open := range c.openers {
		rc, err := open(ctx)
		if err != nil {
			return keyed(502, PipeSourceUnreachable, map[string]any{"reason": "operation failed"})
		}
		rc.Close()
	}
	return nil
}

func (c *csvConnector) Close(context.Context) error { return nil }

func (c *csvConnector) Read(ctx context.Context, req ReadRequest) (<-chan Batch, error) {
	// Fail fast when the first source is unreachable.
	probe, err := c.openers[0](ctx)
	if err != nil {
		return nil, keyed(502, PipeSourceUnreachable, map[string]any{"reason": "operation failed"})
	}
	probe.Close()

	ch := make(chan Batch)
	go func() {
		defer close(ch)
		emitted := false
		for idx, open := range c.openers {
			select {
			case <-ctx.Done():
				return
			default:
			}
			rc, err := open(ctx)
			if err != nil {
				sendBatch(ctx, ch, Batch{Done: true, Err: keyed(http.StatusBadGateway, PipeSourceUnreachable,
					map[string]any{"reason": "operation failed"})})
				return
			}
			// Enforce the size cap before handing bytes to the CSV parser.
			rc = &limitedReadCloser{Reader: io.LimitReader(rc, maxCSVBytes), Closer: rc}
			last := idx == len(c.openers)-1

			reader := csv.NewReader(rc)
			reader.Comma = c.delimiter
			reader.FieldsPerRecord = -1

			var header []string
			if c.hasHeader {
				h, err := reader.Read()
				if err != nil {
					rc.Close()
					sendBatch(ctx, ch, Batch{Done: true, Err: keyed(http.StatusBadGateway, PipeSourceUnreachable,
						map[string]any{"reason": "cannot read csv header"})})
					return
				}
				header = h
			}
			batch := make([]RawRecord, 0, req.PageSize)
			for {
				select {
				case <-ctx.Done():
					rc.Close()
					return
				default:
				}
				record, err := reader.Read()
				if err == io.EOF {
					break
				}
				if err != nil {
					rc.Close()
					sendBatch(ctx, ch, Batch{Done: true, Err: keyed(http.StatusBadGateway, PipeSourceUnreachable,
						map[string]any{"reason": "cannot parse csv row"})})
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
					if !sendBatch(ctx, ch, Batch{Records: batch, Done: false}) {
						rc.Close()
						return
					}
					emitted = true
					batch = make([]RawRecord, 0, req.PageSize)
				}
			}
			if len(batch) > 0 {
				if !sendBatch(ctx, ch, Batch{Records: batch, Done: last}) {
					rc.Close()
					return
				}
				emitted = true
			}
			rc.Close()
		}
		if !emitted {
			sendBatch(ctx, ch, Batch{Done: true})
		}
	}()
	return ch, nil
}

// limitedReadCloser bounds the bytes read from an underlying ReadCloser.
type limitedReadCloser struct {
	io.Reader
	io.Closer
}

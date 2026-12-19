package gopipe

import (
	"context"
	"net/http"

	goerror "github.com/nigussolomon/go-util/libs/go-error"
)

// Connector is the read-only source abstraction. Implementations stream batches
// and never materialize the whole source in memory.
type Connector interface {
	// TestConnection verifies reachability and credentials.
	TestConnection(ctx context.Context) error
	// Read streams batches. The returned channel is closed when the source is
	// exhausted or ctx is cancelled.
	Read(ctx context.Context, req ReadRequest) (<-chan Batch, error)
	// Close releases any open handles (DB pools, file handles).
	Close(ctx context.Context) error
}

// ReadRequest is the pagination continuation for a Read.
type ReadRequest struct {
	Cursor   string
	PageSize int
}

// Batch is one page of records. Done marks the final batch.
type Batch struct {
	Records    []RawRecord
	NextCursor string
	Done       bool
	// Err carries a source read failure to the engine. Done is always true when
	// Err is set; the engine uses it to fail (or partially fail) the run instead
	// of silently treating a broken source as an empty successful pull.
	Err error
}

// RawRecord is a single untrusted source row keyed by schema field name.
type RawRecord map[string]any

// NewConnector builds the connector for the definition's source type.
func NewConnector(def PipeDefinition, secrets Secrets) (Connector, error) {
	switch def.Source.Type {
	case SourceREST:
		return newRESTConnector(def, secrets)
	case SourceDB:
		return newDBConnector(def, secrets)
	case SourceCSV:
		return newCSVConnector(def, secrets)
	default:
		return nil, goerror.Keyed(http.StatusBadRequest, PipeConfigInvalid, map[string]any{
			"reason": "unknown source type", "type": def.Source.Type,
		})
	}
}

// defaultPageSize used when pull.pageSize is unset.
const defaultPageSize = 500

func pageSizeOf(def PipeDefinition) int {
	if def.Source.Pull.PageSize > 0 {
		return def.Source.Pull.PageSize
	}
	return defaultPageSize
}

// sendBatch delivers b on ch unless ctx is cancelled first, preventing producer
// goroutines from blocking forever when consumers exit early.
func sendBatch(ctx context.Context, ch chan<- Batch, b Batch) bool {
	select {
	case ch <- b:
		return true
	case <-ctx.Done():
		return false
	}
}

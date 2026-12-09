package utilconfig

import (
	"context"
	"time"

	goaudit "github.com/nigussolomon/go-util/libs/go-audit"
	gocrud "github.com/nigussolomon/go-util/libs/go-crud"
)

// NewAuditSink builds the single async sink shared by auth, crud, and pipe.
func NewAuditSink(auditSvc *gocrud.AuditService) *goaudit.AsyncSink {
	return goaudit.NewAsyncSink(auditSvc, goaudit.AsyncSinkOptions{
		BufferSize: 1024,
		BatchSize:  32,
		FlushEvery: 50 * time.Millisecond,
	})
}

// CloseAuditSink drains the async buffer with a bounded context.
func CloseAuditSink(sink *goaudit.AsyncSink) error {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return sink.Close(ctx)
}

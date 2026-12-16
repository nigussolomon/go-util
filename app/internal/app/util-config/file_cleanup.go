package utilconfig

import (
	"context"
	"log/slog"
	"time"

	gofile "github.com/nigussolomon/go-util/libs/go-file"
	"gorm.io/gorm"

	"github.com/nigussolomon/go-util-demo/internal/config"
)

// FileCleanup owns a bounded reclamation loop for abandoned upload sessions.
type FileCleanup struct {
	cancel context.CancelFunc
	done   chan struct{}
}

// StartFileCleanup starts the loop and returns immediately. Close cancels it
// and waits for an in-flight pass to finish. Logs contain counts and error
// categories only — never object keys or user IDs.
func StartFileCleanup(db *gorm.DB, store gofile.ObjectStore, cfg config.Config) *FileCleanup {
	ctx, cancel := context.WithCancel(context.Background())
	job := &FileCleanup{cancel: cancel, done: make(chan struct{})}
	go func() {
		defer close(job.done)
		ticker := time.NewTicker(cfg.FileCleanupInterval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				result, err := gofile.CleanupAbandonedUploads(ctx, db, store, cfg.FilePendingTTL, cfg.FileCleanupBatch)
				if err != nil {
					slog.ErrorContext(ctx, "go-util: file cleanup failed", "error", err)
					continue
				}
				if result.SessionsDeleted > 0 || result.ObjectsDeleted > 0 || result.Errors > 0 {
					slog.InfoContext(ctx, "go-util: file cleanup pass",
						"sessions", result.SessionsDeleted,
						"objects", result.ObjectsDeleted,
						"errors", result.Errors)
				}
			}
		}
	}()
	return job
}

// Close stops the loop and waits for it to finish.
func (c *FileCleanup) Close() error {
	c.cancel()
	<-c.done
	return nil
}

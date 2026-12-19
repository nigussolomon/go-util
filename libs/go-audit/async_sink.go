package goaudit

import (
	"context"
	"log/slog"
	"sync"
	"time"
)

// AsyncSinkOptions configures an AsyncSink.
type AsyncSinkOptions struct {
	// BufferSize is the capacity of the in-memory record channel. When the buffer
	// is full, Write falls back to a synchronous write so no record is dropped
	// under backpressure.
	BufferSize int
	// BatchSize is the number of buffered records that triggers an immediate
	// flush. If the underlying Sink implements BatchSink, records are persisted
	// via WriteBatch; otherwise each record is written individually.
	BatchSize int
	// FlushEvery is a periodic safety-net flush for low-volume traffic that never
	// reaches BatchSize.
	FlushEvery time.Duration
	// WriteTimeout bounds each background flush operation (default 5s).
	WriteTimeout time.Duration
	// Logger logs background write failures or recovered panics.
	// When nil, slog.Default() is used.
	Logger *slog.Logger
	// OnError is an optional hook called when a background write fails.
	OnError func(error)
}

// AsyncSink wraps another Sink and writes Records on a background goroutine, in
// batches, so audit persistence never blocks the HTTP response path.
//
// Call Close to flush and stop the worker; Close blocks until the buffer drains
// (or ctx expires) and is safe to call multiple times.
type AsyncSink struct {
	underlying Sink
	batchSink  BatchSink
	opts       AsyncSinkOptions
	logger     *slog.Logger

	mu     sync.RWMutex
	closed bool
	ch     chan Record
	wg     sync.WaitGroup
}

// NewAsyncSink returns an AsyncSink wrapping underlying. A nil underlying sink is
// treated as a discard (records are dropped), so callers can pass nil safely.
func NewAsyncSink(underlying Sink, opts AsyncSinkOptions) *AsyncSink {
	if underlying == nil {
		underlying = discardSink{}
	}
	if opts.BufferSize <= 0 {
		opts.BufferSize = 1024
	}
	if opts.BatchSize <= 0 {
		opts.BatchSize = 1
	}
	if opts.FlushEvery <= 0 {
		opts.FlushEvery = 50 * time.Millisecond
	}
	if opts.WriteTimeout <= 0 {
		opts.WriteTimeout = 5 * time.Second
	}
	logger := opts.Logger
	if logger == nil {
		logger = slog.Default()
	}
	bs, _ := underlying.(BatchSink)
	a := &AsyncSink{
		underlying: underlying,
		batchSink:  bs,
		opts:       opts,
		logger:     logger,
		ch:         make(chan Record, opts.BufferSize),
	}
	a.wg.Add(1)
	go a.loop()
	return a
}

// Write enqueues a Record. If the sink has been closed or the buffer is full it
// falls back to a synchronous write so no record is dropped.
func (a *AsyncSink) Write(ctx context.Context, r Record) error {
	a.mu.RLock()
	if a.closed {
		a.mu.RUnlock()
		return a.underlying.Write(ctx, r)
	}
	select {
	case a.ch <- r:
		a.mu.RUnlock()
		return nil
	default:
		a.mu.RUnlock()
		return a.underlying.Write(ctx, r)
	}
}

func (a *AsyncSink) loop() {
	defer a.wg.Done()
	batch := make([]Record, 0, a.opts.BatchSize)
	flush := func() {
		if len(batch) == 0 {
			return
		}
		defer func() {
			if rec := recover(); rec != nil {
				a.logger.Error("goaudit: panic in async sink flush", "panic", rec)
			}
			clear(batch)
			batch = batch[:0]
		}()
		ctx, cancel := context.WithTimeout(context.Background(), a.opts.WriteTimeout)
		defer cancel()

		if a.batchSink != nil && len(batch) > 1 {
			if err := a.batchSink.WriteBatch(ctx, batch); err != nil {
				a.reportError(err)
			}
			return
		}
		for _, r := range batch {
			if err := a.underlying.Write(ctx, r); err != nil {
				a.reportError(err)
			}
		}
	}

	ticker := time.NewTicker(a.opts.FlushEvery)
	defer ticker.Stop()
	for {
		select {
		case r, ok := <-a.ch:
			if !ok {
				flush()
				return
			}
			batch = append(batch, r)
			if len(batch) >= a.opts.BatchSize {
				flush()
			}
		case <-ticker.C:
			flush()
		}
	}
}

func (a *AsyncSink) reportError(err error) {
	a.logger.Error("goaudit: async sink write failed", "error", err)
	if a.opts.OnError != nil {
		a.opts.OnError(err)
	}
}

// Close stops accepting new buffered writes and blocks until all buffered
// records are flushed or ctx is cancelled. Safe to call multiple times.
func (a *AsyncSink) Close(ctx context.Context) error {
	a.mu.Lock()
	if !a.closed {
		a.closed = true
		close(a.ch)
	}
	a.mu.Unlock()

	done := make(chan struct{})
	go func() {
		a.wg.Wait()
		close(done)
	}()

	if ctx == nil {
		<-done
		return nil
	}
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// discardSink is used when AsyncSink is given a nil underlying sink.
type discardSink struct{}

func (discardSink) Write(context.Context, Record) error { return nil }

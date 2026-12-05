package goaudit

import (
	"sync"
	"sync/atomic"
	"time"
)

// AsyncSinkOptions configures an AsyncSink.
type AsyncSinkOptions struct {
	// BufferSize is the capacity of the in-memory record channel. When the buffer
	// is full, Write falls back to a synchronous write so no record is dropped
	// under backpressure (the request may block only during sustained overload,
	// which is the original synchronous behavior).
	BufferSize int
	// BatchSize is the number of buffered records that triggers an immediate
	// flush. The default (1) flushes every record on the background worker, which
	// keeps end-to-end latency negligible while still decoupling the response path
	// from the persistence write. Larger values trade latency for fewer writes.
	BatchSize int
	// FlushEvery is a periodic safety-net flush for low-volume traffic that never
	// reaches BatchSize.
	FlushEvery time.Duration
}

// AsyncSink wraps another Sink and writes Records on a background goroutine, in
// batches, so audit persistence never blocks the HTTP response path. Audit
// records are best-effort: a Write failure is swallowed (matching the
// synchronous middleware behavior) and the request is never affected.
//
// Call Close to flush and stop the worker; Close blocks until the buffer drains
// and is safe to call multiple times.
type AsyncSink struct {
	underlying Sink
	opts       AsyncSinkOptions

	ch     chan Record
	stop   chan struct{}
	wg     sync.WaitGroup
	once   sync.Once
	closed atomic.Bool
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
	a := &AsyncSink{
		underlying: underlying,
		opts:       opts,
		ch:         make(chan Record, opts.BufferSize),
		stop:       make(chan struct{}),
	}
	a.wg.Add(1)
	go a.loop()
	return a
}

// Write enqueues a Record. If the sink has been closed or the buffer is full it
// falls back to a synchronous write so no record is dropped.
func (a *AsyncSink) Write(r Record) error {
	if a.closed.Load() {
		return a.underlying.Write(r)
	}
	select {
	case a.ch <- r:
		return nil
	default:
		return a.underlying.Write(r)
	}
}

func (a *AsyncSink) loop() {
	defer a.wg.Done()
	batch := make([]Record, 0, a.opts.BatchSize)
	flush := func() {
		for _, r := range batch {
			_ = a.underlying.Write(r)
		}
		batch = batch[:0]
	}
	ticker := time.NewTicker(a.opts.FlushEvery)
	defer ticker.Stop()
	for {
		select {
		case r := <-a.ch:
			batch = append(batch, r)
			if len(batch) >= a.opts.BatchSize {
				flush()
			}
		case <-ticker.C:
			flush()
		case <-a.stop:
			// Drain anything still buffered, then exit.
			for {
				select {
				case r := <-a.ch:
					batch = append(batch, r)
				default:
					flush()
					return
				}
			}
		}
	}
}

// Close stops the worker and blocks until all buffered records are flushed. It is
// safe to call multiple times.
func (a *AsyncSink) Close() error {
	a.once.Do(func() {
		a.closed.Store(true)
		close(a.stop)
	})
	a.wg.Wait()
	return nil
}

// discardSink is used when AsyncSink is given a nil underlying sink.
type discardSink struct{}

func (discardSink) Write(Record) error { return nil }

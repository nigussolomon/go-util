package goaudit

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"time"
)

func TestAsyncSinkDrainsOnClose(t *testing.T) {
	sink := &memorySink{}
	async := NewAsyncSink(sink, AsyncSinkOptions{
		BufferSize: 16,
		BatchSize:  4,
		FlushEvery: 10 * time.Millisecond,
	})
	const n = 10
	for i := 0; i < n; i++ {
		if err := async.Write(context.Background(), Record{ID: fmt.Sprintf("r-%d", i)}); err != nil {
			t.Fatalf("Write(%d): %v", i, err)
		}
	}
	if err := async.Close(context.Background()); err != nil {
		t.Fatalf("Close: %v", err)
	}
	got := sink.all()
	if len(got) != n {
		t.Fatalf("expected %d drained records, got %d", n, len(got))
	}
	if sink.batches == 0 {
		t.Fatalf("expected WriteBatch to be invoked for batch size > 1")
	}
}

func TestAsyncSinkWriteAfterCloseIsSynchronous(t *testing.T) {
	sink := &memorySink{}
	async := NewAsyncSink(sink, AsyncSinkOptions{BufferSize: 1, BatchSize: 1})
	if err := async.Close(context.Background()); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if err := async.Write(context.Background(), Record{ID: "late"}); err != nil {
		t.Fatalf("Write after Close: %v", err)
	}
	if got := sink.all(); len(got) != 1 {
		t.Fatalf("expected 1 synchronous record after Close, got %d", len(got))
	}
}

func TestAsyncSinkConcurrentWriteAndCloseDropsNothing(t *testing.T) {
	sink := &memorySink{}
	async := NewAsyncSink(sink, AsyncSinkOptions{
		BufferSize: 64,
		BatchSize:  8,
		FlushEvery: 5 * time.Millisecond,
	})
	const workers = 8
	const perWorker = 50
	var wg sync.WaitGroup
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			for i := 0; i < perWorker; i++ {
				_ = async.Write(context.Background(), Record{ID: fmt.Sprintf("w%d-%d", id, i)})
			}
		}(w)
	}
	// Close concurrently while writers are active; no record may be lost or panic.
	time.Sleep(time.Millisecond)
	if err := async.Close(context.Background()); err != nil {
		t.Fatalf("Close: %v", err)
	}
	wg.Wait()
	if got := len(sink.all()); got != workers*perWorker {
		t.Fatalf("lost records during concurrent Write/Close: got %d, want %d", got, workers*perWorker)
	}
}

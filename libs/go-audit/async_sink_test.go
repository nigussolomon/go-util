package goaudit

import (
	"fmt"
	"testing"
	"time"
)

// memorySink (from audit_test.go) implements Sink. These tests reuse it.

func TestAsyncSinkDrainsOnClose(t *testing.T) {
	sink := &memorySink{}
	async := NewAsyncSink(sink, AsyncSinkOptions{
		BufferSize: 16,
		BatchSize:  1,
		FlushEvery: 10 * time.Millisecond,
	})
	const n = 5
	for i := 0; i < n; i++ {
		if err := async.Write(Record{ID: fmt.Sprintf("r-%d", i)}); err != nil {
			t.Fatalf("Write(%d): %v", i, err)
		}
	}
	if err := async.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	got := sink.all()
	if len(got) != n {
		t.Fatalf("expected %d drained records, got %d", n, len(got))
	}
}

func TestAsyncSinkWriteAfterCloseIsSynchronous(t *testing.T) {
	sink := &memorySink{}
	async := NewAsyncSink(sink, AsyncSinkOptions{BufferSize: 1, BatchSize: 1})
	if err := async.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	// After Close the worker is gone; Write must persist synchronously without
	// blocking or panicking.
	if err := async.Write(Record{ID: "late"}); err != nil {
		t.Fatalf("Write after Close: %v", err)
	}
	if got := sink.all(); len(got) != 1 {
		t.Fatalf("expected 1 synchronous record after Close, got %d", len(got))
	}
}

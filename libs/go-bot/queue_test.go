package gobot

import (
	"context"
	"net/http"
	"testing"
	"time"

	goerror "github.com/nigussolomon/go-util/libs/go-error"
)

func TestQueueIdempotentEnqueueAndSingleClaim(t *testing.T) {
	ctx := context.Background()
	db := testDB(t)
	q := NewGORMQueue(db)
	item := WorkItem{BotID: "bot-1", Channel: ChannelTelegram, UpdateID: "42", Payload: []byte(`{"update_id":42}`)}

	inserted, err := q.Enqueue(ctx, item)
	if err != nil || !inserted {
		t.Fatalf("first enqueue: inserted=%v err=%v", inserted, err)
	}
	inserted, err = q.Enqueue(ctx, item)
	if err != nil || inserted {
		t.Fatalf("duplicate enqueue: inserted=%v err=%v", inserted, err)
	}
	var count int64
	if err := db.Model(&updateRecord{}).Count(&count).Error; err != nil || count != 1 {
		t.Fatalf("duplicate enqueue created %d rows: %v", count, err)
	}
	claims, err := q.Claim(ctx, 10, time.Minute, "worker-1")
	if err != nil || len(claims) != 1 {
		t.Fatalf("claim failed: %#v %v", claims, err)
	}
	if claims[0].Attempts != 1 {
		t.Fatalf("attempts = %d", claims[0].Attempts)
	}
	again, err := q.Claim(ctx, 10, time.Minute, "worker-2")
	if err != nil || len(again) != 0 {
		t.Fatalf("leased item was claimed twice: %#v %v", again, err)
	}
	if err := q.Ack(ctx, claims[0].ID, "worker-1"); err != nil {
		t.Fatal(err)
	}
	status, err := q.Status(ctx, "bot-1")
	if err != nil || status.Done != 1 || status.Depth != 0 {
		t.Fatalf("unexpected status %#v %v", status, err)
	}
}

func TestQueueLeaseExpiryRecoveryAndOwnerFencing(t *testing.T) {
	ctx := context.Background()
	q := NewGORMQueue(testDB(t))
	if _, err := q.Enqueue(ctx, WorkItem{BotID: "b", Channel: ChannelTelegram, UpdateID: "1", Payload: []byte(`{}`)}); err != nil {
		t.Fatal(err)
	}
	first, err := q.Claim(ctx, 1, time.Millisecond, "worker-1")
	if err != nil || len(first) != 1 {
		t.Fatalf("first claim failed: %v", err)
	}
	time.Sleep(20 * time.Millisecond)
	second, err := q.Claim(ctx, 1, time.Minute, "worker-2")
	if err != nil || len(second) != 1 {
		t.Fatalf("expired lease was not recovered: %#v %v", second, err)
	}
	if second[0].ID != first[0].ID || second[0].Attempts != 2 {
		t.Fatalf("unexpected recovered item %#v", second[0])
	}
	// Stale owner worker-1 must be fenced out of Ack, Requeue, and Fail.
	if err := q.Ack(ctx, first[0].ID, "worker-1"); err == nil {
		t.Fatal("stale owner Ack succeeded")
	}
	if err := q.Requeue(ctx, first[0].ID, "worker-1", time.Second, 2, "err"); err == nil {
		t.Fatal("stale owner Requeue succeeded")
	}
	if err := q.Fail(ctx, first[0].ID, "worker-1", "err"); err == nil {
		t.Fatal("stale owner Fail succeeded")
	}
	// Current owner worker-2 can Ack.
	if err := q.Ack(ctx, second[0].ID, "worker-2"); err != nil {
		t.Fatalf("current owner Ack failed: %v", err)
	}
}

func TestQueueRetryAndDiscard(t *testing.T) {
	ctx := context.Background()
	q := NewGORMQueue(testDB(t))
	if _, err := q.Enqueue(ctx, WorkItem{BotID: "b", Channel: ChannelTelegram, UpdateID: "7", Payload: []byte(`{}`)}); err != nil {
		t.Fatal(err)
	}
	// Retry of pending item -> 409 BotInvalidTransition.
	err := q.Retry(ctx, "b", "7")
	if appErr, ok := goerror.As(err); !ok || appErr.StatusCode != http.StatusConflict || appErr.Key != goerror.BotInvalidTransition {
		t.Fatalf("retry pending got %v, want 409 BotInvalidTransition", err)
	}
	// Retry of missing item -> 404 BotUpdateNotFound.
	err = q.Retry(ctx, "b", "missing")
	if appErr, ok := goerror.As(err); !ok || appErr.StatusCode != http.StatusNotFound || appErr.Key != goerror.BotUpdateNotFound {
		t.Fatalf("retry missing got %v, want 404 BotUpdateNotFound", err)
	}
	// Discard of missing item -> 404 BotUpdateNotFound.
	err = q.Discard(ctx, "b", "missing")
	if appErr, ok := goerror.As(err); !ok || appErr.StatusCode != http.StatusNotFound || appErr.Key != goerror.BotUpdateNotFound {
		t.Fatalf("discard missing got %v, want 404 BotUpdateNotFound", err)
	}

	claims, _ := q.Claim(ctx, 1, time.Minute, "worker")
	if err := q.Fail(ctx, claims[0].ID, "worker", "handler_error"); err != nil {
		t.Fatal(err)
	}
	status, statusErr := q.Status(ctx, "b")
	if status == nil {
		t.Fatalf("status failed: %v", statusErr)
	}
	if status.Failed != 1 {
		t.Fatalf("failed count = %d", status.Failed)
	}
	if err := q.Retry(ctx, "b", "7"); err != nil {
		t.Fatal(err)
	}
	status, statusErr = q.Status(ctx, "b")
	if status == nil {
		t.Fatalf("status after retry failed: %v", statusErr)
	}
	if status.Pending != 1 || status.Failed != 0 {
		t.Fatalf("retry did not requeue: %#v", status)
	}
	claims, _ = q.Claim(ctx, 1, time.Minute, "worker")
	if err := q.Fail(ctx, claims[0].ID, "worker", "handler_error"); err != nil {
		t.Fatal(err)
	}
	if err := q.Discard(ctx, "b", "7"); err != nil {
		t.Fatal(err)
	}
	items, total, err := q.List(ctx, "b", UpdateQuery{Status: statusDiscarded})
	if err != nil || total != 1 || items[0].Status != statusDiscarded || items[0].LastError != "discarded by operator" {
		t.Fatalf("discard failed: %#v %d %v", items, total, err)
	}
	// Discarded items cannot be resurrected via Retry.
	err = q.Retry(ctx, "b", "7")
	if appErr, ok := goerror.As(err); !ok || appErr.StatusCode != http.StatusConflict || appErr.Key != goerror.BotInvalidTransition {
		t.Fatalf("retry discarded got %v, want 409 BotInvalidTransition", err)
	}
}

func TestQueuePurge(t *testing.T) {
	ctx := context.Background()
	db := testDB(t)
	q := NewGORMQueue(db)
	old := time.Now().UTC().Add(-2 * time.Hour)
	recent := time.Now().UTC()

	rows := []updateRecord{
		{ID: "u1", BotID: "b", UpdateID: "1", Channel: "telegram", Status: statusDone, AvailableAt: old, CreatedAt: old, FinishedAt: &old},
		{ID: "u2", BotID: "b", UpdateID: "2", Channel: "telegram", Status: statusFailed, AvailableAt: old, CreatedAt: old, FinishedAt: &old},
		{ID: "u3", BotID: "b", UpdateID: "3", Channel: "telegram", Status: statusDiscarded, AvailableAt: old, CreatedAt: old, FinishedAt: &old},
		{ID: "u4", BotID: "b", UpdateID: "4", Channel: "telegram", Status: statusDone, AvailableAt: recent, CreatedAt: recent, FinishedAt: &recent},
		{ID: "u5", BotID: "b", UpdateID: "5", Channel: "telegram", Status: statusPending, AvailableAt: old, CreatedAt: old},
		{ID: "u6", BotID: "b", UpdateID: "6", Channel: "telegram", Status: statusProcessing, AvailableAt: old, CreatedAt: old},
	}
	if err := db.Create(&rows).Error; err != nil {
		t.Fatal(err)
	}
	purged, err := q.Purge(ctx, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if purged != 3 {
		t.Fatalf("purged = %d, want 3", purged)
	}
	var remaining int64
	if err := db.Model(&updateRecord{}).Count(&remaining).Error; err != nil || remaining != 3 {
		t.Fatalf("remaining = %d, want 3 (err=%v)", remaining, err)
	}
}

func TestQueueListIsRedacted(t *testing.T) {
	ctx := context.Background()
	q := NewGORMQueue(testDB(t))
	if _, err := q.Enqueue(ctx, WorkItem{
		BotID: "b", Channel: ChannelTelegram, UpdateID: "9",
		Payload: []byte(`{"secret":"must-not-appear"}`),
	}); err != nil {
		t.Fatal(err)
	}
	items, _, err := q.List(ctx, "b", UpdateQuery{})
	if err != nil || len(items) != 1 {
		t.Fatalf("list failed: %#v %v", items, err)
	}
	if items[0].UpdateID != "9" || items[0].Status != statusPending {
		t.Fatalf("unexpected item %#v", items[0])
	}
}

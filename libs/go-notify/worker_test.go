package go_notify

import (
	"context"
	"errors"
	"testing"
	"time"

	goerror "github.com/nigussolomon/go-util/libs/go-error"
	"gorm.io/gorm"
)

func stringPointer(value string) *string { return &value }

func workerService(t *testing.T, mailer Mailer, opts *WorkerOptions) *Service {
	t.Helper()
	service, err := New(Options{DB: testDB(t), Mailer: mailer, Worker: opts})
	if err != nil {
		t.Fatal(err)
	}
	return service
}

func notificationByEvent(t *testing.T, db *gorm.DB, eventID string) Notification {
	t.Helper()
	var record Notification
	if err := db.Where("event_id = ?", eventID).First(&record).Error; err != nil {
		t.Fatal(err)
	}
	return record
}

func waitForNotificationStatus(t *testing.T, db *gorm.DB, id, status string) Notification {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		var record Notification
		if err := db.Where("id = ?", id).First(&record).Error; err == nil && record.Status == status {
			return record
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("notification %s never reached %s", id, status)
	return Notification{}
}

func TestWorkerDeliversEnqueuedEmail(t *testing.T) {
	mailer := &fakeMailer{}
	service := workerService(t, mailer, &WorkerOptions{Enabled: true, PollInterval: 10 * time.Millisecond, Concurrency: 1})
	if err := service.EnqueueEmailWithEvent(
		EmailPayload{To: []string{"a@example.com"}, Subject: "queued", Text: "body"}, "user-1", "event-enqueue"); err != nil {
		t.Fatal(err)
	}
	worker := service.StartWorkers()
	record := notificationByEvent(t, service.db, "event-enqueue")
	waitForNotificationStatus(t, service.db, record.ID, "delivered")
	if err := worker.Close(); err != nil {
		t.Fatal(err)
	}
	if len(mailer.sent) != 1 {
		t.Fatalf("sends = %d, want 1", len(mailer.sent))
	}
}

func TestConcurrentWorkersClaimOneDelivery(t *testing.T) {
	mailer := &fakeMailer{}
	service := workerService(t, mailer, &WorkerOptions{Enabled: true, PollInterval: 10 * time.Millisecond, Concurrency: 3})
	if err := service.EnqueueEmailWithEvent(
		EmailPayload{To: []string{"a@example.com"}, Subject: "once", Text: "body"}, "user-1", "event-once"); err != nil {
		t.Fatal(err)
	}
	worker := service.StartWorkers()
	record := notificationByEvent(t, service.db, "event-once")
	waitForNotificationStatus(t, service.db, record.ID, "delivered")
	if err := worker.Close(); err != nil {
		t.Fatal(err)
	}
	if len(mailer.sent) != 1 {
		t.Fatalf("sends = %d, want exactly one", len(mailer.sent))
	}
}

func TestClaimRecoversExpiredLease(t *testing.T) {
	mailer := &fakeMailer{}
	service := workerService(t, mailer, nil)
	if err := service.EnqueueEmailWithEvent(
		EmailPayload{To: []string{"a@example.com"}, Subject: "lease", Text: "body"}, "user-1", "event-lease"); err != nil {
		t.Fatal(err)
	}
	owner := "worker-a"
	first, err := service.claimDeliveries(context.Background(), owner, 10, time.Minute)
	if err != nil || len(first) != 1 {
		t.Fatalf("first claim = %#v, %v", first, err)
	}
	past := time.Now().UTC().Add(-time.Minute)
	if err := service.db.Model(&Notification{}).Where("id = ?", first[0].ID).
		Update("lease_expires_at", past).Error; err != nil {
		t.Fatal(err)
	}
	second, err := service.claimDeliveries(context.Background(), "worker-b", 10, time.Minute)
	if err != nil || len(second) != 1 || second[0].ID != first[0].ID {
		t.Fatalf("expired lease was not reclaimed: %#v, %v", second, err)
	}
}

func TestRetryableAndPermanentClassification(t *testing.T) {
	service := workerService(t, &fakeMailer{}, &WorkerOptions{MaxAttempts: 3})
	for _, tc := range []struct {
		event string
		err   error
		want  string
	}{
		{event: "event-retry", err: errors.New("temporary outage"), want: "retryable"},
		{event: "event-permanent", err: goerror.Keyed(503, goerror.NotifySMTPDisabled, nil), want: "dead-letter"},
	} {
		record := Notification{
			ID: newUUID(), Channel: "email", Provider: "smtp", EventID: tc.event,
			Status: "sending", AttemptCount: 1, LeaseOwner: stringPointer("owner"),
		}
		if err := service.db.Create(&record).Error; err != nil {
			t.Fatal(err)
		}
		service.finishClaimed(context.Background(), record, "owner", nil, tc.err)
		var current Notification
		if err := service.db.Where("id = ?", record.ID).First(&current).Error; err != nil {
			t.Fatal(err)
		}
		if current.Status != tc.want {
			t.Fatalf("%s status = %q, want %q", tc.event, current.Status, tc.want)
		}
		if tc.want == "retryable" && current.NextAttemptAt == nil {
			t.Fatal("retryable delivery has no next attempt time")
		}
	}
}

func TestDeadLetterReplayIsExplicit(t *testing.T) {
	service := workerService(t, &fakeMailer{}, &WorkerOptions{})
	record := Notification{ID: newUUID(), Channel: "email", Status: "dead-letter", AttemptCount: 5}
	if err := service.db.Create(&record).Error; err != nil {
		t.Fatal(err)
	}
	if err := service.ReplayDeadLetter(context.Background(), record.ID); err != nil {
		t.Fatal(err)
	}
	var current Notification
	if err := service.db.Where("id = ?", record.ID).First(&current).Error; err != nil {
		t.Fatal(err)
	}
	if current.Status != "queued" || current.AttemptCount != 0 {
		t.Fatalf("replayed row = %#v", current)
	}
	if err := service.ReplayDeadLetter(context.Background(), record.ID); err == nil {
		t.Fatal("replaying a non-terminal row must fail")
	}
}

func TestCleanupDeliveriesIsBounded(t *testing.T) {
	service := workerService(t, &fakeMailer{}, &WorkerOptions{})
	old := time.Now().UTC().Add(-30 * 24 * time.Hour)
	for i := 0; i < 3; i++ {
		record := Notification{ID: newUUID(), Status: "delivered", SentAt: old}
		if err := service.db.Create(&record).Error; err != nil {
			t.Fatal(err)
		}
	}
	removed, err := CleanupDeliveries(context.Background(), service.db, 7*24*time.Hour, 2)
	if err != nil || removed != 2 {
		t.Fatalf("removed = %d, err = %v", removed, err)
	}
	var remaining int64
	if err := service.db.Model(&Notification{}).Count(&remaining).Error; err != nil {
		t.Fatal(err)
	}
	if remaining != 1 {
		t.Fatalf("remaining = %d, want 1", remaining)
	}
}

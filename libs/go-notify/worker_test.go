package go_notify

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"firebase.google.com/go/v4/messaging"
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

func TestWorkerDeliversFullEmailPayload(t *testing.T) {
	mailer := &fakeMailer{}
	service := workerService(t, mailer, &WorkerOptions{Enabled: true, PollInterval: 10 * time.Millisecond, Concurrency: 1})
	want := EmailPayload{
		To:      []string{"a@example.com", "b@example.com"},
		CC:      []string{"cc@example.com"},
		BCC:     []string{"bcc@example.com"},
		ReplyTo: "reply@example.com",
		Subject: "rich email",
		Text:    "plain body",
		HTML:    "<p>html body</p>",
	}
	if err := service.EnqueueEmailWithEvent(want, "user-1", "event-rich-email"); err != nil {
		t.Fatal(err)
	}
	record := notificationByEvent(t, service.db, "event-rich-email")
	if record.AttemptCount != 0 {
		t.Fatalf("queued AttemptCount = %d, want 0", record.AttemptCount)
	}
	worker := service.StartWorkers()
	delivered := waitForNotificationStatus(t, service.db, record.ID, "delivered")
	if err := worker.Close(); err != nil {
		t.Fatal(err)
	}
	if delivered.AttemptCount != 1 {
		t.Fatalf("first delivered AttemptCount = %d, want 1", delivered.AttemptCount)
	}
	if delivered.SentAt.IsZero() {
		t.Fatal("delivered SentAt must be set")
	}
	if len(mailer.sent) != 1 || !reflect.DeepEqual(mailer.sent[0], want) {
		t.Fatalf("delivered email = %#v, want %#v", mailer.sent, want)
	}
}

func TestWorkerDeliversPushPrunesDeadTokensAndEmitsUpdatedRecord(t *testing.T) {
	messenger := &fakeMessenger{responses: []*messaging.SendResponse{
		{Success: true}, {Error: fcmError{code: "messaging/registration-token-not-registered"}},
	}}
	hub := &fakeHub{}
	service, err := New(Options{
		DB: testDB(t), Messenger: messenger, Hub: hub,
		Worker: &WorkerOptions{Enabled: true, PollInterval: 10 * time.Millisecond, Concurrency: 1, MaxAttempts: 1},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := service.RegisterDeviceToken("user-1", "good-tok", string(PlatformWeb), ""); err != nil {
		t.Fatal(err)
	}
	if _, err := service.RegisterDeviceToken("user-1", "dead-tok", string(PlatformWeb), ""); err != nil {
		t.Fatal(err)
	}
	payload := PushPayload{
		Title:       "Alert",
		Body:        "Check this",
		ImageURL:    "https://img.example.com/a.png",
		ClickAction: "https://app.example.com/a",
		Data:        map[string]string{"k": "v"},
	}
	if err := service.EnqueuePushWithEvent("user-1", "evt-push-worker", payload); err != nil {
		t.Fatal(err)
	}
	record := notificationByEvent(t, service.db, "evt-push-worker")
	claimed, err := service.claimDeliveries(context.Background(), "w1", 5, time.Minute)
	if err != nil || len(claimed) != 1 {
		t.Fatalf("claimed = %#v, %v", claimed, err)
	}
	service.deliverClaimed(context.Background(), claimed[0], "w1")
	tokens, _ := service.ListDeviceTokens("user-1")
	if len(tokens) != 1 || tokens[0].Token != "good-tok" {
		t.Fatalf("dead token was not pruned in worker: %#v", tokens)
	}
	if len(messenger.messages) == 0 || messenger.messages[0].Data["k"] != "v" ||
		messenger.messages[0].Notification.ImageURL != payload.ImageURL {
		t.Fatalf("push metadata lost in worker: %#v", messenger.messages)
	}
	if messenger.lastCtx == nil {
		t.Fatal("expected context to be passed to messenger.SendEach")
	}

	// Test emitted record reflects delivered status and non-zero SentAt.
	messenger.responses = []*messaging.SendResponse{{Success: true}}
	if err := service.EnqueuePushWithEvent("user-1", "evt-push-ok", payload); err != nil {
		t.Fatal(err)
	}
	_ = notificationByEvent(t, service.db, "evt-push-ok")
	claimed2, err := service.claimDeliveries(context.Background(), "w2", 5, time.Minute)
	if err != nil || len(claimed2) != 1 {
		t.Fatalf("claimed2 = %#v, %v", claimed2, err)
	}
	service.deliverClaimed(context.Background(), claimed2[0], "w2")
	if len(hub.events) != 1 {
		t.Fatalf("hub events = %#v, want 1", hub.events)
	}
	emitted, ok := hub.events[0].payload.(*Notification)
	if !ok || emitted.Status != "delivered" || emitted.SentAt.IsZero() {
		t.Fatalf("emitted stale notification: %#v", hub.events[0].payload)
	}
	_ = record
}

func TestWorkerNilProvidersDeadLetterCleanly(t *testing.T) {
	service, err := New(Options{DB: testDB(t), Worker: &WorkerOptions{MaxAttempts: 3}})
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		channel string
		wantErr string
	}{
		{channel: "push", wantErr: string(goerror.NotifyFCMDisabled)},
		{channel: "email", wantErr: string(goerror.NotifySMTPDisabled)},
	} {
		rec := Notification{
			ID: newUUID(), Channel: tc.channel, Status: "sending",
			AttemptCount: 1, LeaseOwner: stringPointer("w"),
		}
		if err := service.db.Create(&rec).Error; err != nil {
			t.Fatal(err)
		}
		service.deliverClaimed(context.Background(), rec, "w")
		var got Notification
		if err := service.db.First(&got, "id = ?", rec.ID).Error; err != nil {
			t.Fatal(err)
		}
		if got.Status != "dead-letter" || got.Error != tc.wantErr || got.SentAt.IsZero() {
			t.Fatalf("%s got = %#v, want dead-letter/%s with SentAt", tc.channel, got, tc.wantErr)
		}
	}
}

func TestCleanupDeliveriesSkipsZeroSentAt(t *testing.T) {
	service := workerService(t, &fakeMailer{}, &WorkerOptions{})
	zero := Notification{ID: newUUID(), Status: "delivered"} // SentAt is zero time
	if err := service.db.Create(&zero).Error; err != nil {
		t.Fatal(err)
	}
	removed, err := CleanupDeliveries(context.Background(), service.db, 7*24*time.Hour, 10)
	if err != nil || removed != 0 {
		t.Fatalf("CleanupDeliveries deleted zero-SentAt row: removed=%d err=%v", removed, err)
	}
}

func TestDeliveryBackoffShiftAndOverflowSafety(t *testing.T) {
	opts := &WorkerOptions{BaseBackoff: 10 * time.Second, MaxBackoff: time.Hour}
	first := deliveryBackoff(opts, 1)
	if first < 5*time.Second || first > 10*time.Second {
		t.Fatalf("attempt 1 backoff = %v, want [5s, 10s]", first)
	}
	second := deliveryBackoff(opts, 2)
	if second < 10*time.Second || second > 20*time.Second {
		t.Fatalf("attempt 2 backoff = %v, want [10s, 20s]", second)
	}
	huge := deliveryBackoff(opts, 1000)
	if huge < 30*time.Minute || huge > time.Hour {
		t.Fatalf("attempt 1000 backoff = %v, want [30m, 1h]", huge)
	}
}

func TestNotificationIndexesExist(t *testing.T) {
	db := testDB(t)
	if !db.Migrator().HasIndex(&Notification{}, "idx_notifications_user_created") {
		t.Fatal("missing composite index idx_notifications_user_created")
	}
	for _, field := range []string{"Status", "NextAttemptAt", "LeaseExpiresAt", "SentAt"} {
		if !db.Migrator().HasIndex(&Notification{}, field) {
			t.Fatalf("missing index on Notification.%s", field)
		}
	}
}

func TestReserveNotificationReclaimClearsLeaseOwnerAndGuardsTerminalStates(t *testing.T) {
	service := workerService(t, &fakeMailer{}, &WorkerOptions{})
	payload := EmailPayload{To: []string{"a@example.com"}, Subject: "Hello", Text: "Body"}
	hash := notificationPayloadHash(payload)
	input := notificationInput{
		UserID: nullableString("user-1"), Channel: "email", Provider: "smtp",
		Title: payload.Subject, Subject: payload.Subject, Body: payload.Text,
		To: "a@example.com", Metadata: emailMetadata(payload),
	}

	// Part A: Reclaiming an expired sending lease must clear lease_owner.
	expired := time.Now().UTC().Add(-time.Minute)
	keyA := notificationDedupeKey("evt-reclaim-owner", "user-1", "email", "a@example.com")
	rowA := Notification{
		ID: newUUID(), UserID: nullableString("user-1"), Channel: "email", Provider: "smtp",
		EventID: "evt-reclaim-owner", DedupeKey: &keyA, PayloadHash: hash,
		Status: "sending", AttemptCount: 1,
		LeaseOwner: stringPointer("crashed-worker"), LeaseExpiresAt: &expired,
	}
	if err := service.db.Create(&rowA).Error; err != nil {
		t.Fatal(err)
	}
	resA, err := service.reserveNotification("evt-reclaim-owner", "user-1", "email", "a@example.com", hash, input, "sending")
	if err != nil {
		t.Fatalf("reclaim failed: %v", err)
	}
	if resA.replay {
		t.Fatal("expected reclaim, got replay")
	}
	if resA.record.LeaseOwner != nil {
		t.Fatalf("in-memory LeaseOwner = %v, want nil", *resA.record.LeaseOwner)
	}
	var gotA Notification
	if err := service.db.First(&gotA, "id = ?", rowA.ID).Error; err != nil {
		t.Fatal(err)
	}
	if gotA.LeaseOwner != nil {
		t.Fatalf("persisted LeaseOwner = %v, want nil", *gotA.LeaseOwner)
	}

	// Part B: If the row transitions to delivered between read and reclaim UPDATE,
	// the reclaim UPDATE must not overwrite the terminal state.
	keyB := notificationDedupeKey("evt-concurrent-delivered", "user-1", "email", "a@example.com")
	rowB := Notification{
		ID: newUUID(), UserID: nullableString("user-1"), Channel: "email", Provider: "smtp",
		EventID: "evt-concurrent-delivered", DedupeKey: &keyB, PayloadHash: hash,
		Status: "sending", AttemptCount: 1,
		LeaseOwner: stringPointer("finishing-worker"), LeaseExpiresAt: &expired,
	}
	if err := service.db.Create(&rowB).Error; err != nil {
		t.Fatal(err)
	}

	fired := false
	cbName := "test:concurrent_deliver_before_reclaim"
	if err := service.db.Callback().Query().After("gorm:query").Register(cbName, func(tx *gorm.DB) {
		if fired || tx.Statement.Table != "notifications" {
			return
		}
		if rec, ok := tx.Statement.Dest.(*Notification); !ok || rec.ID != rowB.ID {
			return
		}
		fired = true
		// Simulate the finishing worker completing delivery after reserveNotification
		// read the expired sending row and before it runs the reclaim UPDATE.
		_ = service.db.Session(&gorm.Session{SkipHooks: true}).
			Exec("UPDATE notifications SET status = 'delivered', lease_owner = NULL, lease_expires_at = NULL WHERE id = ?", rowB.ID).Error
	}); err != nil {
		t.Fatal(err)
	}
	defer func() {
		_ = service.db.Callback().Query().Remove(cbName)
	}()

	resB, err := service.reserveNotification("evt-concurrent-delivered", "user-1", "email", "a@example.com", hash, input, "sending")
	if err != nil {
		t.Fatalf("reserveNotification returned unexpected error: %v", err)
	}
	if !resB.replay || resB.record == nil || resB.record.Status != "delivered" {
		t.Fatalf("expected replay of delivered row, got replay=%v record=%#v", resB.replay, resB.record)
	}
	var gotB Notification
	if err := service.db.First(&gotB, "id = ?", rowB.ID).Error; err != nil {
		t.Fatal(err)
	}
	if gotB.Status != "delivered" {
		t.Fatalf("persisted status = %q, want delivered", gotB.Status)
	}
}

func TestNotificationMetadataSanitizedInHistoryAndEmitButPreservedInDB(t *testing.T) {
	db := testDB(t)
	hub := &fakeHub{}
	messenger := &fakeMessenger{responses: []*messaging.SendResponse{{Success: true}}}
	mailer := &fakeMailer{}
	service, err := New(Options{DB: db, Hub: hub, Messenger: messenger, Mailer: mailer})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := service.RegisterDeviceToken("user-1", "tok-1", "web", ""); err != nil {
		t.Fatal(err)
	}

	if err := service.Email(EmailPayload{
		To:      []string{"user@example.com"},
		CC:      []string{"cc@example.com"},
		BCC:     []string{"secret-bcc@example.com"},
		Subject: "Notice",
		Text:    "Hello",
	}, "user-1"); err != nil {
		t.Fatal(err)
	}
	if _, err := service.Push("user-1", PushPayload{
		Title:       "Alert",
		Body:        "Check this",
		ImageURL:    "https://example.com/img.png",
		ClickAction: "/items/1",
		Data:        map[string]string{"orderId": "42"},
	}); err != nil {
		t.Fatal(err)
	}

	if len(hub.events) != 2 {
		t.Fatalf("hub events = %d, want 2", len(hub.events))
	}
	for _, ev := range hub.events {
		rec, ok := ev.payload.(*Notification)
		if !ok {
			t.Fatalf("unexpected hub payload type: %T", ev.payload)
		}
		if _, leaked := rec.Metadata["bcc"]; leaked {
			t.Fatalf("WebSocket emit leaked bcc: %#v", rec.Metadata)
		}
		if _, leaked := rec.Metadata[pushEnvelopeKey]; leaked {
			t.Fatalf("WebSocket emit leaked %s: %#v", pushEnvelopeKey, rec.Metadata)
		}
	}

	history, err := service.GetNotifications(NotifyHistoryQuery{UserID: "user-1"})
	if err != nil {
		t.Fatal(err)
	}
	if len(history.Data) != 2 {
		t.Fatalf("history count = %d, want 2", len(history.Data))
	}
	for _, rec := range history.Data {
		if _, leaked := rec.Metadata["bcc"]; leaked {
			t.Fatalf("GetNotifications leaked bcc: %#v", rec.Metadata)
		}
		if _, leaked := rec.Metadata[pushEnvelopeKey]; leaked {
			t.Fatalf("GetNotifications leaked %s: %#v", pushEnvelopeKey, rec.Metadata)
		}
	}

	// Verify DB rows retain internal delivery metadata for worker use.
	var rawRows []Notification
	if err := db.Where("user_id = ?", "user-1").Find(&rawRows).Error; err != nil {
		t.Fatal(err)
	}
	foundBCC, foundPushEnv := false, false
	for _, row := range rawRows {
		if row.Channel == "email" {
			if _, ok := row.Metadata["bcc"]; ok {
				foundBCC = true
			}
		}
		if row.Channel == "push" {
			if _, ok := row.Metadata[pushEnvelopeKey]; ok {
				foundPushEnv = true
			}
		}
	}
	if !foundBCC || !foundPushEnv {
		t.Fatalf("expected DB rows to retain bcc (%v) and %s (%v)", foundBCC, pushEnvelopeKey, foundPushEnv)
	}
}

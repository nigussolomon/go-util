package go_notify

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	goerror "github.com/nigussolomon/go-util/libs/go-error"
	"gorm.io/gorm"
)

// defaultDeliveryErrorClassifier treats provider/configuration errors as
// permanent; transient or unknown errors are retried. Provider error text is
// never returned to storage or logs.
func defaultDeliveryErrorClassifier(err error) DeliveryFailureKind {
	if appErr, ok := goerror.As(err); ok {
		switch appErr.Key {
		case goerror.NotifyFCMDisabled, goerror.NotifySMTPDisabled,
			goerror.NotifyInvalidConfig, goerror.NotifyDeviceTokenInvalid:
			return DeliveryPermanent
		}
	}
	return DeliveryRetryable
}

// EnqueuePushWithEvent stores a queued push delivery without sending it. The
// configured worker pool, when running, claims and sends it.
func (s *Service) EnqueuePushWithEvent(userID, eventID string, payload PushPayload) error {
	if strings.TrimSpace(eventID) == "" {
		return goerror.Keyed(http.StatusBadRequest, goerror.ValidationFailed, nil)
	}
	if s.messenger == nil {
		return goerror.Keyed(http.StatusServiceUnavailable, goerror.NotifyFCMDisabled, nil)
	}
	input := notificationInput{
		UserID: &userID, Channel: "push", Provider: "fcm",
		Title: payload.Title, Body: payload.Body, Metadata: payload.Data,
	}
	_, err := s.reserveNotification(eventID, userID, "push", userID, notificationPayloadHash(payload), input, "queued")
	return err
}

// EnqueueEmailWithEvent stores a queued email delivery without sending it.
func (s *Service) EnqueueEmailWithEvent(payload EmailPayload, userID, eventID string) error {
	if strings.TrimSpace(eventID) == "" {
		return goerror.Keyed(http.StatusBadRequest, goerror.ValidationFailed, nil)
	}
	if s.mailer == nil {
		return goerror.Keyed(http.StatusServiceUnavailable, goerror.NotifySMTPDisabled, nil)
	}
	to := joinAddresses(payload.To)
	input := notificationInput{
		UserID: nullableString(userID), Channel: "email", Provider: "smtp",
		Title: payload.Subject, Subject: payload.Subject,
		Body: firstNonEmpty(payload.Text, payload.HTML), To: to,
	}
	_, err := s.reserveNotification(eventID, userID, "email", to, notificationPayloadHash(payload), input, "queued")
	return err
}

// Worker owns the bounded delivery goroutines. Close stops them and waits.
type Worker struct {
	cancel context.CancelFunc
	done   chan struct{}
}

// StartWorkers starts the configured worker pool. It is a no-op when Worker is
// absent or disabled; the returned Worker is still safe to close.
func (s *Service) StartWorkers() *Worker {
	ctx, cancel := context.WithCancel(context.Background())
	worker := &Worker{cancel: cancel, done: make(chan struct{})}
	opts := s.opts.Worker
	if opts == nil || !opts.Enabled || opts.Concurrency <= 0 {
		cancel()
		close(worker.done)
		return worker
	}
	var wg sync.WaitGroup
	for i := 0; i < opts.Concurrency; i++ {
		wg.Add(1)
		// Each worker owns a distinct lease identity. A shared owner would let
		// a worker whose claim CAS lost read another worker's claimed rows.
		owner := newUUID()
		go func() {
			defer wg.Done()
			s.work(ctx, owner)
		}()
	}
	go func() {
		wg.Wait()
		close(worker.done)
	}()
	return worker
}

// Close stops all workers and waits for in-flight deliveries to finish.
func (w *Worker) Close() error {
	w.cancel()
	<-w.done
	return nil
}

func (s *Service) work(ctx context.Context, owner string) {
	opts := s.opts.Worker
	ticker := time.NewTicker(opts.PollInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
		claimed, err := s.claimDeliveries(ctx, owner, opts.BatchSize, opts.LeaseTTL)
		if err != nil {
			s.logger.ErrorContext(ctx, "go-notify: delivery claim failed", "error", err)
			continue
		}
		for _, record := range claimed {
			s.deliverClaimed(ctx, record, owner)
		}
	}
}

// claimDeliveries atomically leases due rows. A repeated or expired lease can
// be reclaimed by another process; the CAS update ensures only one worker wins.
func (s *Service) claimDeliveries(ctx context.Context, owner string, batch int, ttl time.Duration) ([]Notification, error) {
	now := time.Now().UTC()
	where := "status = ? OR (status = ? AND next_attempt_at <= ?) OR (status = ? AND lease_expires_at < ?)"
	args := []any{"queued", "retryable", now, "sending", now}
	var ids []string
	if err := s.db.WithContext(ctx).Model(&Notification{}).
		Where(where, args...).Order("created_at ASC").Limit(batch).Pluck("id", &ids).Error; err != nil {
		return nil, err
	}
	if len(ids) == 0 {
		return nil, nil
	}
	lease := now.Add(ttl)
	claimArgs := append([]any{}, args...)
	claimArgs = append([]any{ids}, claimArgs...)
	result := s.db.WithContext(ctx).Model(&Notification{}).
		Where("id IN ? AND ("+where+")", claimArgs...).
		Updates(map[string]any{
			"status": "sending", "lease_owner": owner, "lease_expires_at": lease,
			"next_attempt_at": nil, "attempt_count": gorm.Expr("attempt_count + 1"),
		})
	if result.Error != nil {
		return nil, result.Error
	}
	var records []Notification
	if err := s.db.WithContext(ctx).
		Where("id IN ? AND lease_owner = ? AND status = ?", ids, owner, "sending").
		Find(&records).Error; err != nil {
		return nil, err
	}
	return records, nil
}

func (s *Service) deliverClaimed(ctx context.Context, record Notification, owner string) {
	var result *SendPushResult
	var err error
	switch record.Channel {
	case "push":
		var userID string
		if record.UserID != nil {
			userID = *record.UserID
		}
		tokens, listErr := s.ListDeviceTokens(userID)
		if listErr != nil {
			err = listErr
			break
		}
		if len(tokens) == 0 {
			err = goerror.Keyed(http.StatusBadRequest, goerror.NotifyDeviceTokenInvalid, nil)
			break
		}
		payload := PushPayload{Title: record.Title, Body: record.Body, Data: stringMap(record.Metadata)}
		sendResult := s.sendToTokens(tokens, payload)
		result = &sendResult
		if sendResult.FailureCount > 0 {
			err = fmt.Errorf("%d delivery failure(s)", sendResult.FailureCount)
		}
	case "email":
		payload := EmailPayload{To: []string{record.To}, Subject: record.Subject, Text: record.Body}
		err = s.mailer.Send(payload)
	default:
		err = fmt.Errorf("unsupported notification channel")
	}
	s.finishClaimed(ctx, record, owner, result, err)
}

func (s *Service) finishClaimed(ctx context.Context, record Notification, owner string, result *SendPushResult, err error) {
	opts := s.opts.Worker
	status := "delivered"
	message := ""
	kind := DeliveryRetryable
	if err != nil {
		kind = s.opts.Classifier(err)
		if kind == DeliveryPermanent || record.AttemptCount >= opts.MaxAttempts {
			status = "dead-letter"
		} else {
			status = "retryable"
		}
		// Store a category, never raw provider text which may contain secrets.
		message = string(kind)
		if appErr, ok := goerror.As(err); ok {
			message = string(appErr.Key)
		}
	}
	updates := map[string]any{
		"status": status, "error": message,
		"lease_owner": nil, "lease_expires_at": nil, "next_attempt_at": nil,
	}
	if status == "retryable" {
		updates["next_attempt_at"] = time.Now().UTC().Add(deliveryBackoff(opts, record.AttemptCount))
	}
	if result != nil {
		body, marshalErr := json.Marshal(result)
		if marshalErr != nil {
			s.logger.ErrorContext(ctx, "go-notify: delivery result encoding failed", "error", marshalErr)
			return
		}
		updates["result_json"] = body
	}
	updated := s.db.WithContext(ctx).Model(&Notification{}).
		Where("id = ? AND status = ? AND lease_owner = ?", record.ID, "sending", owner).
		Updates(updates)
	if updated.Error != nil {
		s.logger.ErrorContext(ctx, "go-notify: delivery completion failed", "error", updated.Error)
		return
	}
	if updated.RowsAffected == 1 && status == "delivered" {
		s.emitNotification(&record)
	}
}

func deliveryBackoff(opts *WorkerOptions, attempt int) time.Duration {
	shift := attempt
	if shift > 10 {
		shift = 10
	}
	backoff := opts.BaseBackoff * time.Duration(1<<uint(shift))
	if backoff > opts.MaxBackoff {
		backoff = opts.MaxBackoff
	}
	// Jitter spreads retries without a shared random source.
	jitter := time.Duration(time.Now().UnixNano() % int64(backoff/2+1))
	return backoff/2 + jitter
}

func stringMap(values map[string]any) map[string]string {
	if len(values) == 0 {
		return nil
	}
	result := make(map[string]string, len(values))
	for key, value := range values {
		result[key] = fmt.Sprint(value)
	}
	return result
}

// ReplayDeadLetter explicitly requeues a terminal delivery with a fresh
// attempt budget. It is the only supported way to retry a dead-letter row.
func (s *Service) ReplayDeadLetter(ctx context.Context, id string) error {
	now := time.Now().UTC()
	result := s.db.WithContext(ctx).Model(&Notification{}).
		Where("id = ? AND status IN ?", id, []string{"dead-letter", "permanent"}).
		Updates(map[string]any{
			"status": "queued", "attempt_count": 0, "error": "",
			"next_attempt_at": now, "lease_owner": nil, "lease_expires_at": nil,
		})
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		return goerror.Keyed(http.StatusNotFound, goerror.NotFound, nil)
	}
	return nil
}

// CleanupDeliveries deletes terminal deliveries older than retention in bounded
// batches and returns the number removed.
func CleanupDeliveries(ctx context.Context, db *gorm.DB, retention time.Duration, batch int) (int64, error) {
	if db == nil {
		return 0, fmt.Errorf("go-notify: DB is required")
	}
	if retention <= 0 {
		retention = 7 * 24 * time.Hour
	}
	if batch <= 0 {
		batch = 100
	}
	var ids []string
	err := db.WithContext(ctx).Model(&Notification{}).
		Where("status IN ? AND sent_at < ?", []string{"delivered", "dead-letter", "sent"}, time.Now().UTC().Add(-retention)).
		Limit(batch).Pluck("id", &ids).Error
	if err != nil || len(ids) == 0 {
		return 0, err
	}
	result := db.WithContext(ctx).Where("id IN ?", ids).Delete(&Notification{})
	return result.RowsAffected, result.Error
}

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
	"gorm.io/gorm/clause"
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
		Title: payload.Title, Body: payload.Body, Metadata: pushMetadata(payload),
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
		Metadata: emailMetadata(payload),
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
	drain := false
	for {
		if drain {
			if ctx.Err() != nil {
				return
			}
			drain = false
		} else {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
		}
		claimed, err := s.claimDeliveries(ctx, owner, opts.BatchSize, opts.LeaseTTL)
		if err != nil {
			s.logger.ErrorContext(ctx, "go-notify: delivery claim failed", "error", err)
			continue
		}
		for _, record := range claimed {
			s.deliverClaimed(ctx, record, owner)
		}
		if opts.BatchSize > 0 && len(claimed) >= opts.BatchSize {
			drain = true
		}
	}
}

// claimDeliveries atomically leases due rows. On Postgres it uses FOR UPDATE
// SKIP LOCKED inside a transaction to avoid contention; on other dialects (such
// as SQLite) it falls back to a compare-and-swap update.
func (s *Service) claimDeliveries(ctx context.Context, owner string, batch int, ttl time.Duration) ([]Notification, error) {
	now := time.Now().UTC()
	where := "status = ? OR (status = ? AND next_attempt_at <= ?) OR (status = ? AND lease_expires_at < ?)"
	args := []any{"queued", "retryable", now, "sending", now}
	lease := now.Add(ttl)

	if s.db.Dialector != nil && s.db.Dialector.Name() == "postgres" {
		var records []Notification
		err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
			var locked []Notification
			if err := tx.Clauses(clause.Locking{Strength: "UPDATE", Options: "SKIP LOCKED"}).
				Where(where, args...).Order("created_at ASC").Limit(batch).Find(&locked).Error; err != nil {
				return err
			}
			if len(locked) == 0 {
				return nil
			}
			ids := make([]string, len(locked))
			for i := range locked {
				ids[i] = locked[i].ID
			}
			if err := tx.Model(&Notification{}).Where("id IN ?", ids).Updates(map[string]any{
				"status": "sending", "lease_owner": owner, "lease_expires_at": lease,
				"next_attempt_at": nil, "attempt_count": gorm.Expr("attempt_count + 1"),
			}).Error; err != nil {
				return err
			}
			for i := range locked {
				locked[i].Status = "sending"
				locked[i].LeaseOwner = &owner
				locked[i].LeaseExpiresAt = &lease
				locked[i].NextAttemptAt = nil
				locked[i].AttemptCount++
			}
			records = locked
			return nil
		})
		return records, err
	}

	var ids []string
	if err := s.db.WithContext(ctx).Model(&Notification{}).
		Where(where, args...).Order("created_at ASC").Limit(batch).Pluck("id", &ids).Error; err != nil {
		return nil, err
	}
	if len(ids) == 0 {
		return nil, nil
	}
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
		if s.messenger == nil {
			err = goerror.Keyed(http.StatusServiceUnavailable, goerror.NotifyFCMDisabled, nil)
			break
		}
		var userID string
		if record.UserID != nil {
			userID = *record.UserID
		}
		tokens, listErr := s.listDeviceTokens(ctx, userID)
		if listErr != nil {
			err = listErr
			break
		}
		if len(tokens) == 0 {
			err = goerror.Keyed(http.StatusBadRequest, goerror.NotifyDeviceTokenInvalid, nil)
			break
		}
		payload := pushPayloadFromRecord(record)
		sendResult := s.sendToTokens(ctx, tokens, payload)
		result = &sendResult
		dead := s.deadTokens(sendResult)
		if len(dead) > 0 {
			if pruneErr := s.db.WithContext(ctx).Where("token IN ?", dead).Delete(&DeviceToken{}).Error; pruneErr != nil {
				s.logger.ErrorContext(ctx, "failed to prune dead device tokens", "error", pruneErr)
			} else {
				s.logger.InfoContext(ctx, "pruned invalid device tokens", "count", len(dead))
			}
		}
		if sendResult.FailureCount > 0 {
			err = fmt.Errorf("%d delivery failure(s)", sendResult.FailureCount)
		}
	case "email":
		if s.mailer == nil {
			err = goerror.Keyed(http.StatusServiceUnavailable, goerror.NotifySMTPDisabled, nil)
			break
		}
		payload := emailPayloadFromRecord(record)
		err = sendEmailWithContext(ctx, s.mailer, payload)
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
	now := time.Now().UTC()
	updates := map[string]any{
		"status": status, "error": message,
		"lease_owner": nil, "lease_expires_at": nil, "next_attempt_at": nil,
	}
	var sentAt *time.Time
	if status == "delivered" || status == "sent" || status == "dead-letter" {
		sentAt = &now
		updates["sent_at"] = now
	}
	if status == "retryable" {
		nextAttempt := now.Add(deliveryBackoff(opts, record.AttemptCount))
		updates["next_attempt_at"] = nextAttempt
	}
	var resultBody []byte
	if result != nil {
		body, marshalErr := json.Marshal(result)
		if marshalErr != nil {
			s.logger.ErrorContext(ctx, "go-notify: delivery result encoding failed", "error", marshalErr)
			return
		}
		resultBody = body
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
		record.Status = status
		record.Error = message
		record.LeaseOwner = nil
		record.LeaseExpiresAt = nil
		record.NextAttemptAt = nil
		if sentAt != nil {
			record.SentAt = *sentAt
		}
		if resultBody != nil {
			record.ResultJSON = resultBody
		}
		s.emitNotification(&record)
	}
}

func deliveryBackoff(opts *WorkerOptions, attempt int) time.Duration {
	base := opts.BaseBackoff
	if base <= 0 {
		base = 30 * time.Second
	}
	maxBackoff := opts.MaxBackoff
	if maxBackoff <= 0 {
		maxBackoff = time.Hour
	}
	if base > maxBackoff {
		base = maxBackoff
	}
	shift := attempt - 1
	if shift < 0 {
		shift = 0
	}
	if shift > 30 {
		shift = 30
	}
	backoff := base
	for i := 0; i < shift; i++ {
		if backoff >= maxBackoff/2 {
			backoff = maxBackoff
			break
		}
		backoff *= 2
	}
	if backoff > maxBackoff {
		backoff = maxBackoff
	}
	// Jitter spreads retries without a shared random source.
	half := backoff / 2
	jitter := time.Duration(time.Now().UnixNano() % int64(half+1))
	if jitter < 0 {
		jitter = -jitter
	}
	return half + jitter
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
		Where("status IN ? AND sent_at > ? AND sent_at < ?",
			[]string{"delivered", "dead-letter", "sent"},
			time.Unix(0, 0).UTC(),
			time.Now().UTC().Add(-retention)).
		Limit(batch).Pluck("id", &ids).Error
	if err != nil || len(ids) == 0 {
		return 0, err
	}
	result := db.WithContext(ctx).Where("id IN ?", ids).Delete(&Notification{})
	return result.RowsAffected, result.Error
}

package go_notify

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"strings"
	"time"

	goerror "github.com/nigussolomon/go-util/libs/go-error"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const notificationLease = 5 * time.Minute

type notificationReservation struct {
	record *Notification
	replay bool
}

func notificationPayloadHash(value any) string {
	body, _ := json.Marshal(value)
	sum := sha256.Sum256(body)
	return hex.EncodeToString(sum[:])
}

func notificationDedupeKey(eventID, userID, channel, recipient string) string {
	sum := sha256.Sum256([]byte(eventID + "\x00" + userID + "\x00" + channel + "\x00" + recipient))
	return hex.EncodeToString(sum[:])
}

func (s *Service) reserveNotification(eventID, userID, channel, recipient, payloadHash string, input notificationInput, status string) (notificationReservation, error) {
	eventID = strings.TrimSpace(eventID)
	if eventID == "" {
		return notificationReservation{}, nil
	}
	if len(eventID) > 128 || strings.IndexFunc(eventID, func(r rune) bool {
		return r < 0x21 || r > 0x7e
	}) >= 0 {
		return notificationReservation{}, goerror.Keyed(http.StatusBadRequest, goerror.IdempotencyInvalidKey, nil)
	}
	key := notificationDedupeKey(eventID, userID, channel, recipient)
	now := time.Now().UTC()
	lease := now.Add(notificationLease)
	attemptCount := 1
	if status == "queued" {
		attemptCount = 0
	}
	record := &Notification{
		ID: newUUID(), UserID: nullableString(userID), Channel: channel,
		Provider: input.Provider, EventID: eventID,
		PayloadHash: payloadHash, DedupeKey: &key, Status: status, AttemptCount: attemptCount,
		NextAttemptAt: &now,
		Title:         input.Title, Body: input.Body, Subject: input.Subject, To: recipient,
		Metadata: cloneMetadata(input.Metadata),
	}
	if status == "sending" {
		record.LeaseExpiresAt = &lease
	}
	created := s.db.Clauses(clause.OnConflict{DoNothing: true}).Create(record)
	if created.Error != nil {
		return notificationReservation{}, created.Error
	}
	if created.RowsAffected == 1 {
		return notificationReservation{record: record}, nil
	}

	var existing Notification
	if err := s.db.Where("dedupe_key = ?", key).First(&existing).Error; err != nil {
		return notificationReservation{}, err
	}
	if existing.PayloadHash != payloadHash {
		return notificationReservation{}, goerror.Keyed(http.StatusConflict, goerror.IdempotencyConflict, nil)
	}
	if existing.Status == "sending" {
		if existing.LeaseExpiresAt != nil && existing.LeaseExpiresAt.After(now) {
			return notificationReservation{}, goerror.Keyed(http.StatusTooEarly, goerror.IdempotencyInProgress, nil)
		}
		// Expired in-flight lease falls through to the atomic reclaim below.
	} else if existing.Status == "delivered" || existing.Status == "sent" || existing.Status == status {
		return notificationReservation{record: &existing, replay: true}, nil
	}
	updates := map[string]any{
		"status":           status,
		"lease_owner":      nil,
		"lease_expires_at": nil,
		"next_attempt_at":  now,
	}
	if status == "sending" {
		updates["attempt_count"] = gorm.Expr("attempt_count + 1")
		updates["lease_expires_at"] = lease
	}
	updated := s.db.Model(&Notification{}).
		Where("id = ? AND status NOT IN ? AND (status <> ? OR lease_expires_at IS NULL OR lease_expires_at <= ?)",
			existing.ID, []string{"delivered", "sent"}, "sending", now).
		Updates(updates)
	if updated.Error != nil {
		return notificationReservation{}, updated.Error
	}
	if updated.RowsAffected != 1 {
		var current Notification
		if err := s.db.Where("id = ?", existing.ID).First(&current).Error; err == nil &&
			(current.Status == "delivered" || current.Status == "sent") {
			return notificationReservation{record: &current, replay: true}, nil
		}
		return notificationReservation{}, goerror.Keyed(http.StatusTooEarly, goerror.IdempotencyInProgress, nil)
	}
	existing.Status = status
	existing.LeaseOwner = nil
	existing.LeaseExpiresAt = nil
	if status == "sending" {
		existing.AttemptCount++
		existing.LeaseExpiresAt = &lease
	}
	return notificationReservation{record: &existing}, nil
}

func (s *Service) finishNotification(record *Notification, status, message string, result *SendPushResult) error {
	now := time.Now().UTC()
	updates := map[string]any{
		"status": status, "error": message, "lease_expires_at": nil,
		"next_attempt_at": nil, "sent_at": now,
	}
	var resultBody []byte
	if result != nil {
		body, err := json.Marshal(result)
		if err != nil {
			return err
		}
		resultBody = body
		updates["result_json"] = body
	}
	err := s.db.Model(&Notification{}).Where("id = ? AND status = ?", record.ID, "sending").Updates(updates).Error
	if err == nil {
		record.Status = status
		record.Error = message
		record.LeaseExpiresAt = nil
		record.NextAttemptAt = nil
		record.SentAt = now
		if resultBody != nil {
			record.ResultJSON = resultBody
		}
	}
	return err
}

func (s *Service) replayPushResult(record *Notification) (SendPushResult, error) {
	var result SendPushResult
	if len(record.ResultJSON) == 0 {
		return result, nil
	}
	if err := json.Unmarshal(record.ResultJSON, &result); err != nil {
		return SendPushResult{}, err
	}
	return result, nil
}

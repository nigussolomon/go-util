package go_notify

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	"firebase.google.com/go/v4/messaging"
	goerror "github.com/nigussolomon/go-util/libs/go-error"
	"gorm.io/gorm"
)

type Service struct {
	db        *gorm.DB
	opts      Options
	messenger Messenger
	mailer    Mailer
	hub       Hub
	logger    *slog.Logger
}

type inMemoryHub struct {
	mu       sync.RWMutex
	handlers []func(userID, event string, payload any)
}

func (h *inMemoryHub) Register(handler func(userID, event string, payload any)) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.handlers = append(h.handlers, handler)
}

func (h *inMemoryHub) EmitToUser(userID, event string, payload any) {
	h.mu.RLock()
	defer h.mu.RUnlock()
	for _, handler := range h.handlers {
		handler(userID, event, payload)
	}
}

func New(opts Options) (*Service, error) {
	if opts.DB == nil {
		return nil, fmt.Errorf("go-notify: DB is required")
	}
	if opts.Controller == nil {
		opts.Controller = &ControllerOptions{Enable: true}
	}
	if opts.Controller.Path == "" {
		opts.Controller.Path = "notify"
	}
	if opts.Socket != nil && opts.Socket.Path == "" {
		opts.Socket.Path = "/notify/ws"
	}
	if opts.Socket != nil && opts.Socket.TokenQueryParam == "" {
		opts.Socket.TokenQueryParam = "token"
	}
	if opts.AdminPermission == "" {
		opts.AdminPermission = "admin.access"
	}
	if opts.Worker != nil {
		if opts.Worker.PollInterval <= 0 {
			opts.Worker.PollInterval = 5 * time.Second
		}
		if opts.Worker.BatchSize <= 0 {
			opts.Worker.BatchSize = 20
		}
		if opts.Worker.Concurrency <= 0 {
			opts.Worker.Concurrency = 2
		}
		if opts.Worker.MaxAttempts <= 0 {
			opts.Worker.MaxAttempts = 5
		}
		if opts.Worker.LeaseTTL <= 0 {
			opts.Worker.LeaseTTL = notificationLease
		}
		if opts.Worker.BaseBackoff <= 0 {
			opts.Worker.BaseBackoff = 30 * time.Second
		}
		if opts.Worker.MaxBackoff <= 0 {
			opts.Worker.MaxBackoff = time.Hour
		}
	}
	if opts.Classifier == nil {
		opts.Classifier = defaultDeliveryErrorClassifier
	}
	if opts.Logger == nil {
		opts.Logger = slog.Default()
	}
	if opts.Hub == nil {
		opts.Hub = &inMemoryHub{}
	}

	var messenger Messenger
	if opts.Messenger != nil {
		messenger = opts.Messenger
	} else if opts.FCM != nil && opts.FCM.Enabled {
		var err error
		messenger, err = newMessenger(opts.FCM)
		if err != nil {
			return nil, err
		}
	}

	var mailer Mailer
	if opts.Mailer != nil {
		mailer = opts.Mailer
	} else if opts.SMTP != nil && opts.SMTP.Enabled {
		var err error
		mailer, err = newMailer(opts.SMTP)
		if err != nil {
			return nil, err
		}
	}

	return &Service{
		db: opts.DB, opts: opts, messenger: messenger,
		mailer: mailer, hub: opts.Hub, logger: opts.Logger,
	}, nil
}

// RegisterDeviceToken upserts a registration token for its owner. A different
// user cannot claim an existing token; that raises NOTIFY_DEVICE_TOKEN_INVALID.
func (s *Service) RegisterDeviceToken(userID, token, platform string, deviceID string) (*DeviceToken, error) {
	var existing DeviceToken
	err := s.db.Where("token = ?", token).First(&existing).Error
	now := time.Now().UTC()
	if err == nil {
		// A token is a bearer credential: another caller must not be able to
		// move it to their own account by re-registering the same string.
		// Ownership transfers only through the owner's explicit unregister.
		if existing.UserID != "" && existing.UserID != userID {
			return nil, goerror.Keyed(http.StatusNotFound, goerror.NotifyDeviceTokenInvalid, nil)
		}
		existing.UserID = userID
		if platform != "" {
			existing.Platform = platform
		}
		if deviceID != "" {
			existing.DeviceID = &deviceID
		}
		existing.UpdatedAt = now
		return &existing, s.db.Save(&existing).Error
	}
	if err != gorm.ErrRecordNotFound {
		return nil, err
	}
	if platform == "" {
		platform = string(PlatformWeb)
	}
	record := &DeviceToken{
		ID: newUUID(), UserID: userID, Token: token,
		Platform: platform, DeviceID: nullableString(deviceID),
		CreatedAt: now, UpdatedAt: now,
	}
	return record, s.db.Create(record).Error
}

func (s *Service) UnregisterDeviceToken(userID, token string) (bool, error) {
	var record DeviceToken
	if err := s.db.Where("token = ?", token).First(&record).Error; err != nil {
		if err == gorm.ErrRecordNotFound {
			return false, nil
		}
		return false, err
	}
	if record.UserID != userID {
		return false, goerror.Keyed(404, goerror.NotifyDeviceTokenInvalid, nil)
	}
	return true, s.db.Delete(&record).Error
}

func (s *Service) ListDeviceTokens(userID string) ([]DeviceToken, error) {
	var tokens []DeviceToken
	err := s.db.Where("user_id = ?", userID).Order("created_at ASC").Find(&tokens).Error
	return tokens, err
}

// Push sends to all of a user's tokens, records one history row, and prunes
// tokens that FCM reports as permanently invalid.
func (s *Service) Push(userID string, payload PushPayload) (SendPushResult, error) {
	return s.push(userID, payload)
}

// PushWithEvent sends a push notification with durable business-event
// deduplication. Reusing eventID replays the stored result.
func (s *Service) PushWithEvent(userID, eventID string, payload PushPayload) (SendPushResult, error) {
	if strings.TrimSpace(eventID) == "" {
		return s.Push(userID, payload)
	}
	tokens, err := s.ListDeviceTokens(userID)
	if err != nil {
		return SendPushResult{}, err
	}
	if s.messenger == nil {
		return SendPushResult{}, goerror.Keyed(503, goerror.NotifyFCMDisabled, nil)
	}
	input := notificationInput{
		UserID: &userID, Channel: "push", Provider: "fcm",
		Title: payload.Title, Body: payload.Body, Metadata: payload.Data,
	}
	reservation, err := s.reserveNotification(eventID, userID, "push", userID, notificationPayloadHash(payload), input, "sending")
	if err != nil {
		return SendPushResult{}, err
	}
	if reservation.replay {
		return s.replayPushResult(reservation.record)
	}
	var result SendPushResult
	if len(tokens) == 0 {
		result = SendPushResult{}
		if err := s.finishNotification(reservation.record, "retryable", "no device tokens registered", &result); err != nil {
			return result, err
		}
		return result, nil
	}
	result = s.sendToTokens(tokens, payload)
	status := "delivered"
	if result.FailureCount > 0 {
		status = "retryable"
	}
	message := ""
	if result.FailureCount > 0 {
		message = fmt.Sprintf("%d delivery(ies) failed", result.FailureCount)
	}
	if err := s.finishNotification(reservation.record, status, message, &result); err != nil {
		return result, err
	}
	s.emitNotification(reservation.record)
	dead := s.deadTokens(result)
	if len(dead) > 0 {
		_ = s.db.Where("token IN ?", dead).Delete(&DeviceToken{}).Error
	}
	return result, nil
}

func (s *Service) push(userID string, payload PushPayload) (SendPushResult, error) {
	tokens, err := s.ListDeviceTokens(userID)
	if err != nil {
		return SendPushResult{}, err
	}
	if len(tokens) == 0 {
		message := fmt.Sprintf("No device tokens registered for user %s", userID)
		s.logger.Warn(message)
		_, recordErr := s.recordNotification(notificationInput{
			UserID: &userID, Channel: "push", Provider: "fcm",
			Title: payload.Title, Body: payload.Body, Metadata: payload.Data,
			Status: "failed", Error: message,
		})
		return SendPushResult{}, recordErr
	}
	if s.messenger == nil {
		return SendPushResult{}, goerror.Keyed(503, goerror.NotifyFCMDisabled, nil)
	}

	result := s.sendToTokens(tokens, payload)
	_, recordErr := s.recordNotification(notificationInput{
		UserID: &userID, Channel: "push", Provider: "fcm",
		Title: payload.Title, Body: payload.Body, Metadata: payload.Data,
		Result: &result,
	})
	if recordErr != nil {
		return result, recordErr
	}

	dead := s.deadTokens(result)
	if len(dead) > 0 {
		if err := s.db.Where("token IN ?", dead).Delete(&DeviceToken{}).Error; err != nil {
			s.logger.Error("failed to prune dead device tokens", "error", err)
		} else {
			s.logger.Info("pruned invalid device tokens", "count", len(dead))
		}
	}
	return result, nil
}

// PushToToken is a fire-and-forget send: no recipient user, so no live stream.
func (s *Service) PushToToken(token string, payload PushPayload) (SendPushResult, error) {
	if s.messenger == nil {
		return SendPushResult{}, goerror.Keyed(503, goerror.NotifyFCMDisabled, nil)
	}
	result := s.sendToTokens([]DeviceToken{{Token: token}}, payload)
	_, err := s.recordNotification(notificationInput{
		Channel: "push", Provider: "fcm", Title: payload.Title,
		Body: payload.Body, To: token, Metadata: payload.Data, Result: &result,
	})
	return result, err
}

func (s *Service) sendToTokens(tokens []DeviceToken, payload PushPayload) SendPushResult {
	results := make([]PushResult, 0, len(tokens))
	successCount := 0
	for start := 0; start < len(tokens); start += fcmBatchLimit {
		end := start + fcmBatchLimit
		if end > len(tokens) {
			end = len(tokens)
		}
		chunk := tokens[start:end]
		messages := make([]*messaging.Message, 0, len(chunk))
		for _, token := range chunk {
			messages = append(messages, buildMessage(token.Token, payload))
		}
		batch, err := s.messenger.SendEach(context.Background(), messages)
		if err != nil {
			message := err.Error()
			for _, token := range chunk {
				results = append(results, PushResult{Token: token.Token, Error: message})
			}
			continue
		}
		for index, response := range batch.Responses {
			if index >= len(chunk) {
				break
			}
			if response.Success {
				successCount++
				results = append(results, PushResult{Token: chunk[index].Token, Success: true})
				continue
			}
			code, message := "", "Unknown FCM error"
			if response.Error != nil {
				message = response.Error.Error()
				if coded, ok := response.Error.(interface{ Code() string }); ok {
					code = coded.Code()
				}
			}
			results = append(results, PushResult{Token: chunk[index].Token, Code: code, Error: message})
		}
	}
	return SendPushResult{SuccessCount: successCount, FailureCount: len(results) - successCount, Results: results}
}

func (s *Service) deadTokens(result SendPushResult) []string {
	var tokens []string
	for _, entry := range result.Results {
		if !entry.Success && deadTokenCodes[entry.Code] {
			tokens = append(tokens, entry.Token)
		}
	}
	return tokens
}

// Email sends through SMTP and records the outcome (failed rows are kept).
func (s *Service) Email(payload EmailPayload, userID string) error {
	return s.email(payload, userID)
}

// EmailWithEvent sends an email with durable business-event deduplication.
// Reusing eventID does not send the message again after delivery.
func (s *Service) EmailWithEvent(payload EmailPayload, userID, eventID string) error {
	if strings.TrimSpace(eventID) == "" {
		return s.Email(payload, userID)
	}
	if s.mailer == nil {
		return goerror.Keyed(503, goerror.NotifySMTPDisabled, nil)
	}
	to := joinAddresses(payload.To)
	input := notificationInput{
		UserID: nullableString(userID), Channel: "email", Provider: "smtp",
		Title: payload.Subject, Subject: payload.Subject,
		Body: firstNonEmpty(payload.Text, payload.HTML), To: to,
	}
	reservation, err := s.reserveNotification(eventID, userID, "email", to, notificationPayloadHash(payload), input, "sending")
	if err != nil {
		return err
	}
	if reservation.replay {
		return nil
	}
	if err := s.mailer.Send(payload); err != nil {
		_ = s.finishNotification(reservation.record, "retryable", err.Error(), nil)
		return err
	}
	if err := s.finishNotification(reservation.record, "delivered", "", nil); err != nil {
		return err
	}
	s.emitNotification(reservation.record)
	return nil
}

func (s *Service) email(payload EmailPayload, userID string) error {
	if s.mailer == nil {
		return goerror.Keyed(503, goerror.NotifySMTPDisabled, nil)
	}
	to := joinAddresses(payload.To)
	input := notificationInput{
		UserID: nullableString(userID), Channel: "email", Provider: "smtp",
		Title: payload.Subject, Subject: payload.Subject,
		Body: firstNonEmpty(payload.Text, payload.HTML), To: to, Status: "sent",
	}
	if err := s.mailer.Send(payload); err != nil {
		input.Status = "failed"
		input.Error = err.Error()
		_, _ = s.recordNotification(input)
		return err
	}
	_, err := s.recordNotification(input)
	return err
}

func (s *Service) emitNotification(record *Notification) {
	if record.UserID != nil {
		s.hub.EmitToUser(*record.UserID, NotificationCreatedEvent, record)
	}
}

func (s *Service) GetNotifications(query NotifyHistoryQuery) (ListResult, error) {
	page, limit := query.Page, query.Limit
	if page <= 0 {
		page = 1
	}
	if limit <= 0 {
		limit = 20
	}
	if limit > maxNotifyListLimit {
		limit = maxNotifyListLimit
	}
	db := s.db.Model(&Notification{})
	if query.UserID != "" {
		db = db.Where("user_id = ?", query.UserID)
	}
	if query.Channel != "" {
		db = db.Where("channel = ?", query.Channel)
	}
	var total int64
	if err := db.Session(&gorm.Session{}).Count(&total).Error; err != nil {
		return ListResult{}, err
	}
	var data []Notification
	if err := db.Order("created_at DESC").Offset((page - 1) * limit).Limit(limit).Find(&data).Error; err != nil {
		return ListResult{}, err
	}
	return ListResult{Data: data, Meta: map[string]any{
		"page": page, "limit": limit, "total": total,
		"totalPages": int((total + int64(limit) - 1) / int64(limit)),
	}}, nil
}

type notificationInput struct {
	UserID   *string
	Channel  string
	Provider string
	Title    string
	Body     string
	Subject  string
	To       string
	Status   string
	Error    string
	Metadata map[string]string
	Result   *SendPushResult
}

func (s *Service) recordNotification(input notificationInput) (*Notification, error) {
	status := input.Status
	if status == "" {
		status = "sent"
		if input.Result != nil && input.Result.FailureCount > 0 {
			status = "failed"
		}
	}
	errMessage := input.Error
	if errMessage == "" && input.Result != nil && input.Result.FailureCount > 0 {
		errMessage = fmt.Sprintf("%d delivery(ies) failed", input.Result.FailureCount)
	}
	metadata := make(map[string]any, len(input.Metadata))
	for key, value := range input.Metadata {
		metadata[key] = value
	}
	record := &Notification{
		ID: newUUID(), UserID: input.UserID, Channel: input.Channel,
		Provider: input.Provider, Title: input.Title, Body: input.Body,
		Subject: input.Subject, To: input.To, Status: status, Error: errMessage,
		Metadata: metadata, SentAt: time.Now().UTC(),
	}
	if err := s.db.Create(record).Error; err != nil {
		return nil, err
	}
	if record.UserID != nil {
		s.hub.EmitToUser(*record.UserID, NotificationCreatedEvent, record)
	}
	return record, nil
}

func nullableString(value string) *string {
	if value == "" {
		return nil
	}
	return &value
}

func joinAddresses(values []string) string {
	result := ""
	for index, value := range values {
		if index > 0 {
			result += ", "
		}
		result += value
	}
	return result
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if value != "" {
			return value
		}
	}
	return ""
}

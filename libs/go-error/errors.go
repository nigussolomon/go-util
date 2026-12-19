// Package goerror provides standardized, localized, generic error responses
// for the go-util ecosystem. Every failure rendered through LocalizedErrorHandler
// carries a stable ErrorKey, a translated message, and a status code — never SQL,
// stack traces, or raw input.
package goerror

import (
	"errors"
	"net/http"
)

// ErrorKey is the single source of truth for stable error codes.
type ErrorKey string

const (
	InternalError                    ErrorKey = "INTERNAL_ERROR"
	NotFound                         ErrorKey = "NOT_FOUND"
	ValidationFailed                 ErrorKey = "VALIDATION_FAILED"
	AuthUnauthorized                 ErrorKey = "AUTH_UNAUTHORIZED"
	AuthPermissionDenied             ErrorKey = "AUTH_PERMISSION_DENIED"
	AuthUserNotFound                 ErrorKey = "AUTH_USER_NOT_FOUND"
	AuthUserAlreadyExists            ErrorKey = "AUTH_USER_ALREADY_EXISTS"
	AuthInvalidCredentials           ErrorKey = "AUTH_INVALID_CREDENTIALS"
	AuthPasswordWeak                 ErrorKey = "AUTH_PASSWORD_WEAK"
	AuthRoleAlreadyExists            ErrorKey = "AUTH_ROLE_ALREADY_EXISTS"
	CRUDEntityNotFound               ErrorKey = "CRUD_ENTITY_NOT_FOUND"
	CRUDRelationNotFound             ErrorKey = "CRUD_RELATION_NOT_FOUND"
	CRUDInvalidFilter                ErrorKey = "CRUD_INVALID_FILTER"
	CRUDInvalidSort                  ErrorKey = "CRUD_INVALID_SORT"
	CRUDOwnershipForbidden           ErrorKey = "CRUD_OWNERSHIP_FORBIDDEN"
	CRUDOwnershipNotFound            ErrorKey = "CRUD_OWNERSHIP_NOT_FOUND"
	CRUDStatusInvalidTransition      ErrorKey = "CRUD_STATUS_INVALID_TRANSITION"
	CRUDStatusRequired               ErrorKey = "CRUD_STATUS_REQUIRED"
	CRUDApprovalNotFound             ErrorKey = "CRUD_APPROVAL_NOT_FOUND"
	CRUDApprovalIllegalTransition    ErrorKey = "CRUD_APPROVAL_ILLEGAL_TRANSITION"
	CRUDApprovalResubmitNotSatisfied ErrorKey = "CRUD_APPROVAL_RESUBMIT_NOT_SATISFIED"
	FileNotFound                     ErrorKey = "FILE_NOT_FOUND"
	FileInvalidMime                  ErrorKey = "FILE_INVALID_MIME"
	FileInvalidSort                  ErrorKey = "FILE_INVALID_SORT"
	FileTooLarge                     ErrorKey = "FILE_TOO_LARGE"
	FileUploadNotConfirmed           ErrorKey = "FILE_UPLOAD_NOT_CONFIRMED"
	FileChecksumMismatch             ErrorKey = "FILE_CHECKSUM_MISMATCH"
	FileOwnershipForbidden           ErrorKey = "FILE_OWNERSHIP_FORBIDDEN"
	NotifyDeviceTokenInvalid         ErrorKey = "NOTIFY_DEVICE_TOKEN_INVALID"
	NotifySocketDisabled             ErrorKey = "NOTIFY_SOCKET_DISABLED"
	NotifyFCMDisabled                ErrorKey = "NOTIFY_FCM_DISABLED"
	NotifySMTPDisabled               ErrorKey = "NOTIFY_SMTP_DISABLED"
	NotifyInvalidConfig              ErrorKey = "NOTIFY_INVALID_CONFIG"
	IdempotencyKeyRequired           ErrorKey = "IDEMPOTENCY_KEY_REQUIRED"
	IdempotencyInvalidKey            ErrorKey = "IDEMPOTENCY_INVALID_KEY"
	IdempotencyConflict              ErrorKey = "IDEMPOTENCY_CONFLICT"
	IdempotencyInProgress            ErrorKey = "IDEMPOTENCY_IN_PROGRESS"
	IdempotencyStoreUnavailable      ErrorKey = "IDEMPOTENCY_STORE_UNAVAILABLE"
	IdempotencyResponseTooLarge      ErrorKey = "IDEMPOTENCY_RESPONSE_TOO_LARGE"
	DBDuplicateEntry                 ErrorKey = "DB_DUPLICATE_ENTRY"
	DBQueryFailed                    ErrorKey = "DB_QUERY_FAILED"
	BotSlugConflict                  ErrorKey = "BOT_SLUG_CONFLICT"
	BotDisabled                      ErrorKey = "BOT_DISABLED"
	BotSecretMismatch                ErrorKey = "BOT_SECRET_MISMATCH"
	BotQueueUnavailable              ErrorKey = "BOT_QUEUE_UNAVAILABLE"
	BotUpdateNotFound                ErrorKey = "BOT_UPDATE_NOT_FOUND"
	BotInvalidTransition             ErrorKey = "BOT_INVALID_TRANSITION"
	BotPayloadTooLarge               ErrorKey = "BOT_PAYLOAD_TOO_LARGE"
	BotSendFailed                    ErrorKey = "BOT_SEND_FAILED"
	BotRateLimited                   ErrorKey = "BOT_RATE_LIMITED"
	BotAuditUnavailable              ErrorKey = "BOT_AUDIT_UNAVAILABLE"
)

// Sentinel errors for non-keyed conditions. They map to generic keys while
// preserving their original message (the Go analogue of NestJS HttpException).
var (
	ErrValidation       = errors.New("validation failed")
	ErrNotFound         = errors.New("not found")
	ErrUnauthorized     = errors.New("unauthorized")
	ErrPermissionDenied = errors.New("permission denied")
)

// AppError is the canonical error type. Params are interpolated into the
// translated message; SafeDetails are emitted ONLY when debug is enabled. Err
// is a wrapped cause for logging and is never serialized.
type AppError struct {
	StatusCode  int
	Key         ErrorKey
	Params      map[string]any
	SafeDetails any
	Err         error
}

func (e *AppError) Error() string {
	if e == nil {
		return "<nil>"
	}
	msg := defaultI18n.Translate(e.Key, e.Params, defaultI18n.defaultLang)
	if e.Err != nil {
		return msg + ": " + e.Err.Error()
	}
	return msg
}

func (e *AppError) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Err
}

// Keyed builds an AppError with a stable key. Params must contain safe values
// only (e.g. lengths, codes) — never raw user input. SafeDetails are redacted
// from client responses unless debug is enabled.
func Keyed(status int, key ErrorKey, params map[string]any, safeDetails ...any) *AppError {
	var detail any
	if len(safeDetails) > 0 {
		detail = safeDetails[0]
	}
	return &AppError{StatusCode: status, Key: key, Params: params, SafeDetails: detail}
}

// New wraps an arbitrary error as a generic INTERNAL_ERROR. The cause is kept
// for server-side logging and is never sent to the client.
func New(err error) *AppError {
	return &AppError{StatusCode: http.StatusInternalServerError, Key: InternalError, Err: err}
}

// As extracts an *AppError from err, including wrapped errors.
func As(err error) (*AppError, bool) {
	var appErr *AppError
	ok := errors.As(err, &appErr)
	return appErr, ok
}

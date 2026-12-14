package go_notify

import (
	"context"
	"log/slog"

	firebase "firebase.google.com/go/v4"
	"firebase.google.com/go/v4/messaging"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

// Options configures the notification service. A non-nil feature block means
// "enabled" for that provider (matching nest-util), with an explicit Enabled
// flag preserved for naming parity.
type Options struct {
	DB *gorm.DB // required: device-token and notification tables

	FCM  *FCMOptions
	SMTP *SMTPOptions

	Socket     *SocketOptions
	Controller *ControllerOptions

	// CurrentUserResolver extracts the caller from gin.Context. Default reads
	// go-auth's AuthUser by reflection (no import dependency).
	CurrentUserResolver func(*gin.Context) *NotifyUser
	// Authorizer is implemented by go-auth; applies per-endpoint permissions.
	Authorizer Authorizer
	// AdminPermission identifies callers allowed to target another user via a
	// request's userId field. Default "admin.access".
	AdminPermission string

	// Verifier validates socket handshake tokens when Socket.Authorize is nil.
	// go-auth can implement this without importing the library here.
	Verifier TokenVerifier
	// Messenger overrides FCM delivery (tests or a custom provider).
	Messenger Messenger
	// Mailer overrides SMTP delivery (tests or a pre-built transport).
	Mailer Mailer
	// Hub overrides the WebSocket fan-out (tests or a custom stream).
	Hub Hub

	Logger *slog.Logger
}

type FCMOptions struct {
	Enabled bool
	// App is a pre-initialized firebase app. Empty means construct from the
	// credential fields below.
	App *firebase.App
	// Service-account fields (used when App is nil).
	ProjectID   string
	ClientEmail string
	PrivateKey  string
}

type SMTPOptions struct {
	Enabled bool
	Host    string
	Port    int
	Secure  bool
	User    string
	Pass    string
	From    From
}

type From struct {
	Name    string
	Address string
}

type SocketOptions struct {
	Enable          bool
	Path            string // WebSocket route; default "/notify/ws"
	TokenQueryParam string // default "token"
	// Authorize replaces go-auth JWT verification. Required when go-auth is not installed.
	Authorize func(token string) (string, error)
}

type ControllerOptions struct {
	Enable      bool // default true
	Path        string
	Permissions NotifyPermissions
}

type NotifyPermissions struct {
	Devices string
	Push    string
	Email   string
	History string
	Mine    string
}

type NotifyUser struct {
	ID          any
	Permissions []string
	Raw         any
}

type Authorizer interface {
	Require(permission string) gin.HandlerFunc
}

// Messenger is the FCM seam. Responses are indexed per message.
type Messenger interface {
	SendEach(ctx context.Context, messages []*messaging.Message) (*messaging.BatchResponse, error)
}

// Mailer is the SMTP seam.
type Mailer interface {
	Send(payload EmailPayload) error
}

// Hub is the real-time fan-out seam.
type Hub interface {
	EmitToUser(userID, event string, payload any)
	Register(handler func(userID, event string, payload any))
}

// TokenVerifier resolves a socket handshake token to a user ID.
type TokenVerifier interface {
	Verify(token string) (string, error)
}

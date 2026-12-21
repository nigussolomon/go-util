package gobot

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	goerror "github.com/nigussolomon/go-util/libs/go-error"
	"gorm.io/gorm"
)

const (
	maxNameLen  = 200
	maxTokenLen = 4096
)

// WorkerOptions controls the durable queue worker introduced in Phase 2. Its
// defaults are validated here so callers fail fast on bad configuration.
type WorkerOptions struct {
	PoolSize        int
	BatchSize       int
	PollInterval    time.Duration
	LeaseTTL        time.Duration
	MaxAttempts     int
	BaseBackoff     time.Duration
	MaxBackoff      time.Duration
	MaxPayloadBytes int64
	ShutdownGrace   time.Duration
}

// Options configures a Service. Zero values are defaulted where safe; missing
// DB, cipher, handler, or adapters fail construction.
type Options struct {
	DB               *gorm.DB
	Cipher           TokenCipher
	Handler          Handler
	Adapters         map[Channel]ChannelAdapter
	Queue            Queue
	Metrics          Metrics
	Worker           *WorkerOptions
	WebhookBaseURL   string
	MaxMetadataBytes int64
	Controller       *ControllerOptions
	AuditReader      AuditReader
	Logger           *slog.Logger
}

// ControllerOptions describes the management API surface. It is consumed when
// management routes are registered in Phase 3.
type ControllerOptions struct {
	Path            string
	WebUIPath       string
	Permissions     BotPermissions
	Authorizer      Authorizer
	SendAllowlist   []string
	RateLimitPerMin int
}

// BotPermissions maps management endpoints to go-auth permission strings.
// Empty strings deny access: go-bot fails closed.
type BotPermissions struct {
	Read   string
	Write  string
	Delete string
	Ops    string
	Audit  string
	Send   string
}

// Service is the go-bot capability. Construct it with New.
type Service struct {
	opts     Options
	store    Store
	queue    Queue
	cipher   TokenCipher
	adapters map[Channel]ChannelAdapter
	handler  Handler
	metrics  Metrics
	limiter  *sendLimiter
	logger   *slog.Logger
}

// New validates configuration and constructs a Service. It never starts HTTP
// routes or a worker; those are explicit registrations in later phases.
func New(opts Options) (*Service, error) {
	if opts.MaxMetadataBytes < 0 {
		return nil, fmt.Errorf("gobot: MaxMetadataBytes must be positive")
	}
	opts = withDefaults(opts)
	if opts.DB == nil {
		return nil, fmt.Errorf("gobot: DB is required")
	}
	if opts.Cipher == nil {
		return nil, fmt.Errorf("gobot: Cipher is required")
	}
	if opts.Handler == nil {
		return nil, fmt.Errorf("gobot: Handler is required")
	}
	if len(opts.Adapters) == 0 {
		return nil, fmt.Errorf("gobot: at least one ChannelAdapter is required")
	}
	for channel, adapter := range opts.Adapters {
		if !ValidChannel(channel) {
			return nil, fmt.Errorf("gobot: unsupported channel %q", channel)
		}
		if adapter == nil || adapter.Name() != channel {
			return nil, fmt.Errorf("gobot: adapter mismatch for channel %q", channel)
		}
	}
	if err := validateWorker(*opts.Worker); err != nil {
		return nil, err
	}
	if opts.MaxMetadataBytes <= 0 {
		return nil, fmt.Errorf("gobot: MaxMetadataBytes must be positive")
	}
	if opts.Queue == nil {
		opts.Queue = NewGORMQueue(opts.DB)
	}
	if opts.Metrics == nil {
		opts.Metrics = slogMetrics{logger: opts.Logger}
	}
	return &Service{
		opts:     opts,
		store:    NewGORMStore(opts.DB),
		queue:    opts.Queue,
		cipher:   opts.Cipher,
		adapters: opts.Adapters,
		handler:  opts.Handler,
		metrics:  opts.Metrics,
		limiter:  newSendLimiter(opts.Controller.RateLimitPerMin),
		logger:   opts.Logger,
	}, nil
}

func withDefaults(opts Options) Options {
	if opts.Worker == nil {
		opts.Worker = &WorkerOptions{
			PoolSize:        4,
			BatchSize:       32,
			PollInterval:    500 * time.Millisecond,
			LeaseTTL:        30 * time.Second,
			MaxAttempts:     5,
			BaseBackoff:     time.Second,
			MaxBackoff:      5 * time.Minute,
			MaxPayloadBytes: 256 * 1024,
			ShutdownGrace:   10 * time.Second,
		}
	} else {
		cp := *opts.Worker
		opts.Worker = &cp
	}
	if opts.MaxMetadataBytes == 0 {
		opts.MaxMetadataBytes = 64 * 1024
	}
	if opts.Logger == nil {
		opts.Logger = slog.Default()
	}
	if opts.Controller == nil {
		opts.Controller = &ControllerOptions{
			Path:            "bots",
			WebUIPath:       "bots/ui",
			RateLimitPerMin: 20,
		}
	} else {
		cp := *opts.Controller
		if cp.SendAllowlist != nil {
			cp.SendAllowlist = append([]string(nil), cp.SendAllowlist...)
		}
		opts.Controller = &cp
	}
	if opts.Controller.Path == "" {
		opts.Controller.Path = "bots"
	}
	if opts.Controller.WebUIPath == "" {
		opts.Controller.WebUIPath = "bots/ui"
	}
	if opts.Controller.RateLimitPerMin <= 0 {
		opts.Controller.RateLimitPerMin = 20
	}
	return opts
}

func validateWorker(w WorkerOptions) error {
	switch {
	case w.PoolSize < 1 || w.PoolSize > 64:
		return fmt.Errorf("gobot: Worker.PoolSize must be 1..64")
	case w.BatchSize < 1 || w.BatchSize > 256:
		return fmt.Errorf("gobot: Worker.BatchSize must be 1..256")
	case w.PollInterval < 100*time.Millisecond:
		return fmt.Errorf("gobot: Worker.PollInterval must be at least 100ms")
	case w.LeaseTTL < 5*time.Second:
		return fmt.Errorf("gobot: Worker.LeaseTTL must be at least 5s")
	case w.MaxAttempts < 1 || w.MaxAttempts > 20:
		return fmt.Errorf("gobot: Worker.MaxAttempts must be 1..20")
	case w.BaseBackoff <= 0, w.MaxBackoff < w.BaseBackoff:
		return fmt.Errorf("gobot: invalid worker backoff bounds")
	case w.MaxPayloadBytes <= 0:
		return fmt.Errorf("gobot: Worker.MaxPayloadBytes must be positive")
	case w.ShutdownGrace < 0:
		return fmt.Errorf("gobot: Worker.ShutdownGrace cannot be negative")
	}
	return nil
}

// Migrate creates go-bot's tables. It is safe to call repeatedly.
func (s *Service) Migrate(db *gorm.DB) error {
	return Migrate(db)
}

// RegisterBot stores a new bot and returns the one-time provisioning details.
// The Telegram token is encrypted before it reaches the store; the plaintext
// webhook secret is returned here and never persisted.
func (s *Service) RegisterBot(ctx context.Context, in RegisterBotInput) (*Provisioning, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	name := strings.TrimSpace(in.Name)
	if name == "" || len(name) > maxNameLen {
		return nil, invalid("name must be 1..%d characters", maxNameLen)
	}
	if !ValidChannel(in.Channel) {
		return nil, invalid("unsupported channel")
	}
	if _, ok := s.adapters[in.Channel]; !ok {
		return nil, invalid("channel has no registered adapter")
	}
	token := strings.TrimSpace(in.Token)
	if token == "" || len(token) > maxTokenLen {
		return nil, invalid("invalid bot token")
	}
	if err := validateMetadata(in.Metadata, s.opts.MaxMetadataBytes); err != nil {
		return nil, err
	}

	id, err := randomID()
	if err != nil {
		return nil, err
	}
	slug, err := newSlug()
	if err != nil {
		return nil, err
	}
	secret, err := newSecret()
	if err != nil {
		return nil, err
	}
	ciphertext, err := s.cipher.Encrypt(ctx, id, []byte(token))
	if err != nil {
		return nil, err
	}

	bot := &Bot{
		ID:       id,
		Channel:  in.Channel,
		Name:     name,
		Slug:     slug,
		Metadata: cloneJSON(in.Metadata),
		Enabled:  true,
	}
	if err := s.store.Create(ctx, bot, ciphertext, hashSecret(secret)); err != nil {
		return nil, err
	}
	s.logger.Info("bot registered", "bot_id", bot.ID, "channel", bot.Channel)
	return s.provisioning(bot, secret), nil
}

// ListBots returns a bounded, paginated registry listing.
func (s *Service) ListBots(ctx context.Context, q BotQuery) (ListResult[Bot], error) {
	items, total, err := s.store.List(ctx, q)
	if err != nil {
		return ListResult[Bot]{}, err
	}
	return ListResult[Bot]{Items: items, Total: total}, nil
}

// GetBot returns a bot by ID. Credentials are never included.
func (s *Service) GetBot(ctx context.Context, id string) (*Bot, error) {
	if strings.TrimSpace(id) == "" {
		return nil, invalid("bot id is required")
	}
	return s.store.Get(ctx, id)
}

// UpdateBot applies the mutable subset of a bot record.
func (s *Service) UpdateBot(ctx context.Context, id string, in UpdateBotInput) (*Bot, error) {
	if strings.TrimSpace(id) == "" {
		return nil, invalid("bot id is required")
	}
	bot, err := s.store.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	if in.Name != nil {
		name := strings.TrimSpace(*in.Name)
		if name == "" || len(name) > maxNameLen {
			return nil, invalid("name must be 1..%d characters", maxNameLen)
		}
		bot.Name = name
	}
	if in.Metadata != nil {
		if err := validateMetadata(*in.Metadata, s.opts.MaxMetadataBytes); err != nil {
			return nil, err
		}
		bot.Metadata = cloneJSON(*in.Metadata)
	}
	if in.Enabled != nil {
		bot.Enabled = *in.Enabled
	}
	if err := s.store.Update(ctx, bot); err != nil {
		return nil, err
	}
	s.logger.Info("bot updated", "bot_id", bot.ID, "enabled", bot.Enabled)
	return bot, nil
}

// DeleteBot removes a bot and its queued updates in one transaction.
func (s *Service) DeleteBot(ctx context.Context, id string) error {
	if strings.TrimSpace(id) == "" {
		return invalid("bot id is required")
	}
	if err := s.store.Delete(ctx, id); err != nil {
		return err
	}
	s.logger.Info("bot deleted", "bot_id", id)
	return nil
}

// RotateSecret replaces a bot's webhook secret. The old secret stops working
// immediately; the new plaintext is returned once.
func (s *Service) RotateSecret(ctx context.Context, id string) (*Provisioning, error) {
	if strings.TrimSpace(id) == "" {
		return nil, invalid("bot id is required")
	}
	bot, err := s.store.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	secret, err := newSecret()
	if err != nil {
		return nil, err
	}
	if err := s.store.SetSecretHash(ctx, id, hashSecret(secret)); err != nil {
		return nil, err
	}
	s.logger.Info("bot secret rotated", "bot_id", id)
	return s.provisioning(bot, secret), nil
}

// Send delivers a message through the bot's channel adapter. In v1 routing is
// by Telegram slug; a channel-aware variant arrives with additional channels.
func (s *Service) Send(ctx context.Context, slug string, msg OutboundMessage) error {
	if !ValidSlug(slug) {
		return invalid("invalid bot slug")
	}
	bot, err := s.store.GetByRoute(ctx, ChannelTelegram, slug)
	if err != nil {
		return err
	}
	if !bot.Enabled {
		return goerror.Keyed(http.StatusConflict, goerror.BotDisabled, nil)
	}
	if strings.TrimSpace(msg.ChatID) == "" || strings.TrimSpace(msg.Text) == "" {
		return invalid("chat id and text are required")
	}
	adapter, ok := s.adapters[bot.Channel]
	if !ok {
		return invalid("channel has no registered adapter")
	}
	ciphertext, err := s.store.TokenCipherText(ctx, bot.ID)
	if err != nil {
		return err
	}
	token, err := s.cipher.Decrypt(ctx, bot.ID, ciphertext)
	if err != nil {
		return err
	}
	if err := adapter.Send(ctx, string(token), bot, msg); err != nil {
		s.metrics.Observe("send", "failed", string(bot.Channel))
		return goerror.Keyed(http.StatusBadGateway, goerror.BotSendFailed, nil)
	}
	s.metrics.Observe("send", "sent", string(bot.Channel))
	return nil
}

// TelegramToken decrypts the stored Telegram token for a bot. This is an
// identity-verifier seam: callers such as go-auth may verify Telegram Mini App
// initData without duplicating or storing bot tokens in auth configuration.
func (s *Service) TelegramToken(ctx context.Context, botID string) (string, error) {
	if strings.TrimSpace(botID) == "" {
		return "", invalid("bot id is required")
	}
	bot, err := s.store.Get(ctx, botID)
	if err != nil {
		return "", err
	}
	if bot.Channel != ChannelTelegram {
		return "", invalid("bot is not Telegram")
	}
	if !bot.Enabled {
		return "", goerror.Keyed(http.StatusConflict, goerror.BotDisabled, nil)
	}
	ciphertext, err := s.store.TokenCipherText(ctx, bot.ID)
	if err != nil {
		return "", err
	}
	token, err := s.cipher.Decrypt(ctx, bot.ID, ciphertext)
	if err != nil {
		return "", err
	}
	return string(token), nil
}

// QueueStatus returns bounded counts and the oldest waiting age for a bot.
func (s *Service) QueueStatus(ctx context.Context, id string) (*QueueStatus, error) {
	if strings.TrimSpace(id) == "" {
		return nil, invalid("bot id is required")
	}
	if _, err := s.store.Get(ctx, id); err != nil {
		return nil, err
	}
	return s.queue.Status(ctx, id)
}

// ListUpdates returns redacted queue rows for a bot.
func (s *Service) ListUpdates(ctx context.Context, id string, q UpdateQuery) (ListResult[UpdateItem], error) {
	if strings.TrimSpace(id) == "" {
		return ListResult[UpdateItem]{}, invalid("bot id is required")
	}
	if _, err := s.store.Get(ctx, id); err != nil {
		return ListResult[UpdateItem]{}, err
	}
	items, total, err := s.queue.List(ctx, id, q)
	if err != nil {
		return ListResult[UpdateItem]{}, err
	}
	return ListResult[UpdateItem]{Items: items, Total: total}, nil
}

// RetryUpdate requeues a failed update for another handler attempt.
func (s *Service) RetryUpdate(ctx context.Context, id, updateID string) error {
	if strings.TrimSpace(id) == "" || strings.TrimSpace(updateID) == "" {
		return invalid("bot id and update id are required")
	}
	if _, err := s.store.Get(ctx, id); err != nil {
		return err
	}
	return s.queue.Retry(ctx, id, updateID)
}

// DiscardUpdate terminally discards a failed update.
func (s *Service) DiscardUpdate(ctx context.Context, id, updateID string) error {
	if strings.TrimSpace(id) == "" || strings.TrimSpace(updateID) == "" {
		return invalid("bot id and update id are required")
	}
	if _, err := s.store.Get(ctx, id); err != nil {
		return err
	}
	return s.queue.Discard(ctx, id, updateID)
}

// Purge deletes terminal (done, failed, discarded) queue rows older than olderThan.
func (s *Service) Purge(ctx context.Context, olderThan time.Duration) (int64, error) {
	return s.queue.Purge(ctx, olderThan)
}

func (s *Service) provisioning(bot *Bot, secret string) *Provisioning {
	path := "/webhook/" + string(bot.Channel) + "/" + bot.Slug
	p := &Provisioning{Bot: bot, WebhookPath: path, SecretToken: secret}
	if base := strings.TrimSpace(s.opts.WebhookBaseURL); base != "" {
		p.WebhookURL = strings.TrimRight(base, "/") + path
	}
	return p
}

func validateMetadata(raw json.RawMessage, max int64) error {
	if len(raw) == 0 {
		return nil
	}
	if int64(len(raw)) > max {
		return invalid("metadata exceeds maximum size")
	}
	if !json.Valid(raw) {
		return invalid("metadata must be valid JSON")
	}
	return nil
}

func invalid(format string, args ...any) error {
	return goerror.Keyed(http.StatusBadRequest, goerror.ValidationFailed, nil, fmt.Sprintf(format, args...))
}

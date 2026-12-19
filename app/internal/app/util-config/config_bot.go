package utilconfig

import (
	"context"
	"encoding/base64"
	"fmt"
	"log/slog"
	"strings"

	goaudit "github.com/nigussolomon/go-util/libs/go-audit"
	gobot "github.com/nigussolomon/go-util/libs/go-bot"
	"github.com/nigussolomon/go-util/libs/go-bot/channels/telegram"
	gocrud "github.com/nigussolomon/go-util/libs/go-crud"
	"gorm.io/gorm"

	"github.com/nigussolomon/go-util-demo/internal/config"
)

// botAuditReader adapts go-crud's durable audit store to go-bot's AuditReader
// so the embedded UI can display action-only audit history per bot.
type botAuditReader struct {
	svc *gocrud.AuditService
}

func (r botAuditReader) Read(_ context.Context, q gobot.AuditQuery) ([]goaudit.Record, error) {
	limit := q.Limit
	if limit <= 0 {
		limit = 100
	}
	result, err := r.svc.FindAll(gocrud.AuditLogQuery{Entity: q.Entity, Limit: limit})
	if err != nil {
		return nil, err
	}
	out := make([]goaudit.Record, 0, len(result.Data))
	for _, row := range result.Data {
		out = append(out, goaudit.Record{
			ID:        row.ID,
			Action:    row.Action,
			Entity:    row.Entity,
			EntityID:  row.EntityID,
			Status:    row.Status,
			Timestamp: row.CreatedAt,
			Details:   row.Details,
		})
	}
	return out, nil
}

// NewBotService wires go-bot with a Telegram adapter and the demo's simple
// handler. The cipher key comes from the environment; construction fails closed
// when the key is missing or invalid so tokens are never stored in plaintext.
func NewBotService(cfg config.Config, db *gorm.DB, authorizer gobot.Authorizer, auditSvc *gocrud.AuditService) (*gobot.Service, error) {
	key, err := base64.StdEncoding.DecodeString(strings.TrimSpace(cfg.BotTokenKey))
	if err != nil {
		return nil, fmt.Errorf("config: BOT_TOKEN_ENCRYPTION_KEY must be base64: %w", err)
	}
	cipher, err := gobot.NewAESGCMCipher(key)
	if err != nil {
		return nil, fmt.Errorf("config: invalid BOT_TOKEN_ENCRYPTION_KEY: %w", err)
	}
	var allowlist []string
	for _, id := range strings.Split(cfg.BotSendAllowlist, ",") {
		if id = strings.TrimSpace(id); id != "" {
			allowlist = append(allowlist, id)
		}
	}
	service, err := gobot.New(gobot.Options{
		DB:             db,
		Cipher:         cipher,
		WebhookBaseURL: cfg.BotWebhookBaseURL,
		AuditReader:    botAuditReader{svc: auditSvc},
		Adapters: map[gobot.Channel]gobot.ChannelAdapter{
			gobot.ChannelTelegram: telegram.New(),
		},
		Handler: func(ctx context.Context, bot *gobot.Bot, update *gobot.UpdateEnvelope) error {
			slog.Default().Info("bot update received", "bot_id", bot.ID, "channel", update.Channel, "update_id", update.ID)
			return nil
		},
		Controller: &gobot.ControllerOptions{
			Authorizer:    authorizer,
			SendAllowlist: allowlist,
			Permissions: gobot.BotPermissions{
				Read: "admin.access", Write: "admin.access", Delete: "admin.access",
				Ops: "admin.access", Audit: "admin.access", Send: "admin.access",
			},
		},
	})
	if err != nil {
		return nil, err
	}
	if err := service.Migrate(db); err != nil {
		return nil, err
	}
	return service, nil
}

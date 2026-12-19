package gobot

import (
	"encoding/json"
	"time"
)

type createBotRequest struct {
	Name     string          `json:"name"`
	Channel  Channel         `json:"channel"`
	Token    string          `json:"token"`
	Metadata json.RawMessage `json:"metadata,omitempty"`
}

type updateBotRequest struct {
	Name     *string          `json:"name,omitempty"`
	Metadata *json.RawMessage `json:"metadata,omitempty"`
	Enabled  *bool            `json:"enabled,omitempty"`
}

type sendRequest struct {
	ChatID    string `json:"chatId"`
	Text      string `json:"text"`
	ParseMode string `json:"parseMode,omitempty"`
}

type botResponse struct {
	ID        string          `json:"id"`
	Channel   Channel         `json:"channel"`
	Name      string          `json:"name"`
	Slug      string          `json:"slug"`
	Metadata  json.RawMessage `json:"metadata,omitempty"`
	Enabled   bool            `json:"enabled"`
	CreatedAt time.Time       `json:"createdAt"`
	UpdatedAt time.Time       `json:"updatedAt"`
}

// provisioningResponse is the only response that contains a plaintext secret.
// Token and secret hash are intentionally absent.
type provisioningResponse struct {
	botResponse
	WebhookPath string `json:"webhookPath"`
	WebhookURL  string `json:"webhookUrl,omitempty"`
	SecretToken string `json:"secretToken"`
}

type listResponse[T any] struct {
	Items []T   `json:"items"`
	Total int64 `json:"total"`
}

func botToResponse(bot *Bot) botResponse {
	return botResponse{
		ID:        bot.ID,
		Channel:   bot.Channel,
		Name:      bot.Name,
		Slug:      bot.Slug,
		Metadata:  cloneJSON(bot.Metadata),
		Enabled:   bot.Enabled,
		CreatedAt: bot.CreatedAt,
		UpdatedAt: bot.UpdatedAt,
	}
}

func provisioningToResponse(p *Provisioning) provisioningResponse {
	return provisioningResponse{
		botResponse: botToResponse(p.Bot),
		WebhookPath: p.WebhookPath,
		WebhookURL:  p.WebhookURL,
		SecretToken: p.SecretToken,
	}
}

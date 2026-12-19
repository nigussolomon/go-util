package gobot

import (
	"context"
	"errors"
	"io"
	"net/http"

	"github.com/gin-gonic/gin"
	goerror "github.com/nigussolomon/go-util/libs/go-error"
)

var errorI18n = goerror.NewI18n(goerror.Options{})

// RegisterWebhookRoutes mounts the public webhook endpoint on rg. It has no
// session; each request is authenticated by the bot's per-webhook secret.
func (s *Service) RegisterWebhookRoutes(rg *gin.RouterGroup) {
	rg.POST("/webhook/:channel/:slug", s.handleWebhook)
}

func (s *Service) handleWebhook(c *gin.Context) {
	ctx := c.Request.Context()
	channel := Channel(c.Param("channel"))
	slug := c.Param("slug")
	if !ValidChannel(channel) || !ValidSlug(slug) {
		label := "unknown"
		if ValidChannel(channel) {
			label = string(channel)
		}
		s.metrics.Observe("webhook", "rejected", label)
		writeSecureError(c, goerror.Keyed(http.StatusNotFound, goerror.NotFound, nil))
		return
	}

	bot, err := s.store.GetByRoute(ctx, channel, slug)
	if err != nil {
		s.metrics.Observe("webhook", "rejected", string(channel))
		writeSecureError(c, err)
		return
	}
	hash, err := s.store.SecretHash(ctx, bot.ID)
	if err != nil {
		s.metrics.Observe("webhook", "rejected", string(channel))
		writeSecureError(c, err)
		return
	}
	adapter, ok := s.adapters[channel]
	if !ok {
		s.metrics.Observe("webhook", "rejected", string(channel))
		writeSecureError(c, goerror.Keyed(http.StatusNotFound, goerror.NotFound, nil))
		return
	}
	if err := adapter.Verify(c.Request, bot, hash); err != nil {
		s.metrics.Observe("webhook", "rejected", string(channel))
		writeSecureError(c, err)
		return
	}

	// A known-but-disabled bot is acknowledged so Telegram stops retrying, but
	// the update is never queued or dispatched.
	if !bot.Enabled {
		s.logger.Warn("bot webhook ignored: bot disabled", "bot_id", bot.ID, "channel", channel)
		s.metrics.Observe("webhook", "disabled", string(channel))
		c.Status(http.StatusOK)
		return
	}

	limited := http.MaxBytesReader(c.Writer, c.Request.Body, s.opts.Worker.MaxPayloadBytes)
	raw, err := io.ReadAll(limited)
	if err != nil {
		var maxBytesErr *http.MaxBytesError
		if errors.As(err, &maxBytesErr) {
			s.metrics.Observe("webhook", "payload_too_large", string(channel))
			writeSecureError(c, goerror.Keyed(http.StatusRequestEntityTooLarge, goerror.BotPayloadTooLarge, nil))
			return
		}
		s.metrics.Observe("webhook", "rejected", string(channel))
		if errors.Is(err, context.DeadlineExceeded) {
			writeSecureError(c, goerror.Keyed(http.StatusRequestTimeout, goerror.ValidationFailed, nil))
			return
		}
		writeSecureError(c, invalid("failed to read request body"))
		return
	}
	updateID, parsed, err := adapter.ParseUpdate(raw)
	if err != nil {
		s.metrics.Observe("webhook", "rejected", string(channel))
		writeSecureError(c, err)
		return
	}
	_ = parsed // typed value is recovered from the durable raw payload by the worker

	inserted, err := s.queue.Enqueue(ctx, WorkItem{
		BotID:    bot.ID,
		Channel:  channel,
		UpdateID: updateID,
		Payload:  raw,
	})
	if err != nil {
		s.metrics.Observe("webhook", "queue_unavailable", string(channel))
		writeSecureError(c, err)
		return
	}
	if !inserted {
		s.metrics.Observe("update", "duplicate", string(channel))
	}
	s.metrics.Observe("webhook", "accepted", string(channel))
	c.Status(http.StatusOK)
}

func writeSecureError(c *gin.Context, err error) {
	appErr, ok := goerror.As(err)
	if !ok || appErr == nil {
		c.AbortWithStatusJSON(http.StatusInternalServerError, gin.H{
			"status": "error", "code": string(goerror.InternalError),
			"message": "internal error", "statusCode": http.StatusInternalServerError,
		})
		return
	}
	msg := errorI18n.Translate(appErr.Key, appErr.Params, errorI18n.ResolveLang(c))
	if msg == "" {
		msg = "request failed"
	}
	c.AbortWithStatusJSON(appErr.StatusCode, gin.H{
		"status": "error", "code": string(appErr.Key),
		"message": msg, "statusCode": appErr.StatusCode,
	})
}

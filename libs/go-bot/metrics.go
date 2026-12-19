package gobot

import "log/slog"

// Metrics records bounded domain events. Labels are limited to operation,
// outcome, and channel; never slug, bot name, chat ID, URL, or payload.
type Metrics interface {
	Observe(operation, outcome, channel string)
}

type slogMetrics struct {
	logger *slog.Logger
}

func (m slogMetrics) Observe(operation, outcome, channel string) {
	m.logger.Info("bot.event",
		"operation", operation,
		"outcome", outcome,
		"channel", channel,
	)
}

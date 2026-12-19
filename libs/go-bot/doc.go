// Package gobot is a multi-bot webhook hub. It stores bot registrations,
// resolves an inbound channel webhook to exactly one bot, durably queues the
// update, and dispatches it to application-owned business logic.
//
// The core depends only on the ChannelAdapter interface; the Telegram
// implementation lives in channels/telegram and is registered by default.
// A Telegram token is encrypted at rest, the webhook secret is stored as a hash
// and shown once, and no bot credential is ever returned by an API or logged.
//
// Behavioral spec: docs/requirements/go-bot.md. Implementation plan:
// docs/implementation/go-bot/.
package gobot

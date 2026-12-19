# go-bot

Multi-bot webhook hub for Gin/GORM. It stores bot registrations, resolves an
inbound channel webhook to exactly one bot, durably queues the update, and
dispatches it to application-owned business logic. Telegram is the first
channel; the core depends only on the `ChannelAdapter` interface so more
channels can be added later.

Behavioral spec: [`docs/requirements/go-bot.md`](../../docs/requirements/go-bot.md).
Implementation plan: [`docs/implementation/go-bot/`](../../docs/implementation/go-bot/).

## Install

```bash
go get github.com/nigussolomon/go-util/libs/go-bot
```

## Quick start (Phase 1 API)

```go
package main

import (
    "context"

    gobot "github.com/nigussolomon/go-util/libs/go-bot"
    "github.com/nigussolomon/go-util/libs/go-bot/channels/telegram"
)

func main() {
    cipher, err := gobot.NewAESGCMCipher(keyFromSecretStore()) // 16/24/32 bytes
    if err != nil {
        panic(err)
    }

    service, err := gobot.New(gobot.Options{
        DB:             db, // *gorm.DB
        Cipher:         cipher,
        Handler:        handleUpdate,
        Adapters:       map[gobot.Channel]gobot.ChannelAdapter{
            gobot.ChannelTelegram: telegram.New(),
        },
        WebhookBaseURL: "https://example.com/api",
    })
    if err != nil {
        panic(err)
    }
    if err := service.Migrate(db); err != nil {
        panic(err)
    }

    provisioning, err := service.RegisterBot(context.Background(), gobot.RegisterBotInput{
        Name:    "Support",
        Channel: gobot.ChannelTelegram,
        Token:   telegramToken,
    })
    if err != nil {
        panic(err)
    }
    // provisioning.SecretToken is plaintext and is returned ONCE. Give
    // provisioning.WebhookURL and that secret to the operator, who configures
    // Telegram setWebhook with secret_token. go-bot never calls setWebhook.
    _ = provisioning
}

func handleUpdate(ctx context.Context, bot *gobot.Bot, update *gobot.UpdateEnvelope) error {
    msg, ok := telegram.UpdateOf(update)
    if !ok {
        return nil
    }
    // Application business logic goes here.
    _ = msg
    return nil
}
```

## Security contract

- Bot tokens are encrypted with AES-GCM and bound to the bot ID as associated
  data; they are never returned by an API, logged, or written to audit.
- Webhook secrets are shown once, stored only as a SHA-256 hash, and verified in
  constant time. Rotation invalidates the previous secret immediately.
- Slugs are `crypto/rand` generated, globally unique, and validated before any
  store lookup. Unknown channels and slugs fail closed.
- No process-local production state; the store and queue are durable.

## Status

Phases 1–4 are implemented: module, public types, GORM store, AES-GCM cipher,
Telegram adapter, fail-fast construction, public webhook route, durable queue
with idempotent enqueue and leases, bounded worker with retry/dead-letter and
graceful shutdown, go-auth-guarded management/ops API with one-time secrets,
audit seam and test send, and an embedded React ops UI mounted with
`MountWebUI`. Demo/generator wiring and black-box verification arrive in later
phases.

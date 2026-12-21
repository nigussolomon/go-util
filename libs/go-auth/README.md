# go-auth

Authentication, session management, RBAC, API keys, OTP, password reset, email verification, onboarding, Google OAuth, Telegram Mini App identity, and user management for Gin + GORM.

## External identities

- Google sign-in is opt-in. Configure a complete Google OAuth client; empty
  credentials disable the provider. Existing verified email addresses are
  matched and linked transactionally.
- Telegram Mini App identity is opt-in. `go-auth` owns the `telegram_accounts`
  link table and short-lived registration/link tokens, but bot credentials and
  Telegram initData verification are supplied through `TelegramOptions.Verifier`
  by the application. The app should compose this seam with `go-bot`, not place
  bot tokens in `go-auth` configuration.
- Telegram identity endpoints require a valid bot ID for verification. If more
  than one enabled Telegram bot exists, `botId` is required; a single enabled
  bot may be selected automatically.

## Security Defaults
- Minimum 32-byte `JWTSecret` and `RefreshTokenSecret`; domain-separated HMAC key derivation for API keys (`APIKeyHMACSecret` optional).
- Single-session by default (`Session.Multi = false`); multi-session mode supports `Session.MaxSessions` cap and per-session revocation.
- Bounded HTTP request body reads (`MaxBodyBytes`, default 64 KiB), atomic lockout counters, timing equalization on login, and fail-closed `UpdateMe` (`ProfileFields` whitelist required).
- Scoped API keys derive permissions exclusively from assigned `APIKeyRole`s when present.
- Pluggable `RateLimitOptions.Store` (`RateLimitStore`) for multi-replica Redis rate limiting, with a bounded/evicting in-memory default.
- OTP, verification, and password-reset delivery cooldowns use atomic database
  claims; successful OTP/verification/reset consumption is one-time under
  concurrent requests, so retries cannot issue duplicate tokens or reuse a
  consumed challenge.

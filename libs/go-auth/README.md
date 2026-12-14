# go-auth

Authentication, session management, RBAC, API keys, OTP, password reset, email verification, onboarding, and user management for Gin + GORM.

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

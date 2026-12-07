# go-error

Standardized, localized, panic-safe HTTP error handling for Gin APIs.

## Features
- Stable `ErrorKey` codes rendered via `LocalizedErrorHandler(Options)` with `Accept-Language` negotiation and `{placeholder}` interpolation.
- Never leaks SQL, stack traces, or raw sentinel error messages to clients (`SafeDetails` emitted only when `Debug: true`).
- Structured 5xx and panic logging via `Options.Logger` (`*slog.Logger`) and `Options.OnError` hook; re-panics `http.ErrAbortHandler` per `net/http`.
- Driver-agnostic DB error classification (PostgreSQL `SQLState`, MySQL `Number`, GORM/`database/sql` sentinels, and `errors.Join` trees).

## Quickstart
```go
router.Use(goerror.LocalizedErrorHandler(goerror.Options{
    DefaultLang:    "en",
    SupportedLangs: []string{"en", "am"},
    Logger:         slog.Default(),
}))
```

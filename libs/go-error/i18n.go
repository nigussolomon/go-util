package goerror

import (
	"fmt"
	"log/slog"
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
)

// Options configures the localization layer and the error handler.
type Options struct {
	// Messages deep-merges over the built-in English catalog:
	// { lang: { errorKey: template } }.
	Messages map[string]map[string]string

	// DefaultLang is the fallback language. Default: "en".
	DefaultLang string

	// SupportedLangs clamps Accept-Language to this set. Empty = accept any.
	SupportedLangs []string

	// AllowHeaderOverride lets the x-lang header override Accept-Language.
	AllowHeaderOverride bool

	// FallbackToDefault controls whether a missing key in the requested language
	// falls back to DefaultLang. Default: true (nil means use the default).
	FallbackToDefault *bool

	// Debug includes params/details in the response body. Default: false.
	Debug bool

	// Logger receives structured logs for 5xx errors and recovered panics.
	// When nil, slog.Default() is used.
	Logger *slog.Logger

	// OnError is an optional hook invoked whenever LocalizedErrorHandler renders
	// an error response (useful for metrics or custom alerting).
	OnError func(c *gin.Context, status int, err error)
}

// BoolPtr is a helper for optional boolean options such as FallbackToDefault.
func BoolPtr(v bool) *bool { return &v }

var defaultMessages = map[string]map[string]string{
	"en": {
		string(InternalError):                    "An internal error occurred",
		string(NotFound):                         "The requested resource was not found",
		string(ValidationFailed):                 "The request was invalid",
		string(AuthUnauthorized):                 "Authentication is required",
		string(AuthPermissionDenied):             "You do not have permission to perform this action",
		string(AuthUserNotFound):                 "The requested user was not found",
		string(AuthUserAlreadyExists):            "A user with this identifier already exists",
		string(AuthInvalidCredentials):           "Invalid credentials",
		string(AuthPasswordWeak):                 "Your password must be at least {minLength} characters",
		string(AuthRoleAlreadyExists):            "The role already exists",
		string(CRUDEntityNotFound):               "The requested resource was not found",
		string(CRUDRelationNotFound):             "The related {resource} was not found",
		string(CRUDInvalidFilter):                "The filter is invalid",
		string(CRUDInvalidSort):                  "The sort field is invalid",
		string(CRUDOwnershipForbidden):           "You do not have access to this resource",
		string(CRUDOwnershipNotFound):            "The requested resource was not found",
		string(CRUDStatusInvalidTransition):      "The status transition is not allowed",
		string(CRUDStatusRequired):               "A status is required",
		string(CRUDApprovalNotFound):             "The approval record was not found",
		string(CRUDApprovalIllegalTransition):    "The approval transition is not allowed",
		string(CRUDApprovalResubmitNotSatisfied): "Requested changes have not been made",
		string(FileNotFound):                     "The requested file was not found",
		string(FileInvalidMime):                  "The file type is not allowed",
		string(FileInvalidSort):                  "The sort field is invalid",
		string(FileTooLarge):                     "The file is too large",
		string(FileUploadNotConfirmed):           "The upload was not confirmed",
		string(FileChecksumMismatch):             "The uploaded file checksum does not match",
		string(FileOwnershipForbidden):           "You do not have access to this file",
		string(NotifyDeviceTokenInvalid):         "The device token was not found or is not owned by you",
		string(NotifySocketDisabled):             "The notification stream is disabled",
		string(NotifyFCMDisabled):                "Push notifications are not enabled",
		string(NotifySMTPDisabled):               "Email notifications are not enabled",
		string(NotifyInvalidConfig):              "The notification provider is misconfigured",
		string(IdempotencyKeyRequired):           "An idempotency key is required",
		string(IdempotencyInvalidKey):            "The idempotency key is invalid",
		string(IdempotencyConflict):              "The idempotency key was already used with a different request",
		string(IdempotencyInProgress):            "A request with this idempotency key is already in progress",
		string(IdempotencyStoreUnavailable):      "The idempotency service is temporarily unavailable",
		string(IdempotencyResponseTooLarge):      "The idempotent response is too large to store",
		string(DBDuplicateEntry):                 "A record with these values already exists",
		string(DBQueryFailed):                    "The database operation failed",
		string(BotSlugConflict):                  "A bot with this routing key already exists",
		string(BotDisabled):                      "The bot is disabled",
		string(BotSecretMismatch):                "The webhook secret is invalid",
		string(BotQueueUnavailable):              "The update queue is temporarily unavailable",
		string(BotUpdateNotFound):                "The queued update was not found",
		string(BotInvalidTransition):             "The update cannot transition from its current state",
		string(BotPayloadTooLarge):               "The webhook payload is too large",
		string(BotSendFailed):                    "The message could not be delivered",
		string(BotRateLimited):                   "Too many messages were requested",
		string(BotAuditUnavailable):              "The audit log is not configured",
	},
}

var placeholderRE = regexp.MustCompile(`\{([A-Za-z0-9_]+)\}`)

// I18n translates ErrorKeys with {placeholder} interpolation and resolves the
// request language.
type I18n struct {
	messages            map[string]map[string]string
	defaultLang         string
	supportedLangs      []string
	allowHeaderOverride bool
	fallbackToDefault   bool
}

var defaultI18n = NewI18n(Options{})

func NewI18n(opts Options) *I18n {
	messages := make(map[string]map[string]string, len(defaultMessages))
	for lang, catalog := range defaultMessages {
		messages[lang] = copyStrings(catalog)
	}
	for lang, catalog := range opts.Messages {
		normLang := strings.ToLower(strings.TrimSpace(lang))
		if normLang == "" {
			continue
		}
		if messages[normLang] == nil {
			messages[normLang] = map[string]string{}
		}
		for key, value := range catalog {
			messages[normLang][key] = value
		}
	}

	defaultLang := strings.ToLower(strings.TrimSpace(opts.DefaultLang))
	if defaultLang == "" {
		defaultLang = "en"
	}
	fallback := true
	if opts.FallbackToDefault != nil {
		fallback = *opts.FallbackToDefault
	}

	supportedLangs := make([]string, 0, len(opts.SupportedLangs))
	for _, lang := range opts.SupportedLangs {
		if norm := strings.ToLower(strings.TrimSpace(lang)); norm != "" {
			supportedLangs = append(supportedLangs, norm)
		}
	}

	return &I18n{
		messages:            messages,
		defaultLang:         defaultLang,
		supportedLangs:      supportedLangs,
		allowHeaderOverride: opts.AllowHeaderOverride,
		fallbackToDefault:   fallback,
	}
}

func copyStrings(src map[string]string) map[string]string {
	dst := make(map[string]string, len(src))
	for k, v := range src {
		dst[k] = v
	}
	return dst
}

// Translate renders key for lang. Missing keys fall back to DefaultLang (when
// enabled), then to the key string itself. Params replace {placeholders}.
func (i *I18n) Translate(key ErrorKey, params map[string]any, lang string) string {
	normLang := strings.ToLower(strings.TrimSpace(lang))
	msg, ok := i.messages[normLang][string(key)]
	if !ok {
		if base, _, hasRegion := strings.Cut(normLang, "-"); hasRegion {
			msg, ok = i.messages[base][string(key)]
		}
	}
	if !ok && i.fallbackToDefault && normLang != i.defaultLang {
		msg, ok = i.messages[i.defaultLang][string(key)]
	}
	if !ok {
		msg = string(key)
	}
	if len(params) == 0 {
		return msg
	}
	return placeholderRE.ReplaceAllStringFunc(msg, func(match string) string {
		name := match[1 : len(match)-1]
		if value, found := params[name]; found {
			return fmt.Sprint(value)
		}
		return match
	})
}

// ResolveLang resolves the request language from x-lang (when allowed) or the
// Accept-Language header, clamped to SupportedLangs.
func (i *I18n) ResolveLang(c *gin.Context) string {
	if i.allowHeaderOverride {
		if header := strings.TrimSpace(c.GetHeader("x-lang")); header != "" {
			return i.clamp(header)
		}
	}
	for _, candidate := range parseAcceptLanguage(c.GetHeader("Accept-Language")) {
		if lang, ok := i.match(candidate); ok {
			return lang
		}
	}
	return i.defaultLang
}

func (i *I18n) match(candidate string) (string, bool) {
	candidate = strings.ToLower(strings.TrimSpace(candidate))
	if candidate == "" {
		return "", false
	}
	if len(i.supportedLangs) == 0 {
		if _, ok := i.messages[candidate]; ok {
			return candidate, true
		}
		base := strings.SplitN(candidate, "-", 2)[0]
		if _, ok := i.messages[base]; ok {
			return base, true
		}
		return "", false
	}
	for _, supported := range i.supportedLangs {
		if supported == candidate {
			return supported, true
		}
	}
	if base, _, hasRegion := strings.Cut(candidate, "-"); hasRegion {
		for _, supported := range i.supportedLangs {
			if supported == base {
				return supported, true
			}
		}
	}
	return "", false
}

func (i *I18n) clamp(raw string) string {
	if lang, ok := i.match(raw); ok {
		return lang
	}
	return i.defaultLang
}

type languageQuality struct {
	language string
	quality  float64
	order    int
}

const maxAcceptLanguageTags = 16

func parseAcceptLanguage(header string) []string {
	if strings.TrimSpace(header) == "" {
		return nil
	}
	var items []languageQuality
	for idx, part := range strings.Split(header, ",") {
		if len(items) >= maxAcceptLanguageTags {
			break
		}
		segment := strings.TrimSpace(part)
		if segment == "" {
			continue
		}
		pieces := strings.Split(segment, ";")
		language := strings.TrimSpace(pieces[0])
		quality := 1.0
		for _, param := range pieces[1:] {
			param = strings.TrimSpace(strings.ToLower(param))
			if strings.HasPrefix(param, "q=") {
				if parsed, err := strconv.ParseFloat(strings.TrimPrefix(param, "q="), 64); err == nil &&
					!math.IsNaN(parsed) && !math.IsInf(parsed, 0) && parsed >= 0 && parsed <= 1 {
					quality = parsed
				}
			}
		}
		items = append(items, languageQuality{language: language, quality: quality, order: idx})
	}
	sort.SliceStable(items, func(a, b int) bool {
		if items[a].quality == items[b].quality {
			return items[a].order < items[b].order
		}
		return items[a].quality > items[b].quality
	})
	out := make([]string, 0, len(items))
	for _, item := range items {
		if item.quality > 0 {
			out = append(out, item.language)
		}
	}
	return out
}

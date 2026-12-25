package utilconfig

import (
	"context"
	"fmt"
	"strings"
	"time"

	goaudit "github.com/nigussolomon/go-util/libs/go-audit"
	goauth "github.com/nigussolomon/go-util/libs/go-auth"
	gobot "github.com/nigussolomon/go-util/libs/go-bot"
	telegramchannel "github.com/nigussolomon/go-util/libs/go-bot/channels/telegram"
	"gorm.io/gorm"

	"github.com/nigussolomon/go-util-demo/internal/config"
	"github.com/nigussolomon/go-util-demo/internal/model"
)

// AuthPermissionRegistry declares the resource/permission catalog for the demo.
func AuthPermissionRegistry() *goauth.PermissionRegistry {
	return &goauth.PermissionRegistry{Resources: []goauth.PermissionResource{
		{Resource: "admin", Permissions: []string{"access", "impersonate"}},
		{Resource: "users", Permissions: []string{"manage"}},
		{Resource: "profile", Permissions: []string{"edit"}},
		{Resource: "onboarding", Permissions: []string{"start", "complete"}},
		{Resource: "posts", Permissions: []string{"read", "create", "update", "delete", "audit", "changeStatus", "submit", "approve", "reject"}},
		{Resource: "files", Permissions: []string{"create", "read", "delete"}},
		{Resource: "notify", Permissions: []string{"devices", "push", "email", "history", "mine"}},
	}}
}

// NewAuthService wires go-auth with the demo's user model and policies. The
// register hook assigns the seeded "user" role when seeding is enabled.
func NewAuthService(
	cfg config.Config,
	db *gorm.DB,
	userRoleID uint,
	registry *goauth.PermissionRegistry,
	auditSink goaudit.Sink,
	observer goauth.RateLimitObserver,
	deliverOTP, deliverReset func(goauth.OTPDelivery) error,
) (*goauth.Service, error) {
	// Rate limiting and login lockout are security defaults kept ON in production.
	var rateLimit *goauth.RateLimitOptions
	var loginAttempts *goauth.LoginAttemptOptions
	if !cfg.DisableRateLimit {
		rateLimit = &goauth.RateLimitOptions{
			Observer:        observer,
			PrincipalLimits: principalLimits(cfg.PrincipalRateLimits),
		}
		if cfg.RateLimitStore == "gorm" {
			rateLimit.Store = &goauth.GORMRateLimitStore{DB: db}
		}
		if cfg.RateLimitOnStoreError == "closed" {
			rateLimit.OnStoreError = goauth.StoreErrorClosed
		}
		loginAttempts = &goauth.LoginAttemptOptions{}
	}

	var otp *goauth.OTPOptions
	if cfg.OTPEnabled {
		otp = &goauth.OTPOptions{Channel: cfg.OTPChannel, DeliverCode: deliverOTP}
	}
	var verification *goauth.VerificationOptions
	if cfg.VerificationEnabled {
		verification = &goauth.VerificationOptions{DeliverCode: deliverOTP}
	}

	var passwordReset *goauth.PasswordResetOptions
	if cfg.PasswordResetEnabled {
		passwordReset = &goauth.PasswordResetOptions{Enabled: true, DeliverToken: deliverReset}
	}
	var svc *goauth.Service
	var err error
	svc, err = goauth.New(goauth.Options{
		DB:                 db,
		UserEntity:         model.User{},
		IdentifierField:    "email",
		PasskeyField:       "password",
		JWTSecret:          cfg.JWTSecret,
		RefreshTokenSecret: cfg.RefreshSecret,
		Impersonation:      impersonationOptions(cfg),
		PortalAccess:       portalAccessOptions(cfg),
		Cookies: &goauth.CookieOptions{
			AccessName:  "go_util_demo_access",
			RefreshName: "go_util_demo_refresh",
			Path:        "/",
			Domain:      cfg.CookieDomain,
			Secure:      cfg.AppEnv != "dev" && cfg.AppEnv != "development",
		},
		MeFields: []string{"name", "email", "phone"},
		RegisterHooks: goauth.RegisterHooks{
			AfterRegister: func(ctx *goauth.RegisterHookContext) error {
				if userRoleID == 0 {
					return nil
				}
				return svc.AssignRoleToUserWithDB(ctx.DB, ctx.UserID, userRoleID)
			},
		},
		PermissionRegistry: registry,
		RBAC:               &goauth.RBACOptions{SuperAdminPermission: "admin.access"},
		OTP:                otp,
		Verification:       verification,
		OAuth:              googleOptions(cfg),
		Telegram:           telegramOptions(cfg, nil),
		Onboarding:         &goauth.OnboardingOptions{DeliverCode: deliverOTP},
		PasswordReset:      passwordReset,
		RateLimit:          rateLimit,
		LoginAttempts:      loginAttempts,
		APIKey:             &goauth.APIKeyOptions{},
		Session: &goauth.SessionOptions{
			Multi:       cfg.SessionMulti,
			MaxSessions: cfg.SessionMaxSessions,
		},
		UserManagement: &goauth.UserManagementOptions{
			Permission:    "users.manage",
			ListFields:    []string{"name", "isActive", "phone"},
			CreateFields:  []string{"name", "phone"},
			UpdateFields:  []string{"name", "phone"},
			ProfileFields: []string{"name", "phone"},
			AllowPassword: true,
			MaxLimit:      100,
		},
		AuditSink: auditSink,
	})
	if err != nil {
		return nil, err
	}
	return svc, nil
}

const (
	defaultPrincipalLimit      = 5
	defaultPrincipalTTLSeconds = 900
)

// principalLimits builds the opt-in per-principal budgets. Config validation
// guarantees every entry is a known operation; mfa/recover is always capped by
// go-auth even when the list is empty.
func principalLimits(value string) map[string]goauth.RateLimit {
	limits := map[string]goauth.RateLimit{}
	for _, operation := range strings.Split(value, ",") {
		operation = strings.TrimSpace(operation)
		if operation == "" {
			continue
		}
		limits[operation] = goauth.RateLimit{Limit: defaultPrincipalLimit, TTLSeconds: defaultPrincipalTTLSeconds}
	}
	return limits
}

func googleOptions(cfg config.Config) *goauth.OAuthOptions {
	if cfg.GoogleClientID == "" || cfg.GoogleClientSecret == "" {
		return nil
	}
	return &goauth.OAuthOptions{Google: &goauth.GoogleOptions{
		ClientID:     cfg.GoogleClientID,
		ClientSecret: cfg.GoogleClientSecret,
		RedirectURL:  cfg.GoogleRedirectURL,
		ClientURL:    cfg.GoogleClientURL,
	}}
}

type botTelegramVerifier struct {
	service *gobot.Service
	ttl     time.Duration
}

func (v *botTelegramVerifier) VerifyInitData(ctx context.Context, botID, initData string) (*goauth.TelegramIdentity, error) {
	if v == nil || v.service == nil {
		return nil, fmt.Errorf("telegram: bot verifier is unavailable")
	}
	var bot *gobot.Bot
	var err error
	if botID != "" {
		bot, err = v.service.GetBot(ctx, botID)
	} else {
		listed, listErr := v.service.ListBots(ctx, gobot.BotQuery{Limit: 20, Channel: gobot.ChannelTelegram})
		if listErr != nil {
			return nil, listErr
		}
		for i := range listed.Items {
			if listed.Items[i].Enabled {
				if bot != nil {
					return nil, fmt.Errorf("telegram: botId is required when multiple bots are enabled")
				}
				bot = &listed.Items[i]
			}
		}
		if bot == nil {
			return nil, fmt.Errorf("telegram: no enabled bot is available")
		}
	}
	if err != nil {
		return nil, err
	}
	if bot.Channel != gobot.ChannelTelegram || !bot.Enabled {
		return nil, fmt.Errorf("telegram: bot is unavailable")
	}
	token, err := v.service.TelegramToken(ctx, bot.ID)
	if err != nil {
		return nil, err
	}
	identity, err := telegramchannel.VerifyMiniAppInitData(token, initData, v.ttl)
	if err != nil {
		return nil, err
	}
	return &goauth.TelegramIdentity{
		BotID:          bot.ID,
		TelegramUserID: identity.TelegramUserID,
		Username:       identity.Username,
		FirstName:      identity.FirstName,
		LastName:       identity.LastName,
		AuthDate:       identity.AuthDate,
	}, nil
}

func NewBotTelegramVerifier(bot *gobot.Service, ttl time.Duration) goauth.TelegramVerifier {
	if bot == nil {
		return nil
	}
	return &botTelegramVerifier{service: bot, ttl: ttl}
}

func telegramOptions(cfg config.Config, bot *gobot.Service) *goauth.TelegramOptions {
	if bot == nil {
		return nil
	}
	ttl := time.Duration(cfg.TelegramInitDataTTL) * time.Second
	if ttl <= 0 {
		ttl = 5 * time.Minute
	}
	linkTTL := cfg.TelegramLinkTokenTTL
	if linkTTL <= 0 {
		linkTTL = 300
	}
	return &goauth.TelegramOptions{
		Verifier:            &botTelegramVerifier{service: bot, ttl: ttl},
		InitDataTTLSeconds:  int(ttl / time.Second),
		LinkTokenTTLSeconds: linkTTL,
	}
}

func impersonationOptions(cfg config.Config) *goauth.ImpersonationOptions {
	if !cfg.ImpersonationEnabled || cfg.ImpersonationKey == "" {
		return nil
	}
	return &goauth.ImpersonationOptions{
		Enabled: true, Key: cfg.ImpersonationKey,
		AdminURL: cfg.ImpersonationAdminURL, CookieDomain: cfg.CookieDomain,
	}
}

func portalAccessOptions(cfg config.Config) *goauth.PortalAccessOptions {
	if !cfg.PortalAccessEnabled {
		return nil
	}
	return &goauth.PortalAccessOptions{
		Enabled: true,
		Roles: map[string][]goauth.RoleType{
			"admin": {goauth.RoleTypeSystem},
			"web":   {goauth.RoleTypeUser},
		},
	}
}

package goauth

import (
	"errors"
	"time"
)

// applyDefaults fills numeric defaults and validates required delivery callbacks.
// A non-nil feature block means "enabled" (matching nest-util).
func applyDefaults(opts *Options) error {
	if opts.OTP != nil {
		opts.OTP.Enabled = true
		defaultInt(&opts.OTP.CodeLength, 6)
		defaultInt(&opts.OTP.TTLSeconds, 300)
		defaultInt(&opts.OTP.CooldownSeconds, 60)
		defaultInt(&opts.OTP.MaxAttempts, 5)
		defaultInt(&opts.OTP.LockSeconds, 300)
		if opts.OTP.Channel == "" {
			opts.OTP.Channel = "email"
		}
		if opts.OTP.DeliverCode == nil {
			return errors.New("goauth: otp.DeliverCode is required")
		}
	}

	if opts.PasswordReset != nil {
		opts.PasswordReset.Enabled = true
		defaultInt(&opts.PasswordReset.TokenLength, 64)
		defaultInt(&opts.PasswordReset.TokenTTLSeconds, 3600)
		defaultInt(&opts.PasswordReset.CooldownSeconds, 60)
		defaultInt(&opts.PasswordReset.MaxAttempts, 5)
		defaultInt(&opts.PasswordReset.LockSeconds, 300)
		if opts.PasswordReset.DeliverToken == nil {
			return errors.New("goauth: passwordReset.DeliverToken is required")
		}
	}

	if opts.Verification != nil {
		opts.Verification.Enabled = true
		defaultInt(&opts.Verification.CodeLength, 6)
		defaultInt(&opts.Verification.TTLSeconds, 600)
		defaultInt(&opts.Verification.CooldownSeconds, 60)
		defaultInt(&opts.Verification.MaxAttempts, 5)
		defaultInt(&opts.Verification.LockSeconds, 600)
		if opts.Verification.Channel == "" {
			opts.Verification.Channel = "email"
		}
		if opts.Verification.DeliverCode == nil {
			return errors.New("goauth: verification.DeliverCode is required")
		}
	}

	if opts.Onboarding != nil {
		opts.Onboarding.Enabled = true
		defaultInt(&opts.Onboarding.CodeLength, 6)
		defaultInt(&opts.Onboarding.TTLSeconds, 300)
		defaultInt(&opts.Onboarding.CooldownSeconds, 60)
		defaultInt(&opts.Onboarding.MaxAttempts, 5)
		defaultInt(&opts.Onboarding.LockSeconds, 300)
		if opts.Onboarding.OnboardingTokenExpiresIn == 0 {
			opts.Onboarding.OnboardingTokenExpiresIn = 15 * time.Minute
		}
		if opts.Onboarding.Channel == "" {
			opts.Onboarding.Channel = "email"
		}
		if opts.Onboarding.DeliverCode == nil {
			return errors.New("goauth: onboarding.DeliverCode is required")
		}
	}

	if opts.RateLimit != nil {
		opts.RateLimit.Enabled = true
		if opts.RateLimit.OnStoreError == "" {
			opts.RateLimit.OnStoreError = StoreErrorOpen
		}
		defaultRate(&opts.RateLimit.Global, 60, 60)
		defaultRate(&opts.RateLimit.Login, 10, 60)
		defaultRate(&opts.RateLimit.Register, 5, 3600)
		defaultRate(&opts.RateLimit.Refresh, 20, 60)
		defaultRate(&opts.RateLimit.OTPRequest, 3, 60)
		defaultRate(&opts.RateLimit.OTPLogin, 5, 60)
		defaultRate(&opts.RateLimit.PasswordResetRequest, 3, 60)
		defaultRate(&opts.RateLimit.PasswordResetReset, 10, 3600)
		defaultRate(&opts.RateLimit.Verify, 10, 60)
		defaultRate(&opts.RateLimit.VerifyResend, 3, 60)
		defaultRate(&opts.RateLimit.MFARecover, 5, 900)
	}

	if opts.LoginAttempts != nil {
		opts.LoginAttempts.Enabled = true
		defaultInt(&opts.LoginAttempts.MaxAttempts, 5)
		defaultInt(&opts.LoginAttempts.LockSeconds, 300)
	}

	if opts.APIKey != nil {
		opts.APIKey.Enabled = true
		if opts.APIKey.HeaderName == "" {
			opts.APIKey.HeaderName = "x-api-key"
		}
		if opts.APIKey.KeyPrefix == "" {
			opts.APIKey.KeyPrefix = "nuk_live_"
		}
	}

	if opts.UserManagement != nil {
		opts.UserManagement.Enabled = true
		if opts.UserManagement.Permission == "" {
			opts.UserManagement.Permission = "admin.access"
		}
		if opts.UserManagement.ActiveField == "" {
			opts.UserManagement.ActiveField = "is_active"
		}
		if opts.UserManagement.ProfilePermission == "" {
			opts.UserManagement.ProfilePermission = "profile.edit"
		}
		defaultInt(&opts.UserManagement.MaxLimit, 100)
	}

	return nil
}

func defaultInt(target *int, fallback int) {
	if *target == 0 {
		*target = fallback
	}
}

func defaultRate(target *RateLimit, limit, ttl int) {
	if target.Limit == 0 {
		target.Limit = limit
	}
	if target.TTLSeconds == 0 {
		target.TTLSeconds = ttl
	}
}

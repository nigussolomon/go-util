package goauth

import (
	"encoding/hex"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	goerror "github.com/nigussolomon/go-util/libs/go-error"
)

func principalService(t *testing.T, store RateLimitStore, limits map[string]RateLimit, observer RateLimitObserver) *Service {
	t.Helper()
	return newTestService(t, authTestDB(t), func(o *Options) {
		o.RateLimit = &RateLimitOptions{
			PrincipalLimits: limits,
			Store:           store,
			Observer:        observer,
		}
	})
}

func TestPrincipalLimitRotatingIPsCappedByAccountBudget(t *testing.T) {
	db := rateLimitTestDB(t)
	service := newTestService(t, db, func(o *Options) {
		o.RateLimit = &RateLimitOptions{
			PrincipalLimits: map[string]RateLimit{PrincipalLogin: {Limit: 2, TTLSeconds: 60}},
			Store:           &GORMRateLimitStore{DB: db},
		}
	})
	const (
		perPairLimit = 2
		callers      = 12
	)
	accountBudget := perPairLimit * defaultMFARecoverAccountMultiplier
	allowed := 0
	for i := 0; i < callers; i++ {
		c := rateLimitContext(fmt.Sprintf("192.0.2.%d:1234", i+1))
		if service.allowPrincipal(c, PrincipalLogin, "victim@example.com") {
			allowed++
		}
	}
	if allowed != accountBudget {
		t.Fatalf("allowed = %d, want account budget %d", allowed, accountBudget)
	}
}

func TestPrincipalLimitIsolatesIdentifiersFromOneIP(t *testing.T) {
	service := principalService(t, nil, map[string]RateLimit{
		PrincipalLogin: {Limit: 1, TTLSeconds: 60},
	}, nil)

	c := rateLimitContext("192.0.2.100:1234")
	if !service.allowPrincipal(c, PrincipalLogin, "alice@example.com") {
		t.Fatal("first principal should be allowed")
	}
	if !service.allowPrincipal(c, PrincipalLogin, "bob@example.com") {
		t.Fatal("second principal from the same IP should be allowed independently")
	}
	if service.allowPrincipal(c, PrincipalLogin, "alice@example.com") {
		t.Fatal("first principal should be capped by its per-pair budget")
	}
}

func TestPrincipalLimitGenericLoginError(t *testing.T) {
	observer := &recordingRateLimitObserver{}
	service := principalService(t, nil, map[string]RateLimit{
		PrincipalLogin: {Limit: 1, TTLSeconds: 60},
	}, observer)

	login := func() error {
		_, err := service.Login(bodyContext(http.MethodPost, "/auth/login",
			`{"email":"nobody@example.com","password":"wrong-password"}`))
		return err
	}
	for attempt := 1; attempt <= 2; attempt++ {
		err := login()
		appErr, ok := err.(*goerror.AppError)
		if !ok || appErr.Key != goerror.AuthInvalidCredentials {
			t.Fatalf("attempt %d error = %v, want generic invalid credentials", attempt, err)
		}
	}
	events := observer.snapshot()
	if len(events) != 2 || events[0].outcome != RateLimitAllowed || events[1].outcome != RateLimitDenied {
		t.Fatalf("principal events = %#v", events)
	}
}

func TestPrincipalLimitExpiryReset(t *testing.T) {
	db := rateLimitTestDB(t)
	now := time.Date(2026, 7, 1, 12, 0, 0, 0, time.UTC)
	store := &GORMRateLimitStore{DB: db, Now: func() time.Time { return now }}
	service := newTestService(t, db, func(o *Options) {
		o.RateLimit = &RateLimitOptions{
			PrincipalLimits: map[string]RateLimit{PrincipalLogin: {Limit: 1, TTLSeconds: 60}},
			Store:           store,
		}
	})
	c := rateLimitContext("192.0.2.101:1234")
	if !service.allowPrincipal(c, PrincipalLogin, "victim@example.com") {
		t.Fatal("first attempt should be allowed")
	}
	if service.allowPrincipal(c, PrincipalLogin, "victim@example.com") {
		t.Fatal("second attempt should be denied")
	}
	now = now.Add(2 * time.Minute)
	if !service.allowPrincipal(c, PrincipalLogin, "victim@example.com") {
		t.Fatal("expired window should reset")
	}
}

func TestPrincipalLimitStoreErrorPolicy(t *testing.T) {
	service := newTestService(t, authTestDB(t), func(o *Options) {
		o.RateLimit = &RateLimitOptions{
			PrincipalLimits: map[string]RateLimit{PrincipalLogin: {Limit: 1, TTLSeconds: 60}},
			Store:           failingRateLimitStore{},
			OnStoreError:    StoreErrorClosed,
		}
	})
	if service.allowPrincipal(rateLimitContext("192.0.2.102:1234"), PrincipalLogin, "victim@example.com") {
		t.Fatal("fail-closed policy must deny on store error")
	}
}

func TestPrincipalLimitKeysAreHashed(t *testing.T) {
	db := rateLimitTestDB(t)
	service := newTestService(t, db, func(o *Options) {
		o.RateLimit = &RateLimitOptions{
			PrincipalLimits: map[string]RateLimit{PrincipalLogin: {Limit: 1, TTLSeconds: 60}},
			Store:           &GORMRateLimitStore{DB: db},
		}
	})
	service.allowPrincipal(rateLimitContext("192.0.2.103:1234"), PrincipalLogin, "Victim@Example.com")

	var rows []RateLimitRecord
	if err := db.Find(&rows).Error; err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 {
		t.Fatalf("rows = %d, want account and pair counters", len(rows))
	}
	for _, row := range rows {
		if len(row.KeyHash) != 64 {
			t.Fatalf("key hash length = %d, want 64", len(row.KeyHash))
		}
		if _, err := hex.DecodeString(row.KeyHash); err != nil {
			t.Fatalf("key hash is not hex: %q", row.KeyHash)
		}
		if strings.Contains(strings.ToLower(row.KeyHash), "victim") {
			t.Fatalf("raw identifier leaked into storage: %q", row.KeyHash)
		}
	}
}

func TestNewRejectsUnknownPrincipalOperation(t *testing.T) {
	_, err := New(Options{
		DB:         authTestDB(t),
		UserEntity: User{},
		JWTSecret:  "test-secret-0123456789abcdef0123456789",
		RateLimit: &RateLimitOptions{
			PrincipalLimits: map[string]RateLimit{"bogus": {Limit: 1, TTLSeconds: 60}},
		},
	})
	if err == nil {
		t.Fatal("New must reject an unknown PrincipalLimits operation")
	}
}

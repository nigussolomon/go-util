package goauth

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	goerror "github.com/nigussolomon/go-util/libs/go-error"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func rateLimitTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	dsn := "file:" + filepath.Join(t.TempDir(), "limits.db") + "?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)"
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := MigrateRateLimit(db); err != nil {
		t.Fatal(err)
	}
	return db
}

func rateLimitHash(key string) string {
	digest := sha256.Sum256([]byte(key))
	return hex.EncodeToString(digest[:])
}

func rateLimitContext(remoteAddr string) *gin.Context {
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodPost, "/auth/login", nil)
	c.Request.RemoteAddr = remoteAddr
	return c
}

func TestGORMRateLimitStoreFixedWindowAndHashedKeys(t *testing.T) {
	db := rateLimitTestDB(t)
	store := GORMRateLimitStore{DB: db}
	ctx := context.Background()
	key := "login:192.0.2.1"

	for attempt := 1; attempt <= 3; attempt++ {
		allowed, err := store.Allow(ctx, key, 3, time.Minute)
		if err != nil || !allowed {
			t.Fatalf("attempt %d: allowed=%v err=%v", attempt, allowed, err)
		}
	}
	allowed, err := store.Allow(ctx, key, 3, time.Minute)
	if err != nil || allowed {
		t.Fatalf("attempt 4 should be denied: allowed=%v err=%v", allowed, err)
	}

	var row RateLimitRecord
	if err := db.Where("key_hash = ?", rateLimitHash(key)).First(&row).Error; err != nil {
		t.Fatal(err)
	}
	if row.Counter != 4 {
		t.Fatalf("counter = %d, want 4", row.Counter)
	}
	if row.KeyHash != rateLimitHash(key) {
		t.Fatalf("key hash mismatch: %q", row.KeyHash)
	}
}

func TestGORMRateLimitStoreExpiryReset(t *testing.T) {
	db := rateLimitTestDB(t)
	now := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
	store := GORMRateLimitStore{DB: db, Now: func() time.Time { return now }}
	ctx := context.Background()

	if allowed, err := store.Allow(ctx, "otp:victim", 1, time.Minute); err != nil || !allowed {
		t.Fatalf("first attempt: allowed=%v err=%v", allowed, err)
	}
	if allowed, err := store.Allow(ctx, "otp:victim", 1, time.Minute); err != nil || allowed {
		t.Fatalf("second attempt must be denied: allowed=%v err=%v", allowed, err)
	}

	now = now.Add(2 * time.Minute)
	if allowed, err := store.Allow(ctx, "otp:victim", 1, time.Minute); err != nil || !allowed {
		t.Fatalf("expired window should reset: allowed=%v err=%v", allowed, err)
	}
	var row RateLimitRecord
	if err := db.Where("key_hash = ?", rateLimitHash("otp:victim")).First(&row).Error; err != nil {
		t.Fatal(err)
	}
	if row.Counter != 1 || !row.ExpiresAt.Equal(now.Add(time.Minute)) {
		t.Fatalf("counter=%d expires=%v", row.Counter, row.ExpiresAt)
	}
}

func TestGORMRateLimitStoreConcurrentCallers(t *testing.T) {
	db := rateLimitTestDB(t)
	store := GORMRateLimitStore{DB: db}
	const (
		limit     = 7
		callers   = 30
		windowTTL = time.Minute
	)
	var allowed atomic.Int64
	var wg sync.WaitGroup
	errCh := make(chan error, callers)
	for i := 0; i < callers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			ok, err := store.Allow(context.Background(), "burst:key", limit, windowTTL)
			if err != nil {
				errCh <- err
				return
			}
			if ok {
				allowed.Add(1)
			}
		}()
	}
	wg.Wait()
	close(errCh)
	for err := range errCh {
		t.Fatal(err)
	}
	if allowed.Load() != limit {
		t.Fatalf("allowed = %d, want %d", allowed.Load(), limit)
	}
	var row RateLimitRecord
	if err := db.Where("key_hash = ?", rateLimitHash("burst:key")).First(&row).Error; err != nil {
		t.Fatal(err)
	}
	if row.Counter != callers {
		t.Fatalf("counter = %d, want %d", row.Counter, callers)
	}
}

func TestTwoServicesShareRateLimitStore(t *testing.T) {
	db := rateLimitTestDB(t)
	newService := func() *Service {
		return newTestService(t, db, func(o *Options) {
			o.RateLimit = &RateLimitOptions{
				Login: RateLimit{Limit: 3, TTLSeconds: 60},
				Store: &GORMRateLimitStore{DB: db},
			}
		})
	}
	first, second := newService(), newService()
	call := func(service *Service) bool {
		c := rateLimitContext("192.0.2.10:1234")
		service.rateLimitMiddleware("login", service.opts.RateLimit.Login)(c)
		return !c.IsAborted()
	}

	if !call(first) || !call(first) {
		t.Fatal("first service should allow its first two attempts")
	}
	if !call(second) {
		t.Fatal("second service should allow the third attempt")
	}
	if call(second) {
		t.Fatal("second service must deny the fourth attempt across the shared store")
	}
}

type recordedRateLimitEvent struct {
	operation string
	outcome   RateLimitOutcome
}

type recordingRateLimitObserver struct {
	mu     sync.Mutex
	events []recordedRateLimitEvent
}

func (o *recordingRateLimitObserver) ObserveRateLimit(operation string, outcome RateLimitOutcome) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.events = append(o.events, recordedRateLimitEvent{operation: operation, outcome: outcome})
}

func (o *recordingRateLimitObserver) snapshot() []recordedRateLimitEvent {
	o.mu.Lock()
	defer o.mu.Unlock()
	return append([]recordedRateLimitEvent(nil), o.events...)
}

func TestRateLimitObserverReceivesDecisions(t *testing.T) {
	db := rateLimitTestDB(t)
	observer := &recordingRateLimitObserver{}
	service := newTestService(t, db, func(o *Options) {
		o.RateLimit = &RateLimitOptions{
			Login:    RateLimit{Limit: 1, TTLSeconds: 60},
			Store:    &GORMRateLimitStore{DB: db},
			Observer: observer,
		}
	})
	call := func() {
		c := rateLimitContext("192.0.2.50:1234")
		service.rateLimitMiddleware("login", service.opts.RateLimit.Login)(c)
	}
	call()
	call()

	events := observer.snapshot()
	if len(events) != 2 {
		t.Fatalf("events = %d, want 2", len(events))
	}
	if events[0].operation != "login" || events[0].outcome != RateLimitAllowed {
		t.Fatalf("first event = %#v", events[0])
	}
	if events[1].operation != "login" || events[1].outcome != RateLimitDenied {
		t.Fatalf("second event = %#v", events[1])
	}
}

func TestRateLimitObserverReceivesStoreErrors(t *testing.T) {
	observer := &recordingRateLimitObserver{}
	service := newTestService(t, authTestDB(t), func(o *Options) {
		o.RateLimit = &RateLimitOptions{
			Login:    RateLimit{Limit: 1, TTLSeconds: 60},
			Store:    failingRateLimitStore{},
			Observer: observer,
		}
	})
	c := rateLimitContext("192.0.2.60:1234")
	service.rateLimitMiddleware("login", service.opts.RateLimit.Login)(c)

	events := observer.snapshot()
	if len(events) != 1 || events[0].outcome != RateLimitError {
		t.Fatalf("events = %#v, want one error", events)
	}
}

func TestRateLimitStoreErrorPolicy(t *testing.T) {
	for _, tc := range []struct {
		name       string
		policy     StoreErrorPolicy
		wantDenied bool
	}{
		{name: "default open", policy: StoreErrorOpen},
		{name: "fail closed", policy: StoreErrorClosed, wantDenied: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			service := newTestService(t, authTestDB(t), func(o *Options) {
				o.RateLimit = &RateLimitOptions{
					Login:        RateLimit{Limit: 1, TTLSeconds: 60},
					Store:        failingRateLimitStore{},
					OnStoreError: tc.policy,
				}
			})
			c := rateLimitContext("192.0.2.20:1234")
			service.rateLimitMiddleware("login", service.opts.RateLimit.Login)(c)
			if denied := c.IsAborted(); denied != tc.wantDenied {
				t.Fatalf("denied = %v, want %v", denied, tc.wantDenied)
			}
			if tc.wantDenied {
				if len(c.Errors) != 1 {
					t.Fatalf("errors = %d, want 1", len(c.Errors))
				}
				appErr, ok := c.Errors[0].Err.(*goerror.AppError)
				if !ok || appErr.Key != goerror.AuthInvalidCredentials {
					t.Fatalf("unexpected error: %v", c.Errors[0].Err)
				}
			}
		})
	}
}

func TestRateLimitStoreErrorPolicyClosedWithHealthyStore(t *testing.T) {
	db := rateLimitTestDB(t)
	service := newTestService(t, db, func(o *Options) {
		o.RateLimit = &RateLimitOptions{
			Login:        RateLimit{Limit: 2, TTLSeconds: 60},
			Store:        &GORMRateLimitStore{DB: db},
			OnStoreError: StoreErrorClosed,
		}
	})
	call := func() bool {
		c := rateLimitContext("192.0.2.40:1234")
		service.rateLimitMiddleware("login", service.opts.RateLimit.Login)(c)
		return !c.IsAborted()
	}
	if !call() || !call() {
		t.Fatal("fail-closed policy must not deny requests when the store is healthy")
	}
	if call() {
		t.Fatal("third request must still be denied by the configured limit")
	}
}

func TestMFARecoverStoreErrorPolicy(t *testing.T) {
	service := newTestService(t, authTestDB(t), func(o *Options) {
		o.RateLimit = &RateLimitOptions{
			Store:        failingRateLimitStore{},
			OnStoreError: StoreErrorClosed,
		}
	})
	if service.allowMFARecover(rateLimitContext("192.0.2.30:1234"), "victim@example.com") {
		t.Fatal("fail-closed policy must deny recovery when the store is unavailable")
	}
}

func TestNewRejectsInvalidStoreErrorPolicy(t *testing.T) {
	_, err := New(Options{
		DB:         authTestDB(t),
		UserEntity: User{},
		JWTSecret:  "test-secret-0123456789abcdef0123456789",
		RateLimit:  &RateLimitOptions{OnStoreError: StoreErrorPolicy("bogus")},
	})
	if err == nil {
		t.Fatal("New must reject an unknown StoreErrorPolicy")
	}
}

func TestNewRejectsNilStore(t *testing.T) {
	_, err := New(Options{
		DB:         authTestDB(t),
		UserEntity: User{},
		JWTSecret:  "test-secret-0123456789abcdef0123456789",
		RateLimit:  &RateLimitOptions{Store: (*GORMRateLimitStore)(nil)},
	})
	if err == nil {
		t.Fatal("New must reject a typed nil RateLimit.Store")
	}
}

func TestCleanupExpiredRateLimits(t *testing.T) {
	db := rateLimitTestDB(t)
	past := time.Now().UTC().Add(-10 * time.Minute)
	store := GORMRateLimitStore{DB: db, Now: func() time.Time { return past }}
	ctx := context.Background()
	for _, key := range []string{"expired:1", "expired:2"} {
		if _, err := store.Allow(ctx, key, 1, time.Minute); err != nil {
			t.Fatal(err)
		}
	}
	store.Now = func() time.Time { return time.Now().UTC() }
	if _, err := store.Allow(ctx, "fresh:1", 1, time.Minute); err != nil {
		t.Fatal(err)
	}

	removed, err := CleanupExpiredRateLimits(ctx, db, 1)
	if err != nil || removed != 1 {
		t.Fatalf("first cleanup removed=%d err=%v", removed, err)
	}
	removed, err = CleanupExpiredRateLimits(ctx, db, 10)
	if err != nil || removed != 1 {
		t.Fatalf("second cleanup removed=%d err=%v", removed, err)
	}
	var fresh int64
	if err := db.Model(&RateLimitRecord{}).Where("key_hash = ?", rateLimitHash("fresh:1")).Count(&fresh).Error; err != nil {
		t.Fatal(err)
	}
	if fresh != 1 {
		t.Fatalf("fresh row was removed: count=%d", fresh)
	}
}

func TestGORMRateLimitStoreDisabledLimitSkipsStore(t *testing.T) {
	store := GORMRateLimitStore{}
	for _, tc := range []struct {
		name  string
		limit int
		ttl   time.Duration
	}{
		{name: "zero limit", limit: 0, ttl: time.Minute},
		{name: "zero ttl", limit: 1, ttl: 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			allowed, err := store.Allow(context.Background(), "any:key", tc.limit, tc.ttl)
			if err != nil || !allowed {
				t.Fatalf("allowed=%v err=%v", allowed, err)
			}
		})
	}
}

func TestGORMRateLimitStoreRejectsEmptyKey(t *testing.T) {
	store := GORMRateLimitStore{DB: rateLimitTestDB(t)}
	if _, err := store.Allow(context.Background(), "  ", 1, time.Minute); err == nil {
		t.Fatal("empty rate limit key must be rejected")
	}
	allowed, err := store.Allow(context.Background(), "valid:key", 1, time.Minute)
	if err != nil || !allowed {
		t.Fatalf("valid key: allowed=%v err=%v", allowed, err)
	}
}

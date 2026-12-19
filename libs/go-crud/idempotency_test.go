package gocrud

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	goerror "github.com/nigussolomon/go-util/libs/go-error"
	"gorm.io/gorm"
)

func idempotencyContext(method, path, key string) (*gin.Context, *httptest.ResponseRecorder) {
	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	request := httptest.NewRequest(method, path, nil)
	if key != "" {
		request.Header.Set(IdempotencyKeyHeader, key)
	}
	c.Request = request
	return c, recorder
}

func TestCreateIdempotencyReplaysWithoutDuplicating(t *testing.T) {
	db := testDB(t, &Post{})
	if err := MigrateIdempotency(db); err != nil {
		t.Fatal(err)
	}
	service := New[Post, CreatePostDTO, UpdatePostDTO](db, Options[Post]{
		Idempotency: IdempotencyOptions{
			Required: true,
			Store:    GORMIdempotencyStore{},
		},
	})
	body := json.RawMessage(`{"title":"retry me","content":"once"}`)

	firstContext, _ := idempotencyContext(http.MethodPost, "/posts", "create-1")
	first, err := service.Create(firstContext, CreatePostDTO{Title: "retry me", Content: "once"}, body)
	if err != nil {
		t.Fatalf("first create: %v", err)
	}

	secondContext, _ := idempotencyContext(http.MethodPost, "/posts", "create-1")
	second, err := service.Create(secondContext, CreatePostDTO{Title: "retry me", Content: "once"}, body)
	if err != nil {
		t.Fatalf("replay create: %v", err)
	}
	if second.ID != first.ID {
		t.Fatalf("replay ID = %d, first ID = %d", second.ID, first.ID)
	}

	var count int64
	if err := db.Model(&Post{}).Count(&count).Error; err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("post count = %d, want 1", count)
	}
}

func TestCreateIdempotencyRejectsChangedRequest(t *testing.T) {
	db := testDB(t, &Post{})
	if err := MigrateIdempotency(db); err != nil {
		t.Fatal(err)
	}
	service := New[Post, CreatePostDTO, UpdatePostDTO](db, Options[Post]{
		Idempotency: IdempotencyOptions{Store: GORMIdempotencyStore{}},
	})
	firstContext, _ := idempotencyContext(http.MethodPost, "/posts", "create-2")
	if _, err := service.Create(firstContext, CreatePostDTO{Title: "one"}, json.RawMessage(`{"title":"one"}`)); err != nil {
		t.Fatal(err)
	}

	secondContext, _ := idempotencyContext(http.MethodPost, "/posts", "create-2")
	_, err := service.Create(secondContext, CreatePostDTO{Title: "two"}, json.RawMessage(`{"title":"two"}`))
	appErr, ok := goerror.As(err)
	if !ok || appErr.Key != goerror.IdempotencyConflict {
		t.Fatalf("error = %#v, want idempotency conflict", err)
	}
}

func TestCreateIdempotencyRequiresKey(t *testing.T) {
	db := testDB(t, &Post{})
	if err := MigrateIdempotency(db); err != nil {
		t.Fatal(err)
	}
	service := New[Post, CreatePostDTO, UpdatePostDTO](db, Options[Post]{
		Idempotency: IdempotencyOptions{
			Required: true,
			Store:    GORMIdempotencyStore{},
		},
	})
	context, _ := idempotencyContext(http.MethodPost, "/posts", "")
	_, err := service.Create(context, CreatePostDTO{Title: "missing"}, json.RawMessage(`{"title":"missing"}`))
	appErr, ok := goerror.As(err)
	if !ok || appErr.Key != goerror.IdempotencyKeyRequired {
		t.Fatalf("error = %#v, want missing-key error", err)
	}
}

func TestEncodeIdempotencyScopeNULFreeAndCollisionResistant(t *testing.T) {
	cases := [][2][]string{
		{{"a:b", "POST", "/x"}, {"a", "b:POST", "/x"}},
		{{"a;4:POST", "b", "/x"}, {"a", "b", "/x"}},
		{{"a\x00b", "POST", "/x"}, {"a\\0b", "POST", "/x"}},
	}
	for _, pair := range cases {
		left := encodeIdempotencyScope(pair[0]...)
		right := encodeIdempotencyScope(pair[1]...)
		if strings.ContainsRune(left, 0) || strings.ContainsRune(right, 0) {
			t.Fatalf("scope contains NUL byte: %q / %q", left, right)
		}
		if left == right {
			t.Fatalf("collision between %v and %v: %q", pair[0], pair[1], left)
		}
	}

	db := testDB(t, &Post{})
	service := New[Post, CreatePostDTO, UpdatePostDTO](db, Options[Post]{
		Idempotency: IdempotencyOptions{Store: GORMIdempotencyStore{}},
	})
	makeCtx := func(tenant, user string) *gin.Context {
		c, _ := idempotencyContext(http.MethodPost, "/x", "k-1")
		c.Set("goauth.user", &struct {
			ID       string
			TenantID string
		}{ID: user, TenantID: tenant})
		return c
	}
	req1, ok, err := service.idempotencyRequest(makeCtx("a:b", "c"), json.RawMessage(`{}`))
	if err != nil || !ok {
		t.Fatalf("req1: ok=%v err=%v", ok, err)
	}
	req2, ok, err := service.idempotencyRequest(makeCtx("a", "b:c"), json.RawMessage(`{}`))
	if err != nil || !ok {
		t.Fatalf("req2: ok=%v err=%v", ok, err)
	}
	if strings.ContainsRune(req1.Scope, 0) || strings.ContainsRune(req2.Scope, 0) {
		t.Fatalf("request scope contains NUL byte: %q / %q", req1.Scope, req2.Scope)
	}
	if req1.Scope == req2.Scope {
		t.Fatalf("tenant/user scope collision: %q", req1.Scope)
	}
}

func TestIdempotencyReclaimsExpiredPendingLease(t *testing.T) {
	db := testDB(t)
	if err := MigrateIdempotency(db); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	store := GORMIdempotencyStore{Now: func() time.Time { return now }}
	expiredLease := now.Add(-time.Minute)
	futureExpiry := now.Add(time.Hour)
	if err := db.Create(&IdempotencyRecord{
		Scope:          encodeIdempotencyScope("anonymous", "POST", "/posts"),
		Key:            "lease-1",
		RequestHash:    "same-hash",
		Status:         idempotencyPending,
		CreatedAt:      now.Add(-10 * time.Minute),
		ExpiresAt:      futureExpiry,
		LeaseExpiresAt: &expiredLease,
	}).Error; err != nil {
		t.Fatal(err)
	}

	// Reclaiming an expired pending lease with a different payload hash while
	// the key itself has not expired must fail with conflict and preserve hash.
	conflict, err := store.Begin(db, IdempotencyRequest{
		Scope:          encodeIdempotencyScope("anonymous", "POST", "/posts"),
		Key:            "lease-1",
		RequestHash:    "different-hash",
		CreatedAt:      now,
		ExpiresAt:      now.Add(24 * time.Hour),
		LeaseExpiresAt: now.Add(5 * time.Minute),
	})
	if err != nil {
		t.Fatal(err)
	}
	if conflict.Kind != IdempotencyConflict {
		t.Fatalf("conflict.Kind = %q, want %q", conflict.Kind, IdempotencyConflict)
	}
	var preserved IdempotencyRecord
	if err := db.Where("scope = ? AND key = ?", encodeIdempotencyScope("anonymous", "POST", "/posts"), "lease-1").First(&preserved).Error; err != nil {
		t.Fatal(err)
	}
	if preserved.RequestHash != "same-hash" {
		t.Fatalf("request_hash overwritten to %q, want %q", preserved.RequestHash, "same-hash")
	}

	// Same hash reclaims the expired pending lease.
	decision, err := store.Begin(db, IdempotencyRequest{
		Scope:          encodeIdempotencyScope("anonymous", "POST", "/posts"),
		Key:            "lease-1",
		RequestHash:    "same-hash",
		CreatedAt:      now,
		ExpiresAt:      now.Add(24 * time.Hour),
		LeaseExpiresAt: now.Add(5 * time.Minute),
	})
	if err != nil {
		t.Fatal(err)
	}
	if decision.Kind != IdempotencyNew {
		t.Fatalf("decision.Kind = %q, want %q", decision.Kind, IdempotencyNew)
	}

	// Active (non-expired) pending lease must still return in_progress.
	active, err := store.Begin(db, IdempotencyRequest{
		Scope:          encodeIdempotencyScope("anonymous", "POST", "/posts"),
		Key:            "lease-1",
		RequestHash:    "same-hash",
		CreatedAt:      now,
		ExpiresAt:      now.Add(24 * time.Hour),
		LeaseExpiresAt: now.Add(5 * time.Minute),
	})
	if err != nil {
		t.Fatal(err)
	}
	if active.Kind != IdempotencyInProgress {
		t.Fatalf("active.Kind = %q, want %q", active.Kind, IdempotencyInProgress)
	}
}

func TestIdempotencyBeginReReadsAfterCASLoss(t *testing.T) {
	now := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	cases := []struct {
		name       string
		winnerHash string
		wantKind   IdempotencyDecisionKind
	}{
		{name: "replay same hash", winnerHash: "same-hash", wantKind: IdempotencyReplay},
		{name: "conflict different hash", winnerHash: "other-hash", wantKind: IdempotencyConflict},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			db := testDB(t)
			if err := MigrateIdempotency(db); err != nil {
				t.Fatal(err)
			}
			scope := encodeIdempotencyScope("anonymous", "POST", "/posts")
			expiredLease := now.Add(-time.Minute)
			if err := db.Create(&IdempotencyRecord{
				Scope:          scope,
				Key:            "cas-1",
				RequestHash:    "same-hash",
				Status:         idempotencyPending,
				CreatedAt:      now.Add(-10 * time.Minute),
				ExpiresAt:      now.Add(time.Hour),
				LeaseExpiresAt: &expiredLease,
			}).Error; err != nil {
				t.Fatal(err)
			}

			// Simulate a concurrent winner completing the reservation right before
			// our conditional Updates runs, forcing RowsAffected == 0.
			fired := false
			if err := db.Callback().Update().Before("gorm:update").Register("test:simulate_cas_loss", func(tx *gorm.DB) {
				if fired || tx.Statement.Table != (IdempotencyRecord{}).TableName() {
					return
				}
				fired = true
				activeLease := now.Add(5 * time.Minute)
				completedAt := now
				if err := tx.Session(&gorm.Session{NewDB: true}).Exec(
					"UPDATE idempotency_keys SET request_hash = ?, status = ?, response_status = ?, response_body = ?, lease_expires_at = ?, completed_at = ? WHERE scope = ? AND key = ?",
					tc.winnerHash, idempotencyCompleted, http.StatusCreated, []byte(`{"id":99}`), activeLease, completedAt, scope, "cas-1",
				).Error; err != nil {
					t.Errorf("simulate winner: %v", err)
				}
			}); err != nil {
				t.Fatal(err)
			}

			store := GORMIdempotencyStore{Now: func() time.Time { return now }}
			decision, err := store.Begin(db, IdempotencyRequest{
				Scope:          scope,
				Key:            "cas-1",
				RequestHash:    "same-hash",
				CreatedAt:      now,
				ExpiresAt:      now.Add(24 * time.Hour),
				LeaseExpiresAt: now.Add(5 * time.Minute),
			})
			if err != nil {
				t.Fatal(err)
			}
			if !fired {
				t.Fatal("CAS simulation callback did not fire")
			}
			if decision.Kind != tc.wantKind {
				t.Fatalf("decision.Kind = %q, want %q", decision.Kind, tc.wantKind)
			}
			if tc.wantKind == IdempotencyReplay && (decision.StatusCode != http.StatusCreated || string(decision.Response) != `{"id":99}`) {
				t.Fatalf("unexpected replay payload: %#v", decision)
			}
		})
	}
}

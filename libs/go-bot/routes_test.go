package gobot

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	goaudit "github.com/nigussolomon/go-util/libs/go-audit"
	goerror "github.com/nigussolomon/go-util/libs/go-error"
)

type fakeAuthorizer struct {
	deny map[string]bool
}

func (a fakeAuthorizer) Require(permission string) gin.HandlerFunc {
	return func(c *gin.Context) {
		if a.deny[permission] {
			c.Error(goerror.Keyed(http.StatusForbidden, goerror.AuthPermissionDenied, nil))
			c.Abort()
			return
		}
		c.Next()
	}
}

func managementRouter(s *Service) *gin.Engine {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	s.RegisterWebhookRoutes(router.Group("/api"))
	s.RegisterManagementRoutes(router.Group("/api"))
	return router
}

func requestJSON(router *gin.Engine, method, path, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	return rec
}

func TestManagementRBAC(t *testing.T) {
	ctx := context.Background()
	service, _, _ := newTestService(t)
	service.opts.Controller.Authorizer = fakeAuthorizer{}
	p, err := service.RegisterBot(ctx, RegisterBotInput{Name: "Bot", Channel: ChannelTelegram, Token: "token"})
	if err != nil {
		t.Fatal(err)
	}
	router := managementRouter(service)
	cases := []struct {
		method     string
		path       string
		permission string
	}{
		{http.MethodPost, "/api/bots", PermWrite},
		{http.MethodGet, "/api/bots", PermRead},
		{http.MethodGet, "/api/bots/" + p.Bot.ID, PermRead},
		{http.MethodPatch, "/api/bots/" + p.Bot.ID, PermWrite},
		{http.MethodDelete, "/api/bots/" + p.Bot.ID, PermDelete},
		{http.MethodPost, "/api/bots/" + p.Bot.ID + "/rotate-secret", PermWrite},
		{http.MethodGet, "/api/bots/" + p.Bot.ID + "/queue", PermOps},
		{http.MethodGet, "/api/bots/" + p.Bot.ID + "/updates", PermOps},
		{http.MethodPost, "/api/bots/" + p.Bot.ID + "/updates/1/retry", PermOps},
		{http.MethodPost, "/api/bots/" + p.Bot.ID + "/updates/1/discard", PermOps},
		{http.MethodGet, "/api/bots/" + p.Bot.ID + "/audit", PermAudit},
		{http.MethodPost, "/api/bots/" + p.Bot.ID + "/send", PermSend},
	}
	for _, tc := range cases {
		t.Run(tc.method+" "+tc.path, func(t *testing.T) {
			service.opts.Controller.Authorizer = fakeAuthorizer{deny: map[string]bool{tc.permission: true}}
			rec := requestJSON(router, tc.method, tc.path, `{}`)
			if rec.Code != http.StatusForbidden {
				t.Fatalf("got %d, want 403: %s", rec.Code, rec.Body.String())
			}
		})
	}

	service.opts.Controller.Authorizer = nil
	if rec := requestJSON(router, http.MethodGet, "/api/bots", ""); rec.Code != http.StatusForbidden {
		t.Fatalf("nil authorizer got %d", rec.Code)
	}
}

func TestCreateSecretShownOnceAndRotation(t *testing.T) {
	ctx := context.Background()
	service, adapter, _ := newTestService(t)
	service.adapters[ChannelTelegram] = strictAdapter()
	service.opts.Controller.Authorizer = fakeAuthorizer{}
	router := managementRouter(service)

	rec := requestJSON(router, http.MethodPost, "/api/bots",
		`{"name":"Bot","channel":"telegram","token":"123:abc"}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", rec.Code, rec.Body.String())
	}
	var created map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}
	secret, _ := created["secretToken"].(string)
	if secret == "" || created["webhookPath"] == "" {
		t.Fatalf("missing provisioning fields: %#v", created)
	}
	if strings.Contains(rec.Body.String(), "123:abc") {
		t.Fatal("bot token leaked into create response")
	}
	id, _ := created["id"].(string)
	slug, _ := created["slug"].(string)

	detail := requestJSON(router, http.MethodGet, "/api/bots/"+id, "")
	if detail.Code != http.StatusOK || strings.Contains(detail.Body.String(), "secretToken") {
		t.Fatalf("detail leaked secret: %d %s", detail.Code, detail.Body.String())
	}
	if err := service.store.SetSecretHash(ctx, id, HashSecret(testSecret)); err != nil {
		t.Fatal(err)
	}
	_ = adapter
	if ok := postWebhook(router, slug, `{"update_id":1}`, testSecret); ok.Code != http.StatusOK {
		t.Fatalf("old secret webhook: %d", ok.Code)
	}

	rotated := requestJSON(router, http.MethodPost, "/api/bots/"+id+"/rotate-secret", "{}")
	if rotated.Code != http.StatusOK {
		t.Fatalf("rotate: %d %s", rotated.Code, rotated.Body.String())
	}
	var rotation map[string]any
	_ = json.Unmarshal(rotated.Body.Bytes(), &rotation)
	newSecret, _ := rotation["secretToken"].(string)
	if newSecret == "" || newSecret == secret {
		t.Fatalf("rotation did not produce a new secret: %#v", rotation)
	}
	if old := postWebhook(router, slug, `{"update_id":2}`, testSecret); old.Code != http.StatusUnauthorized {
		t.Fatalf("old secret still accepted: %d", old.Code)
	}
	if fresh := postWebhook(router, slug, `{"update_id":2}`, newSecret); fresh.Code != http.StatusOK {
		t.Fatalf("new secret rejected: %d", fresh.Code)
	}
}

func TestOpsEndpointsAreBotScoped(t *testing.T) {
	ctx := context.Background()
	service, _, _ := newTestService(t)
	service.opts.Controller.Authorizer = fakeAuthorizer{}
	router := managementRouter(service)
	first, _ := service.RegisterBot(ctx, RegisterBotInput{Name: "First", Channel: ChannelTelegram, Token: "token"})
	second, _ := service.RegisterBot(ctx, RegisterBotInput{Name: "Second", Channel: ChannelTelegram, Token: "token"})
	if _, err := service.queue.Enqueue(ctx, WorkItem{
		BotID: first.Bot.ID, Channel: ChannelTelegram, UpdateID: "55",
		Payload: []byte(`{"update_id":55}`),
	}); err != nil {
		t.Fatal(err)
	}
	other := requestJSON(router, http.MethodGet, "/api/bots/"+second.Bot.ID+"/queue", "")
	if other.Code != http.StatusOK || strings.Contains(other.Body.String(), `"depth":1`) {
		t.Fatalf("cross-bot queue leaked: %d %s", other.Code, other.Body.String())
	}
	list := requestJSON(router, http.MethodGet, "/api/bots/"+second.Bot.ID+"/updates", "")
	if list.Code != http.StatusOK || !strings.Contains(list.Body.String(), `"total":0`) {
		t.Fatalf("cross-bot updates leaked: %d %s", list.Code, list.Body.String())
	}
	retry := requestJSON(router, http.MethodPost,
		"/api/bots/"+second.Bot.ID+"/updates/55/retry", "{}")
	if retry.Code != http.StatusNotFound {
		t.Fatalf("cross-bot retry got %d, want 404", retry.Code)
	}
}

func TestSendEndpointAllowlistAndRateLimit(t *testing.T) {
	ctx := context.Background()
	service, adapter, _ := newTestService(t)
	service.opts.Controller.Authorizer = fakeAuthorizer{}
	service.opts.Controller.SendAllowlist = []string{"42"}
	service.limiter = newSendLimiter(1)
	router := managementRouter(service)
	p, _ := service.RegisterBot(ctx, RegisterBotInput{Name: "Bot", Channel: ChannelTelegram, Token: "token"})

	if rec := requestJSON(router, http.MethodPost, "/api/bots/"+p.Bot.ID+"/send",
		`{"chatId":"99","text":"hi"}`); rec.Code != http.StatusForbidden {
		t.Fatalf("non-allowlisted recipient got %d", rec.Code)
	}
	if rec := requestJSON(router, http.MethodPost, "/api/bots/"+p.Bot.ID+"/send",
		`{"chatId":"42","text":"hi"}`); rec.Code != http.StatusOK {
		t.Fatalf("allowed send got %d: %s", rec.Code, rec.Body.String())
	}
	if rec := requestJSON(router, http.MethodPost, "/api/bots/"+p.Bot.ID+"/send",
		`{"chatId":"42","text":"hi"}`); rec.Code != http.StatusTooManyRequests {
		t.Fatalf("rate limit got %d", rec.Code)
	}
	if len(adapter.tokens) != 1 {
		t.Fatalf("unexpected outbound sends: %d", len(adapter.tokens))
	}
}

type stubAuditReader struct {
	records []goaudit.Record
	query   AuditQuery
}

func (r *stubAuditReader) Read(ctx context.Context, q AuditQuery) ([]goaudit.Record, error) {
	r.query = q
	return r.records, nil
}

func TestAuditEndpointUnavailableAndConfigured(t *testing.T) {
	ctx := context.Background()
	service, _, _ := newTestService(t)
	service.opts.Controller.Authorizer = fakeAuthorizer{}
	router := managementRouter(service)
	p, _ := service.RegisterBot(ctx, RegisterBotInput{Name: "Support", Channel: ChannelTelegram, Token: "token"})

	rec := requestJSON(router, http.MethodGet, "/api/bots/"+p.Bot.ID+"/audit", "")
	if rec.Code != http.StatusNotImplemented || !strings.Contains(rec.Body.String(), string(goerror.BotAuditUnavailable)) {
		t.Fatalf("unavailable audit got %d: %s", rec.Code, rec.Body.String())
	}
	reader := &stubAuditReader{records: []goaudit.Record{{Action: "bot.create", Entity: "bot:Support"}}}
	service.opts.AuditReader = reader
	rec = requestJSON(router, http.MethodGet, "/api/bots/"+p.Bot.ID+"/audit?limit=5", "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "bot.create") {
		t.Fatalf("configured audit got %d: %s", rec.Code, rec.Body.String())
	}
	if reader.query.Entity != "bot:Support" || reader.query.Limit != 5 {
		t.Fatalf("unexpected audit query %#v", reader.query)
	}
	// Nil slice from AuditReader must serialize as [] rather than null.
	service.opts.AuditReader = &stubAuditReader{records: nil}
	rec = requestJSON(router, http.MethodGet, "/api/bots/"+p.Bot.ID+"/audit", "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"records":[]`) {
		t.Fatalf("nil audit records did not serialize as empty array: %d %s", rec.Code, rec.Body.String())
	}
}

func TestManagementValidation(t *testing.T) {
	service, _, _ := newTestService(t)
	service.opts.Controller.Authorizer = fakeAuthorizer{}
	router := managementRouter(service)
	for _, body := range []string{``, `not-json`, `{}`, `{"name":" ","channel":"telegram","token":"x"}`} {
		rec := requestJSON(router, http.MethodPost, "/api/bots", body)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("body %q got %d", body, rec.Code)
		}
	}
	// Confirm JSON content type on a successful response with a body.
	rec := requestJSON(router, http.MethodPost, "/api/bots",
		`{"name":"Bot","channel":"telegram","token":"x"}`)
	if rec.Code != http.StatusCreated || !bytes.Contains([]byte(rec.Header().Get("Content-Type")), []byte("json")) {
		t.Fatalf("unexpected response %d %q", rec.Code, rec.Header().Get("Content-Type"))
	}
	// Invalid channel query filter on list returns 400.
	if badCh := requestJSON(router, http.MethodGet, "/api/bots?channel=bogus", ""); badCh.Code != http.StatusBadRequest {
		t.Fatalf("invalid channel filter got %d, want 400", badCh.Code)
	}
	// Oversized request body returns 413.
	huge := `{"name":"Bot","channel":"telegram","token":"x","metadata":"` + strings.Repeat("a", 200<<10) + `"}`
	if tooBig := requestJSON(router, http.MethodPost, "/api/bots", huge); tooBig.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversized create got %d, want 413", tooBig.Code)
	}
	_ = time.Second
}

func TestSendTextSizeCap(t *testing.T) {
	ctx := context.Background()
	service, _, _ := newTestService(t)
	service.opts.Controller.Authorizer = fakeAuthorizer{}
	service.opts.Controller.SendAllowlist = []string{"42"}
	router := managementRouter(service)
	p, _ := service.RegisterBot(ctx, RegisterBotInput{Name: "Bot", Channel: ChannelTelegram, Token: "token"})

	bigText := `{"chatId":"42","text":"` + strings.Repeat("x", maxSendTextBytes+1) + `"}`
	rec := requestJSON(router, http.MethodPost, "/api/bots/"+p.Bot.ID+"/send", bigText)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("oversized send text got %d, want 400: %s", rec.Code, rec.Body.String())
	}
}

type customAuthorizer struct {
	fn func(c *gin.Context)
}

func (a customAuthorizer) Require(string) gin.HandlerFunc { return a.fn }

func TestGuardHandlesWrittenAndSilentAbort(t *testing.T) {
	service, _, _ := newTestService(t)
	// Case 1: authorizer writes its own 401 and aborts -> guard must not double-write.
	service.opts.Controller.Authorizer = customAuthorizer{fn: func(c *gin.Context) {
		c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"custom": true})
	}}
	router := managementRouter(service)
	rec := requestJSON(router, http.MethodGet, "/api/bots", "")
	if rec.Code != http.StatusUnauthorized || strings.Count(rec.Body.String(), "{") != 1 {
		t.Fatalf("double write or wrong status: %d %s", rec.Code, rec.Body.String())
	}

	// Case 2: authorizer aborts without writing or setting c.Errors -> guard emits 403.
	service.opts.Controller.Authorizer = customAuthorizer{fn: func(c *gin.Context) {
		c.Abort()
	}}
	rec = requestJSON(router, http.MethodGet, "/api/bots", "")
	if rec.Code != http.StatusForbidden {
		t.Fatalf("silent abort got %d, want 403", rec.Code)
	}
}

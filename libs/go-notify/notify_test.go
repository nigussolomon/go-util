package go_notify

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"firebase.google.com/go/v4/messaging"
	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
	goerror "github.com/nigussolomon/go-util/libs/go-error"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

type fakeMessenger struct {
	responses []*messaging.SendResponse
	err       error
	calls     []int
}

func (f *fakeMessenger) SendEach(_ context.Context, messages []*messaging.Message) (*messaging.BatchResponse, error) {
	f.calls = append(f.calls, len(messages))
	if f.err != nil {
		return nil, f.err
	}
	responses := make([]*messaging.SendResponse, 0, len(messages))
	for index := range messages {
		if index < len(f.responses) {
			responses = append(responses, f.responses[index])
		} else {
			responses = append(responses, &messaging.SendResponse{Success: true})
		}
	}
	return &messaging.BatchResponse{Responses: responses}, nil
}

type fcmError struct{ code string }

func (e fcmError) Error() string { return e.code }
func (e fcmError) Code() string  { return e.code }

type fakeMailer struct {
	err  error
	sent []EmailPayload
}

func (f *fakeMailer) Send(payload EmailPayload) error {
	f.sent = append(f.sent, payload)
	return f.err
}

type fakeHub struct {
	events []struct {
		userID, event string
		payload       any
	}
}

func (h *fakeHub) Register(func(string, string, any)) {}

func (h *fakeHub) EmitToUser(userID, event string, payload any) {
	h.events = append(h.events, struct {
		userID, event string
		payload       any
	}{userID, event, payload})
}

func testDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := Migrate(db); err != nil {
		t.Fatal(err)
	}
	// In-memory SQLite is per connection; workers and the test must share one.
	if sqlDB, err := db.DB(); err == nil {
		sqlDB.SetMaxOpenConns(1)
	}
	return db
}

func TestSocketOriginRequiresExactHost(t *testing.T) {
	request := httptest.NewRequest(http.MethodGet, "http://example.com/notify/ws", nil)
	request.Host = "example.com"
	request.Header.Set("Origin", "http://example.com")
	if !sameOrigin(request) {
		t.Fatal("same origin must be accepted")
	}
	request.Header.Set("Origin", "http://example.com.evil.test")
	if sameOrigin(request) {
		t.Fatal("sibling domain must be rejected")
	}
	request.Header.Set("Origin", "https://example.com")
	if !sameOrigin(request) {
		t.Fatal("https origin with same host must be accepted")
	}
}

func TestNewGuardrails(t *testing.T) {
	if _, err := New(Options{DB: testDB(t), FCM: &FCMOptions{Enabled: true}}); err == nil {
		t.Fatal("FCM without credentials must fail")
	}
	if _, err := New(Options{DB: testDB(t), SMTP: &SMTPOptions{Enabled: true}}); err == nil {
		t.Fatal("SMTP without host/port/from must fail")
	}
	if _, err := New(Options{DB: testDB(t)}); err != nil {
		t.Fatalf("default options must be valid: %v", err)
	}
}

func TestDeviceTokensOwnership(t *testing.T) {
	service, err := New(Options{DB: testDB(t)})
	if err != nil {
		t.Fatal(err)
	}
	first, err := service.RegisterDeviceToken("user-1", "token-a", string(PlatformAndroid), "dev-a")
	if err != nil || first.Platform != "android" || first.UserID != "user-1" {
		t.Fatalf("register = %#v, %v", first, err)
	}
	if _, err := service.RegisterDeviceToken("user-2", "token-a", string(PlatformIOS), ""); err == nil {
		t.Fatal("another user must not be able to claim an existing device token")
	} else {
		appErr, ok := goerror.As(err)
		if !ok || appErr.Key != goerror.NotifyDeviceTokenInvalid {
			t.Fatalf("token hijack error = %#v", err)
		}
	}
	updated, err := service.RegisterDeviceToken("user-1", "token-a", string(PlatformIOS), "dev-a")
	if err != nil || updated.UserID != "user-1" || updated.Platform != "ios" || updated.ID != first.ID {
		t.Fatalf("owner upsert = %#v, %v", updated, err)
	}
	tokens, err := service.ListDeviceTokens("user-1")
	if err != nil || len(tokens) != 1 {
		t.Fatalf("list = %#v, %v", tokens, err)
	}
	if _, err := service.UnregisterDeviceToken("user-2", "token-a"); err == nil {
		t.Fatal("non-owner unregister must be denied")
	} else {
		appErr, ok := goerror.As(err)
		if !ok || appErr.Key != goerror.NotifyDeviceTokenInvalid {
			t.Fatalf("non-owner unregister error = %#v", err)
		}
	}
	deleted, err := service.UnregisterDeviceToken("user-1", "token-a")
	if err != nil || !deleted {
		t.Fatalf("owner unregister = %v, %v", deleted, err)
	}
}

func TestPushPrunesDeadTokensAndRecordsHistory(t *testing.T) {
	messenger := &fakeMessenger{responses: []*messaging.SendResponse{
		{Success: true}, {Error: fcmError{code: "messaging/registration-token-not-registered"}},
	}}
	hub := &fakeHub{}
	service, err := New(Options{DB: testDB(t), Messenger: messenger, Hub: hub})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := service.RegisterDeviceToken("user-1", "good", string(PlatformWeb), ""); err != nil {
		t.Fatal(err)
	}
	if _, err := service.RegisterDeviceToken("user-1", "dead", string(PlatformWeb), ""); err != nil {
		t.Fatal(err)
	}
	result, err := service.Push("user-1", PushPayload{Title: "hi", Body: "there"})
	if err != nil {
		t.Fatal(err)
	}
	if result.SuccessCount != 1 || result.FailureCount != 1 {
		t.Fatalf("result = %#v", result)
	}
	tokens, _ := service.ListDeviceTokens("user-1")
	if len(tokens) != 1 || tokens[0].Token != "good" {
		t.Fatalf("dead token not pruned: %#v", tokens)
	}
	list, err := service.GetNotifications(NotifyHistoryQuery{UserID: "user-1"})
	if err != nil || len(list.Data) != 1 || list.Data[0].Status != "failed" {
		t.Fatalf("history = %#v, %v", list, err)
	}
	if len(hub.events) != 1 || hub.events[0].event != NotificationCreatedEvent || hub.events[0].userID != "user-1" {
		t.Fatalf("hub events = %#v", hub.events)
	}
}

func TestPushWithEventDeduplicatesDelivery(t *testing.T) {
	messenger := &fakeMessenger{}
	service, err := New(Options{DB: testDB(t), Messenger: messenger})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := service.RegisterDeviceToken("user-1", "token-a", string(PlatformWeb), ""); err != nil {
		t.Fatal(err)
	}
	payload := PushPayload{Title: "event", Body: "once"}
	first, err := service.PushWithEvent("user-1", "event-1", payload)
	if err != nil {
		t.Fatal(err)
	}
	second, err := service.PushWithEvent("user-1", "event-1", payload)
	if err != nil {
		t.Fatal(err)
	}
	if len(messenger.calls) != 1 || first.SuccessCount != second.SuccessCount {
		t.Fatalf("calls = %#v, first = %#v, second = %#v", messenger.calls, first, second)
	}
	if _, err := service.PushWithEvent("user-1", "event-2", payload); err != nil {
		t.Fatal(err)
	}
	if len(messenger.calls) != 2 {
		t.Fatalf("different event was deduplicated: calls = %#v", messenger.calls)
	}
}

func TestNotificationEventConflict(t *testing.T) {
	mailer := &fakeMailer{}
	service, err := New(Options{DB: testDB(t), Mailer: mailer})
	if err != nil {
		t.Fatal(err)
	}
	if err := service.EmailWithEvent(
		EmailPayload{To: []string{"a@example.com"}, Subject: "one", Text: "body"},
		"user-1", "event-1",
	); err != nil {
		t.Fatal(err)
	}
	err = service.EmailWithEvent(
		EmailPayload{To: []string{"a@example.com"}, Subject: "two", Text: "body"},
		"user-1", "event-1",
	)
	appErr, ok := goerror.As(err)
	if !ok || appErr.Key != goerror.IdempotencyConflict {
		t.Fatalf("error = %#v, want conflict", err)
	}
	if len(mailer.sent) != 1 {
		t.Fatalf("conflicting event was delivered: %d", len(mailer.sent))
	}
}

func TestEmailWithEventRetriesAfterFailure(t *testing.T) {
	mailer := &fakeMailer{err: errors.New("smtp down")}
	service, err := New(Options{DB: testDB(t), Mailer: mailer})
	if err != nil {
		t.Fatal(err)
	}
	payload := EmailPayload{To: []string{"a@example.com"}, Subject: "retry"}
	if err := service.EmailWithEvent(payload, "user-1", "event-retry"); err == nil {
		t.Fatal("expected initial delivery failure")
	}
	mailer.err = nil
	if err := service.EmailWithEvent(payload, "user-1", "event-retry"); err != nil {
		t.Fatal(err)
	}
	if len(mailer.sent) != 2 {
		t.Fatalf("retry sends = %d, want 2", len(mailer.sent))
	}
}

func TestPushWithNoTokensRecordsFailure(t *testing.T) {
	service, err := New(Options{DB: testDB(t), Messenger: &fakeMessenger{}})
	if err != nil {
		t.Fatal(err)
	}
	result, err := service.Push("nobody", PushPayload{Title: "hi"})
	if err != nil || result.SuccessCount != 0 || result.FailureCount != 0 {
		t.Fatalf("push = %#v, %v", result, err)
	}
	list, _ := service.GetNotifications(NotifyHistoryQuery{UserID: "nobody"})
	if len(list.Data) != 1 || list.Data[0].Status != "failed" {
		t.Fatalf("history = %#v", list.Data)
	}
}

func TestPushBatchesAt500(t *testing.T) {
	messenger := &fakeMessenger{}
	service, err := New(Options{DB: testDB(t), Messenger: messenger})
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 501; i++ {
		if _, err := service.RegisterDeviceToken("user-1", fmt.Sprintf("token-%d", i), string(PlatformWeb), ""); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := service.Push("user-1", PushPayload{Title: "batch"}); err != nil {
		t.Fatal(err)
	}
	if len(messenger.calls) != 2 || messenger.calls[0] != 500 || messenger.calls[1] != 1 {
		t.Fatalf("batch calls = %#v", messenger.calls)
	}
}

func TestEmailRecordsSuccessAndFailure(t *testing.T) {
	mailer := &fakeMailer{}
	service, err := New(Options{DB: testDB(t), Mailer: mailer})
	if err != nil {
		t.Fatal(err)
	}
	payload := EmailPayload{To: []string{"a@example.com"}, Subject: "hello", Text: "body"}
	if err := service.Email(payload, "user-1"); err != nil {
		t.Fatal(err)
	}
	mailer.err = errors.New("smtp down")
	if err := service.Email(payload, "user-1"); err == nil {
		t.Fatal("expected SMTP failure")
	}
	list, _ := service.GetNotifications(NotifyHistoryQuery{UserID: "user-1", Channel: "email"})
	if len(list.Data) != 2 {
		t.Fatalf("expected 2 email rows, got %#v", list.Data)
	}
	statuses := map[string]bool{}
	for _, row := range list.Data {
		statuses[row.Status] = true
	}
	if !statuses["sent"] || !statuses["failed"] {
		t.Fatalf("missing sent/failed rows: %#v", statuses)
	}
}

func TestHistoryPaginationAndScope(t *testing.T) {
	service, err := New(Options{DB: testDB(t), Mailer: &fakeMailer{}})
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 3; i++ {
		if err := service.Email(EmailPayload{To: []string{"a@example.com"}, Subject: "subject"}, "user-1"); err != nil {
			t.Fatal(err)
		}
	}
	if err := service.Email(EmailPayload{To: []string{"b@example.com"}, Subject: "other"}, "user-2"); err != nil {
		t.Fatal(err)
	}
	page, err := service.GetNotifications(NotifyHistoryQuery{UserID: "user-1", Page: 2, Limit: 2})
	if err != nil || len(page.Data) != 1 || page.Meta["total"] != int64(3) {
		t.Fatalf("page = %#v, %v", page, err)
	}
	other, _ := service.GetNotifications(NotifyHistoryQuery{UserID: "user-2"})
	if len(other.Data) != 1 || other.Data[0].Subject != "other" {
		t.Fatalf("scope leak: %#v", other.Data)
	}
}

func TestHistoryLimitIsCapped(t *testing.T) {
	service, err := New(Options{DB: testDB(t), Mailer: &fakeMailer{}})
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 105; i++ {
		if err := service.Email(EmailPayload{To: []string{"a@example.com"}, Subject: "subject"}, "user-1"); err != nil {
			t.Fatal(err)
		}
	}
	result, err := service.GetNotifications(NotifyHistoryQuery{UserID: "user-1", Limit: 1000})
	if err != nil {
		t.Fatal(err)
	}
	if result.Meta["limit"] != maxNotifyListLimit || len(result.Data) != maxNotifyListLimit {
		t.Fatalf("limit not capped: meta=%#v rows=%d", result.Meta, len(result.Data))
	}
	if result.Meta["total"] != int64(105) {
		t.Fatalf("total = %#v", result.Meta["total"])
	}
}

func TestEmitToUserDropsFailedConnection(t *testing.T) {
	connections := make(chan *websocket.Conn, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := (&websocket.Upgrader{}).Upgrade(w, r, nil)
		if err != nil {
			return
		}
		connections <- conn
		<-time.After(2 * time.Second)
	}))
	defer server.Close()
	client, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(server.URL, "http"), nil)
	if err != nil {
		t.Fatal(err)
	}
	_ = client.Close()
	serverConn := <-connections
	// Closing the server side guarantees the next write fails immediately;
	// a passive peer close can sit in the TCP buffer and still accept writes.
	_ = serverConn.Close()
	gateway := &socketGateway{rooms: make(map[string]map[*socketConn]bool)}
	gateway.add("user-1", &socketConn{conn: serverConn})

	done := make(chan struct{})
	go func() {
		gateway.emitToUser("user-1", NotificationCreatedEvent, map[string]any{"id": "1"})
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(socketWriteTimeout + time.Second):
		t.Fatal("emit blocked on a failed connection")
	}
	gateway.mu.RLock()
	remaining := len(gateway.rooms["user-1"])
	gateway.mu.RUnlock()
	if remaining != 0 {
		t.Fatalf("failed connection still in room: %d", remaining)
	}
}

func TestTargetUserIDRestrictsNonAdmin(t *testing.T) {
	service, err := New(Options{DB: testDB(t)})
	if err != nil {
		t.Fatal(err)
	}
	member := &NotifyUser{ID: 7, Permissions: []string{"notify.push"}}
	if got := service.targetUserID(member, "victim"); got != "7" {
		t.Fatalf("member targeted %q, want own ID", got)
	}
	admin := &NotifyUser{ID: 9, Permissions: []string{"admin.access"}}
	if got := service.targetUserID(admin, "victim"); got != "victim" {
		t.Fatalf("admin target = %q, want victim", got)
	}
	if got := service.targetUserID(admin, ""); got != "9" {
		t.Fatalf("empty target = %q, want own ID", got)
	}
}

func TestRouteOwnershipAndPermissions(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := testDB(t)
	service, err := New(Options{
		DB: db,
		CurrentUserResolver: func(*gin.Context) *NotifyUser {
			return &NotifyUser{ID: 7}
		},
		Controller: &ControllerOptions{
			Enable:      true,
			Permissions: NotifyPermissions{Devices: "notify.devices"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	authorizer := &denyAuthorizer{}
	service.opts.Authorizer = authorizer
	router := gin.New()
	service.RegisterRoutes(router.Group("/api"))
	req := httptest.NewRequest(http.MethodGet, "/api/notify/devices", nil)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("unauthorized list = %d, want 403", rec.Code)
	}
}

type denyAuthorizer struct{}

func (*denyAuthorizer) Require(string) gin.HandlerFunc {
	return func(c *gin.Context) {
		c.AbortWithStatus(http.StatusForbidden)
	}
}

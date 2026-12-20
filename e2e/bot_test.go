package e2e

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
)

func botReq(method, path, token, body string) (int, map[string]any, []byte) {
	return do(botURL, method, path, token, body)
}

// TestBotRoutingAndDedup covers the public webhook contract with two distinct
// bot registrations. It deliberately uses a fake Telegram token: the test does
// not exercise outbound provider I/O.
func TestBotRoutingAndDedup(t *testing.T) {
	token := loginAt(botURL, "admin@example.com", "password123")
	first := createE2EBot(t, token, "first")
	second := createE2EBot(t, token, "second")

	if first.slug == second.slug {
		t.Fatal("two bots received the same routing slug")
	}
	body := `{"update_id":91001,"message":{"message_id":1,"chat":{"id":7},"text":"hello"}}`
	code, _, _ := botWebhook(first.slug, first.secret, body)
	if code != http.StatusOK {
		t.Fatalf("first webhook = %d", code)
	}
	code, _, _ = botWebhook(first.slug, first.secret, body)
	if code != http.StatusOK {
		t.Fatalf("duplicate webhook = %d", code)
	}

	code, status, _ := botReq(http.MethodGet, "/api/bots/"+first.id+"/queue", token, "")
	if code != http.StatusOK {
		t.Fatalf("queue status = %d: %#v", code, status)
	}
	total := number(status, "pending") + number(status, "processing") + number(status, "done") + number(status, "failed")
	if total != 1 {
		t.Fatalf("duplicate delivery produced %v total updates, want 1: %#v", total, status)
	}

	code, _, _ = botWebhook(second.slug, first.secret, body)
	if code != http.StatusUnauthorized {
		t.Fatalf("cross-bot secret = %d, want 401", code)
	}
	code, _, _ = botWebhook("bad", first.secret, body)
	if code != http.StatusNotFound {
		t.Fatalf("malformed route = %d, want 404", code)
	}
}

func TestBotManagementRBACAndRotation(t *testing.T) {
	token := loginAt(botURL, "admin@example.com", "password123")
	bot := createE2EBot(t, token, "rotation")
	if bot.secret == "" {
		t.Fatal("create bot did not return one-time webhook secret")
	}

	code, fetched, raw := botReq(http.MethodGet, "/api/bots/"+bot.id, token, "")
	if code != http.StatusOK {
		t.Fatalf("get bot = %d: %#v", code, fetched)
	}
	if strings.Contains(string(raw), bot.secret) || stringValue(fetched, "secretToken") != "" {
		t.Fatalf("GET /api/bots/%s leaked one-time webhook secret: %s", bot.id, raw)
	}

	code, audit, _ := botReq(http.MethodGet, "/api/bots/"+bot.id+"/audit", token, "")
	if code != http.StatusOK {
		t.Fatalf("audit with demo reader = %d, want 200: %#v", code, audit)
	}
	if _, ok := audit["records"]; !ok {
		t.Fatalf("audit response missing records: %#v", audit)
	}

	code, rotated, _ := botReq(http.MethodPost, "/api/bots/"+bot.id+"/rotate-secret", token, "{}")
	if code != http.StatusOK {
		t.Fatalf("rotate = %d: %#v", code, rotated)
	}
	newSecret := stringValue(rotated, "secretToken")
	if newSecret == "" || newSecret == bot.secret {
		t.Fatal("rotation did not issue a new secret")
	}
	code, _, _ = botWebhook(bot.slug, bot.secret, `{"update_id":91002}`)
	if code != http.StatusUnauthorized {
		t.Fatalf("old secret after rotation = %d, want 401", code)
	}
	code, _, _ = botWebhook(bot.slug, newSecret, `{"update_id":91002}`)
	if code != http.StatusOK {
		t.Fatalf("new secret after rotation = %d", code)
	}

	code, _, _ = botReq(http.MethodGet, "/api/bots/"+bot.id, "", "")
	if code != http.StatusUnauthorized {
		t.Fatalf("management without auth = %d, want 401", code)
	}
}

type e2eBot struct {
	id     string
	slug   string
	secret string
}

func createE2EBot(t *testing.T, token, name string) e2eBot {
	t.Helper()
	code, body, _ := botReq(http.MethodPost, "/api/bots", token,
		`{"name":"`+name+`","channel":"telegram","token":"123456:test-token"}`)
	if code != http.StatusCreated {
		t.Fatalf("create bot = %d: %#v", code, body)
	}
	return e2eBot{
		id:     stringValue(body, "id"),
		slug:   stringValue(body, "slug"),
		secret: stringValue(body, "secretToken"),
	}
}

func botWebhook(slug, secret, body string) (int, map[string]any, []byte) {
	reqObj, err := http.NewRequest(http.MethodPost, botURL+"/api/webhook/telegram/"+slug, strings.NewReader(body))
	if err != nil {
		panic(err)
	}
	reqObj.Header.Set("X-Telegram-Bot-Api-Secret-Token", secret)
	reqObj.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(reqObj)
	if err != nil {
		panic(err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		panic(err)
	}
	var bodyMap map[string]any
	_ = json.Unmarshal(raw, &bodyMap)
	return resp.StatusCode, bodyMap, raw
}

func loginAt(base, email, password string) string {
	reqObj, err := http.NewRequest(http.MethodPost, base+"/api/auth/login",
		strings.NewReader(fmt.Sprintf(`{"email":%q,"password":%q}`, email, password)))
	if err != nil {
		panic(err)
	}
	reqObj.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(reqObj)
	if err != nil {
		panic(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK {
		panic(fmt.Sprintf("login failed: %d %s", resp.StatusCode, raw))
	}
	var body map[string]any
	if err := json.Unmarshal(raw, &body); err != nil {
		panic(err)
	}
	data, _ := body["data"].(map[string]any)
	return stringValue(data, "accessToken")
}

func stringValue(body map[string]any, key string) string {
	value, _ := body[key].(string)
	return value
}

func number(body map[string]any, key string) float64 {
	value, _ := body[key].(float64)
	return value
}

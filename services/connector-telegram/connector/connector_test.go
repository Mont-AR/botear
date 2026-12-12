package connector

import (
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Mont-AR/botear/services/connector-telegram/telegram"
)

const botToken = "123:ABC"

// fakeTelegram simula la Bot API y guarda los pedidos recibidos.
type fakeTelegram struct {
	calls map[string]map[string]any
	fail  map[string]string
	extra map[string]string
}

func newFake(t *testing.T) (*fakeTelegram, *httptest.Server) {
	f := &fakeTelegram{calls: map[string]map[string]any{}, fail: map[string]string{}}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		prefix := "/bot" + botToken + "/"
		if !strings.HasPrefix(r.URL.Path, prefix) {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = io.WriteString(w, `{"ok":false,"error_code":401,"description":"Unauthorized"}`)
			return
		}
		method := strings.TrimPrefix(r.URL.Path, prefix)
		var payload map[string]any
		_ = json.NewDecoder(r.Body).Decode(&payload)
		f.calls[method] = payload
		if desc, ok := f.fail[method]; ok {
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = io.WriteString(w, `{"ok":false,"error_code":429,"description":"`+desc+`"}`)
			return
		}
		if body, ok := f.extra[method]; ok {
			_, _ = io.WriteString(w, body)
			return
		}
		switch method {
		case "getMe":
			_, _ = io.WriteString(w, `{"ok":true,"result":{"id":1,"first_name":"Botear","username":"botear_bot"}}`)
		case "setWebhook":
			_, _ = io.WriteString(w, `{"ok":true,"result":true}`)
		case "sendMessage":
			_, _ = io.WriteString(w, `{"ok":true,"result":{"message_id":67}}`)
		default:
			w.WriteHeader(http.StatusNotFound)
			_, _ = io.WriteString(w, `{"ok":false,"error_code":404,"description":"Not Found"}`)
		}
	}))
	t.Cleanup(srv.Close)
	return f, srv
}

func call(t *testing.T, h http.Handler, method, path, body string, headers map[string]string) (int, map[string]any) {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	var out map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return rec.Code, out
}

func errorCode(out map[string]any) string {
	e, _ := out["error"].(map[string]any)
	code, _ := e["code"].(string)
	return code
}

func TestManifest(t *testing.T) {
	_, srv := newFake(t)
	code, out := call(t, New(telegram.NewClient(srv.URL), ""), "GET", "/v1/manifest", "", nil)
	if code != 200 || out["id"] != "telegram" || out["contractVersion"] != float64(1) {
		t.Fatalf("got %d %v", code, out)
	}
}

func TestConnectRegistersWebhook(t *testing.T) {
	f, srv := newFake(t)
	h := New(telegram.NewClient(srv.URL), "")
	code, out := call(t, h, "POST", "/v1/connect",
		`{"config":{"botToken":"`+botToken+`","webhookSecret":"s3cret_-x"},"webhookUrl":"https://botear.example/webhooks/b1"}`, nil)
	if code != 200 || out["address"] != "@botear_bot" {
		t.Fatalf("got %d %v", code, out)
	}
	hook := f.calls["setWebhook"]
	if hook["url"] != "https://botear.example/webhooks/b1" || hook["secret_token"] != "s3cret_-x" {
		t.Fatalf("setWebhook = %v", hook)
	}
}

func TestConnectValidatesInput(t *testing.T) {
	_, srv := newFake(t)
	h := New(telegram.NewClient(srv.URL), "")
	for _, body := range []string{
		`{"config":{"botToken":"` + botToken + `","webhookSecret":"con espacios"},"webhookUrl":"https://x.example"}`,
		`{"config":{"botToken":"` + botToken + `","webhookSecret":"ok"},"webhookUrl":"http://x.example"}`,
		`{"config":{"webhookSecret":"ok"},"webhookUrl":"https://x.example"}`,
	} {
		if code, out := call(t, h, "POST", "/v1/connect", body, nil); code != 400 || errorCode(out) != "invalid_request" {
			t.Errorf("got %d %v for %s", code, out, body)
		}
	}
}

func TestConnectWithWrongTokenIsServiceError(t *testing.T) {
	_, srv := newFake(t)
	code, out := call(t, New(telegram.NewClient(srv.URL), ""), "POST", "/v1/connect",
		`{"config":{"botToken":"999:WRONG","webhookSecret":"ok"},"webhookUrl":"https://x.example"}`, nil)
	if code != 502 || errorCode(out) != "service_error" {
		t.Fatalf("got %d %v", code, out)
	}
}

func inbound(secretHeader, update string) string {
	return `{"config":{"botToken":"` + botToken + `","webhookSecret":"abc"},"request":{"method":"POST","headers":{"x-telegram-bot-api-secret-token":"` +
		secretHeader + `"},"body":"` + base64.StdEncoding.EncodeToString([]byte(update)) + `"}}`
}

func TestInboundTranslatesTextMessage(t *testing.T) {
	_, srv := newFake(t)
	update := `{"update_id":1,"message":{"message_id":7,"date":1765506600,"chat":{"id":12345,"type":"private","first_name":"Ana","last_name":"Pérez","username":"ana"},"text":"Horarios"}}`
	code, out := call(t, New(telegram.NewClient(srv.URL), ""), "POST", "/v1/inbound", inbound("abc", update), nil)
	events, _ := out["events"].([]any)
	if code != 200 || len(events) != 1 {
		t.Fatalf("got %d %v", code, out)
	}
	e := events[0].(map[string]any)
	contact := e["contact"].(map[string]any)
	if e["type"] != "message" || e["text"] != "Horarios" || e["externalId"] != "12345:7" ||
		contact["id"] != "12345" || contact["name"] != "Ana Pérez" || contact["handle"] != "@ana" || e["receivedAt"] != "2025-12-12T02:30:00Z" {
		t.Fatalf("event = %v", e)
	}
}

func TestInboundRejectsWrongSecret(t *testing.T) {
	_, srv := newFake(t)
	h := New(telegram.NewClient(srv.URL), "")
	for _, secret := range []string{"", "abd", "abcd"} {
		code, out := call(t, h, "POST", "/v1/inbound", inbound(secret, `{"update_id":1}`), nil)
		if code != 401 || errorCode(out) != "invalid_signature" {
			t.Errorf("secret %q: got %d %v", secret, code, out)
		}
	}
}

func TestInboundUnsupportedAndIgnoredUpdates(t *testing.T) {
	_, srv := newFake(t)
	h := New(telegram.NewClient(srv.URL), "")
	photo := `{"update_id":2,"message":{"message_id":8,"date":1,"chat":{"id":5,"type":"private"},"photo":[]}}`
	_, out := call(t, h, "POST", "/v1/inbound", inbound("abc", photo), nil)
	if e := out["events"].([]any)[0].(map[string]any); e["type"] != "unsupported" {
		t.Fatalf("event = %v", e)
	}
	edited := `{"update_id":3,"edited_message":{"message_id":8,"date":1,"chat":{"id":5},"text":"x"}}`
	_, out = call(t, h, "POST", "/v1/inbound", inbound("abc", edited), nil)
	if events := out["events"].([]any); len(events) != 0 {
		t.Fatalf("events = %v", events)
	}
}

func TestSendWithOptionsShowsButtons(t *testing.T) {
	f, srv := newFake(t)
	h := New(telegram.NewClient(srv.URL), "")
	code, out := call(t, h, "POST", "/v1/send",
		`{"config":{"botToken":"`+botToken+`"},"to":"12345","message":{"text":"Hola","options":["Horarios","Contacto"]}}`, nil)
	if code != 200 || out["externalId"] != "12345:67" {
		t.Fatalf("got %d %v", code, out)
	}
	sent := f.calls["sendMessage"]
	keyboard := sent["reply_markup"].(map[string]any)["keyboard"].([]any)
	if sent["chat_id"] != "12345" || sent["text"] != "Hola" || len(keyboard) != 2 {
		t.Fatalf("sendMessage = %v", sent)
	}
	call(t, h, "POST", "/v1/send", `{"config":{"botToken":"`+botToken+`"},"to":"12345","message":{"text":"Chau"}}`, nil)
	if f.calls["sendMessage"]["reply_markup"].(map[string]any)["remove_keyboard"] != true {
		t.Fatalf("sendMessage = %v", f.calls["sendMessage"])
	}
}

func TestSendRateLimitIsRetryable(t *testing.T) {
	f, srv := newFake(t)
	f.fail["sendMessage"] = "Too Many Requests: retry after 5"
	code, out := call(t, New(telegram.NewClient(srv.URL), ""), "POST", "/v1/send",
		`{"config":{"botToken":"`+botToken+`"},"to":"1","message":{"text":"Hola"}}`, nil)
	e := out["error"].(map[string]any)
	if code != 502 || e["retryable"] != true {
		t.Fatalf("got %d %v", code, out)
	}
}

func TestNetworkErrorDoesNotLeakToken(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	url := srv.URL
	srv.Close()
	code, out := call(t, New(telegram.NewClient(url), ""), "POST", "/v1/send",
		`{"config":{"botToken":"`+botToken+`"},"to":"1","message":{"text":"Hola"}}`, nil)
	raw, _ := json.Marshal(out)
	if code != 502 || strings.Contains(string(raw), botToken) {
		t.Fatalf("got %d %s", code, raw)
	}
}

func TestConnectorTokenIsRequiredWhenSet(t *testing.T) {
	_, srv := newFake(t)
	h := New(telegram.NewClient(srv.URL), "connector-token")
	if code, out := call(t, h, "GET", "/v1/manifest", "", nil); code != 401 || errorCode(out) != "unauthorized" {
		t.Fatalf("got %d %v", code, out)
	}
	if code, _ := call(t, h, "GET", "/v1/manifest", "", map[string]string{"Authorization": "Bearer connector-token"}); code != 200 {
		t.Fatalf("got %d", code)
	}
	if code, _ := call(t, h, "GET", "/healthz", "", nil); code != 200 {
		t.Fatalf("healthz got %d", code)
	}
}

func TestConnectWithoutWebhookUsesPolling(t *testing.T) {
	f, srv := newFake(t)
	f.extra = map[string]string{"deleteWebhook": `{"ok":true,"result":true}`}
	code, out := call(t, New(telegram.NewClient(srv.URL), ""), "POST", "/v1/connect",
		`{"config":{"botToken":"`+botToken+`","webhookSecret":"ok"}}`, nil)
	if code != 200 || out["mode"] != "polling" {
		t.Fatalf("got %d %v", code, out)
	}
	if _, ok := f.calls["deleteWebhook"]; !ok {
		t.Fatal("deleteWebhook was not called")
	}
}

func TestPollReturnsEventsAndNextCursor(t *testing.T) {
	f, srv := newFake(t)
	f.extra = map[string]string{"getUpdates": `{"ok":true,"result":[
		{"update_id":10,"message":{"message_id":1,"date":1,"chat":{"id":5,"first_name":"Ana"},"text":"hola"}},
		{"update_id":11,"edited_message":{"message_id":1,"date":1,"chat":{"id":5},"text":"x"}}]}`}
	h := New(telegram.NewClient(srv.URL), "")
	code, out := call(t, h, "POST", "/v1/poll", `{"config":{"botToken":"`+botToken+`"},"cursor":"10"}`, nil)
	if code != 200 || out["cursor"] != "12" || len(out["events"].([]any)) != 1 {
		t.Fatalf("got %d %v", code, out)
	}
	if f.calls["getUpdates"]["offset"] != float64(10) {
		t.Fatalf("getUpdates = %v", f.calls["getUpdates"])
	}
	f.extra["getUpdates"] = `{"ok":true,"result":[]}`
	_, out = call(t, h, "POST", "/v1/poll", `{"config":{"botToken":"`+botToken+`"},"cursor":"12"}`, nil)
	if out["cursor"] != "12" || len(out["events"].([]any)) != 0 {
		t.Fatalf("got %v", out)
	}
}

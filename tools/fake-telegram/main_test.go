package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func call(t *testing.T, h http.Handler, path string, body any) (int, map[string]any) {
	t.Helper()
	b, _ := json.Marshal(body)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, path, bytes.NewReader(b)))
	var out map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return rec.Code, out
}

func TestTokenEquivocado(t *testing.T) {
	h := Handler("1:OK")
	code, out := call(t, h, "/bot1:MAL/getMe", map[string]any{})
	if code != 401 || out["ok"] != false || out["description"] != "Unauthorized" {
		t.Fatalf("got %d %v", code, out)
	}
}

func TestMensajeEntraYRespuestaSale(t *testing.T) {
	h := Handler("1:OK")
	if code, _ := call(t, h, "/test/messages", map[string]any{"chatId": 7, "name": "Ana", "text": "hola"}); code != 201 {
		t.Fatalf("addMessage: %d", code)
	}
	_, out := call(t, h, "/bot1:OK/getUpdates", map[string]any{"offset": 0})
	updates := out["result"].([]any)
	if len(updates) != 1 {
		t.Fatalf("updates: %v", out)
	}
	id := updates[0].(map[string]any)["update_id"].(float64)

	_, out = call(t, h, "/bot1:OK/getUpdates", map[string]any{"offset": id + 1})
	if n := len(out["result"].([]any)); n != 0 {
		t.Fatalf("el offset no confirmó la actualización: %d", n)
	}

	if _, out = call(t, h, "/bot1:OK/sendMessage", map[string]any{"chat_id": 7, "text": "Hola Ana"}); out["ok"] != true {
		t.Fatalf("sendMessage: %v", out)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/test/sent", nil))
	var sent struct{ Sent []map[string]any }
	_ = json.Unmarshal(rec.Body.Bytes(), &sent)
	if len(sent.Sent) != 1 || sent.Sent[0]["text"] != "Hola Ana" {
		t.Fatalf("sent: %s", rec.Body.String())
	}
}

func TestGetUpdatesConWebhookActivo(t *testing.T) {
	h := Handler("1:OK")
	call(t, h, "/bot1:OK/setWebhook", map[string]any{"url": "https://ejemplo.test/webhooks/x"})
	if code, _ := call(t, h, "/bot1:OK/getUpdates", map[string]any{}); code != 409 {
		t.Fatalf("esperaba 409, got %d", code)
	}
}

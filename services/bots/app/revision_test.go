package app

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Mont-AR/botear/pkg/svc"
)

// Una falla pasajera del servicio de mensajería no desconecta un bot que funcionaba.
func TestFallaPasajeraNoDesconecta(t *testing.T) {
	h := newHarness(t)
	b := h.createBot()
	h.do("PUT", "/v1/bots/"+b.ID+"/connection", owner, map[string]any{"secrets": map[string]string{"botToken": "good"}}, nil)
	if code, body := h.do("POST", "/v1/bots/"+b.ID+"/connection/test", owner, nil, nil); code != 200 {
		t.Fatalf("conectar: %d %s", code, body)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/manifest" {
			svc.JSON(w, 200, Manifest{ContractVersion: 1, ID: "telegram", Name: "Telegram", Version: "0", Config: []Field{
				{Key: "botToken", Label: "Bot token", Secret: true, Required: true},
				{Key: "webhookSecret", Label: "Webhook secret", Secret: true, Required: true, Generated: true}}})
			return
		}
		svc.JSON(w, 502, map[string]any{"error": map[string]any{"code": "service_error", "message": "Too Many Requests", "retryable": true}})
	}))
	defer srv.Close()
	reg, err := ParseConnectors("telegram="+srv.URL, "conn-token")
	if err != nil {
		t.Fatal(err)
	}
	h.app.Connectors = reg
	h.do("POST", "/v1/bots/"+b.ID+"/connection/test", owner, nil, nil)
	h.do("GET", "/v1/bots/"+b.ID, owner, nil, &b)
	if b.Connection.Status != "connected" {
		t.Fatalf("tras una falla pasajera quedó %q", b.Connection.Status)
	}
}

// Otra organización no pausa el bot ni ve cuántos usan un flujo.
func TestOtraOrganizacionNoTocaElBot(t *testing.T) {
	h := newHarness(t)
	b := h.createBot()
	if code, _ := h.do("PUT", "/v1/bots/"+b.ID+"/status", other, map[string]string{"status": "active"}, nil); code != 404 {
		t.Errorf("cambiar el estado: %d", code)
	}
	for org, want := range map[string]int{"o1": 1, "o2": 0} {
		var out struct{ Bots int }
		h.do("GET", "/internal/orgs/"+org+"/flows/f1/usage", nil, nil, &out)
		if out.Bots != want {
			t.Errorf("uso del flujo en %s: %d", org, out.Bots)
		}
	}
}

package app

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/Mont-AR/botear/pkg/svc"
	"github.com/Mont-AR/botear/pkg/svc/svctest"
	"github.com/Mont-AR/botear/services/bots/migrations"
)

const testKey = "000102030405060708090a0b0c0d0e0f101112131415161718191a1b1c1d1e1f"

// fakeConnector imita a connector-telegram: acepta el token "good".
type fakeConnector struct {
	mu       sync.Mutex
	connects []map[string]any
}

func (f *fakeConnector) server(t *testing.T) *httptest.Server {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1/manifest", func(w http.ResponseWriter, _ *http.Request) {
		svc.JSON(w, 200, Manifest{ContractVersion: 1, ID: "telegram", Name: "Telegram", Version: "0", Config: []Field{
			{Key: "botToken", Label: "Bot token", Secret: true, Required: true},
			{Key: "webhookSecret", Label: "Webhook secret", Secret: true, Required: true, Generated: true},
		}})
	})
	mux.HandleFunc("POST /v1/connect", func(w http.ResponseWriter, r *http.Request) {
		var req map[string]any
		_ = json.NewDecoder(r.Body).Decode(&req)
		f.mu.Lock()
		f.connects = append(f.connects, req)
		f.mu.Unlock()
		cfg := req["config"].(map[string]any)
		if cfg["botToken"] != "good" {
			svc.JSON(w, 502, map[string]any{"error": map[string]any{"code": "service_error", "message": "Unauthorized"}})
			return
		}
		mode := "polling"
		if req["webhookUrl"] != "" {
			mode = "webhook"
		}
		svc.JSON(w, 200, map[string]string{"address": "@botear_test_bot", "mode": mode})
	})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer conn-token" {
			svc.JSON(w, 401, map[string]any{"error": map[string]any{"code": "unauthorized", "message": "no"}})
			return
		}
		mux.ServeHTTP(w, r)
	}))
	t.Cleanup(srv.Close)
	return srv
}

type harness struct {
	t    *testing.T
	app  *App
	conn *fakeConnector
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	db := svctest.DB(t, migrations.FS)
	conn := &fakeConnector{}
	reg, err := ParseConnectors("telegram="+conn.server(t).URL, "conn-token")
	if err != nil {
		t.Fatal(err)
	}
	sealer, err := NewSealer(testKey)
	if err != nil {
		t.Fatal(err)
	}
	a := &App{DB: db, Sealer: sealer, Connectors: reg, FlowExists: func(_ context.Context, org, flow string) (bool, error) {
		return org == "o1" && flow == "f1" || org == "o1" && flow == "f2", nil
	}}
	return &harness{t: t, app: a, conn: conn}
}

var (
	owner = &svc.Identity{UserID: "u1", OrgID: "o1", Role: "owner"}
	agent = &svc.Identity{UserID: "u2", OrgID: "o1", Role: "r_agent", Access: svc.Access{Permissions: []string{"flows.view", "bots.view"}, ConversationDefault: []string{"conversations.view"}}}
	other = &svc.Identity{UserID: "u9", OrgID: "o2", Role: "owner"}
)

func (h *harness) do(method, path string, id *svc.Identity, body any, out any) (int, string) {
	h.t.Helper()
	var buf bytes.Buffer
	if body != nil {
		_ = json.NewEncoder(&buf).Encode(body)
	}
	req := httptest.NewRequest(method, path, &buf)
	if id != nil {
		svc.SetIdentity(req.Header, *id)
	}
	rec := httptest.NewRecorder()
	h.app.Routes().ServeHTTP(rec, req)
	if out != nil {
		if err := json.Unmarshal(rec.Body.Bytes(), out); err != nil {
			h.t.Fatalf("%s %s: %v (%s)", method, path, err, rec.Body.String())
		}
	}
	return rec.Code, rec.Body.String()
}

func (h *harness) createBot() Bot {
	h.t.Helper()
	var b Bot
	if code, body := h.do("POST", "/v1/bots", owner, map[string]string{"name": "Recepción", "flowId": "f1", "service": "telegram"}, &b); code != 201 {
		h.t.Fatalf("crear: %d %s", code, body)
	}
	return b
}

func TestCrearBot(t *testing.T) {
	h := newHarness(t)
	b := h.createBot()
	if b.Status != "active" || b.Connection.Status != "not_configured" || len(b.Connection.WebhookToken) != 48 {
		t.Fatalf("bot: %+v", b)
	}
	if code, _ := h.do("POST", "/v1/bots", owner, map[string]string{"name": "X", "flowId": "ex-salon", "service": "telegram"}, nil); code != 400 {
		t.Fatalf("flujo ajeno: %d", code)
	}
	if code, _ := h.do("POST", "/v1/bots", owner, map[string]string{"name": "X", "flowId": "f1", "service": "slack"}, nil); code != 400 {
		t.Fatalf("servicio no instalado: %d", code)
	}
	if code, _ := h.do("POST", "/v1/bots", agent, map[string]string{"name": "X", "flowId": "f1", "service": "telegram"}, nil); code != 403 {
		t.Fatalf("asesor crea: %d", code)
	}
	var list struct{ Bots []Bot }
	h.do("GET", "/v1/bots", agent, nil, &list)
	if len(list.Bots) != 1 || list.Bots[0].Connection.WebhookToken != "" {
		t.Fatalf("lista del asesor: %+v", list)
	}
	h.do("GET", "/v1/bots", other, nil, &list)
	if len(list.Bots) != 0 {
		t.Fatalf("otra organización ve bots ajenos")
	}
	if code, _ := h.do("PUT", "/v1/bots/"+b.ID, owner, map[string]string{"name": "Nuevo", "flowId": "f2"}, &b); code != 200 || b.FlowID != "f2" || b.Name != "Nuevo" {
		t.Fatalf("editar: %d %+v", code, b)
	}
	var services struct{ Services []Manifest }
	h.do("GET", "/v1/services", agent, nil, &services)
	if len(services.Services) != 1 || services.Services[0].ID != "telegram" {
		t.Fatalf("servicios: %+v", services)
	}
}

func TestAsociarATelegram(t *testing.T) {
	h := newHarness(t)
	b := h.createBot()
	if code, _ := h.do("POST", "/v1/bots/"+b.ID+"/connection/test", owner, nil, nil); code != 400 {
		t.Fatalf("probar sin datos: %d", code)
	}
	code, body := h.do("PUT", "/v1/bots/"+b.ID+"/connection", owner, map[string]any{"values": map[string]string{}, "secrets": map[string]string{"botToken": " good "}}, &b)
	if code != 200 || b.Connection.Status != "untested" || strings.Join(b.Connection.SecretsSet, ",") != "botToken" {
		t.Fatalf("guardar: %d %+v", code, b)
	}
	if strings.Contains(body, "good") {
		t.Fatalf("la respuesta trae el secreto: %s", body)
	}
	// El secreto queda cifrado en la base.
	var raw []byte
	if err := h.app.DB.QueryRow(context.Background(), `SELECT conn_secrets FROM bots WHERE id = $1`, b.ID).Scan(&raw); err != nil || bytes.Contains(raw, []byte("good")) || len(raw) == 0 {
		t.Fatalf("secreto en la base: %v %q", err, raw)
	}
	if code, body = h.do("POST", "/v1/bots/"+b.ID+"/connection/test", owner, nil, &b); code != 200 {
		t.Fatalf("probar: %d %s", code, body)
	}
	if b.Connection.Status != "connected" || b.Connection.Address == nil || *b.Connection.Address != "@botear_test_bot" || *b.Connection.Mode != "polling" {
		t.Fatalf("conectado: %+v", b.Connection)
	}
	sent := h.conn.connects[0]
	cfg := sent["config"].(map[string]any)
	if cfg["botToken"] != "good" || cfg["webhookSecret"] != b.Connection.WebhookToken || sent["webhookUrl"] != "" {
		t.Fatalf("pedido al conector: %+v", sent)
	}
	// Guardar sin secreto conserva el token, pero hay que volver a probar.
	h.do("PUT", "/v1/bots/"+b.ID+"/connection", owner, map[string]any{"values": map[string]string{}, "secrets": map[string]string{}}, &b)
	if b.Connection.Status != "untested" || b.Connection.Address != nil {
		t.Fatalf("después de guardar: %+v", b.Connection)
	}
	// Con URL pública, el conector configura el webhook.
	h.app.PublicURL = "https://botear.example.com"
	h.do("POST", "/v1/bots/"+b.ID+"/connection/test", owner, nil, &b)
	if b.Connection.WebhookURL != "https://botear.example.com/webhooks/"+b.ID {
		t.Fatalf("URL del webhook: %+v", b.Connection)
	}
	var seen Bot
	if h.do("GET", "/v1/bots/"+b.ID, agent, nil, &seen); seen.Connection.WebhookURL != "" || seen.Connection.WebhookToken != "" {
		t.Fatalf("un agente ve los datos del webhook: %+v", seen.Connection)
	}
	if *b.Connection.Mode != "webhook" || h.conn.connects[1]["webhookUrl"] != "https://botear.example.com/webhooks/"+b.ID {
		t.Fatalf("webhook: %+v", h.conn.connects[1])
	}
	// conversations recibe la configuración descifrada por la red interna.
	var rt RuntimeBot
	h.do("GET", "/internal/bots/"+b.ID, nil, nil, &rt)
	if rt.Config["botToken"] != "good" || !rt.Connected || !rt.Active || rt.OrgID != "o1" || rt.ConnectorURL == "" {
		t.Fatalf("interno: %+v", rt)
	}
	var polling struct{ Bots []RuntimeBot }
	h.do("GET", "/internal/bots?mode=polling", nil, nil, &polling)
	if len(polling.Bots) != 0 {
		t.Fatalf("un bot con webhook aparece para consultar: %+v", polling)
	}
	h.do("GET", "/internal/bots?mode=webhook", nil, nil, &polling)
	if len(polling.Bots) != 1 {
		t.Fatalf("bots con webhook: %+v", polling)
	}
	// Pausado, conversations lo sigue recibiendo para guardar los mensajes, pero no le responde a nadie.
	h.do("PUT", "/v1/bots/"+b.ID+"/status", owner, map[string]string{"status": "paused"}, &b)
	h.do("GET", "/internal/bots", nil, nil, &polling)
	if b.Status != "paused" || len(polling.Bots) != 1 || polling.Bots[0].Active {
		t.Fatalf("pausado: %+v %+v", b, polling)
	}
}

func TestTokenRechazado(t *testing.T) {
	h := newHarness(t)
	b := h.createBot()
	h.do("PUT", "/v1/bots/"+b.ID+"/connection", owner, map[string]any{"secrets": map[string]string{"botToken": "bad"}}, nil)
	var e struct {
		Error struct{ Code, Message string } `json:"error"`
	}
	if code, _ := h.do("POST", "/v1/bots/"+b.ID+"/connection/test", owner, nil, &e); code != 400 || e.Error.Message != "The connection failed: Unauthorized" {
		t.Fatalf("token rechazado: %d %+v", code, e)
	}
	h.do("GET", "/v1/bots/"+b.ID, owner, nil, &b)
	if b.Connection.Status != "untested" {
		t.Fatalf("estado: %+v", b.Connection)
	}
}

func TestBorrarYUso(t *testing.T) {
	h := newHarness(t)
	b := h.createBot()
	var usage struct{ Bots int }
	h.do("GET", "/internal/orgs/o1/flows/f1/usage", nil, nil, &usage)
	if usage.Bots != 1 {
		t.Fatalf("uso: %+v", usage)
	}
	// Antes y después de borrar el bot: un mensaje puede entrar en el medio.
	var deleted []string
	h.app.OnDelete = func(_ context.Context, id string) error { deleted = append(deleted, id); return nil }
	if code, _ := h.do("DELETE", "/v1/bots/"+b.ID, agent, nil, nil); code != 403 {
		t.Fatalf("asesor borra: %d", code)
	}
	if code, _ := h.do("DELETE", "/v1/bots/"+b.ID, other, nil, nil); code != 404 {
		t.Fatalf("otra organización borra: %d", code)
	}
	if code, _ := h.do("DELETE", "/v1/bots/"+b.ID, owner, nil, nil); code != 204 || len(deleted) != 2 {
		t.Fatalf("borrar: %d %v", code, deleted)
	}
	h.do("GET", "/internal/orgs/o1/flows/f1/usage", nil, nil, &usage)
	if usage.Bots != 0 {
		t.Fatalf("uso después de borrar: %+v", usage)
	}
}

func TestSecretoAtadoAlBot(t *testing.T) {
	s, _ := NewSealer(testKey)
	sealed, _ := s.Seal("b1", map[string]string{"botToken": "x"})
	if _, err := s.Open("b2", sealed); err == nil {
		t.Fatal("un secreto de otro bot se pudo descifrar")
	}
	got, err := s.Open("b1", sealed)
	if err != nil || got["botToken"] != "x" {
		t.Fatalf("descifrar: %v %v", got, err)
	}
	if _, err := NewSealer("corta"); err == nil {
		t.Fatal("aceptó una clave inválida")
	}
}

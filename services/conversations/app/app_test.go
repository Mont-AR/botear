package app

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"sync"
	"testing"

	"github.com/Mont-AR/botear/pkg/svc"
	"github.com/Mont-AR/botear/pkg/svc/svctest"
	"github.com/Mont-AR/botear/services/conversations/migrations"
)

// fakeEngine: sin nodo saluda con la opción "Ayuda"; con "Ayuda" pasa a un asesor.
func fakeEngine(t *testing.T) *httptest.Server {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Flow  json.RawMessage `json:"flow"`
			State struct {
				NodeID *string `json:"nodeId"`
			} `json:"state"`
			Input   string `json:"input"`
			APIMode string `json:"apiMode"`
			OrgID   string `json:"orgId"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		if req.APIMode != "live" || req.OrgID == "" {
			t.Errorf("apiMode = %q, orgId = %q", req.APIMode, req.OrgID)
		}
		if req.State.NodeID != nil && *req.State.NodeID == "start" && req.Input == "Ayuda" {
			svc.JSON(w, 200, map[string]any{"state": map[string]any{"nodeId": "human", "variables": map[string]any{"pidio": "ayuda"}}, "replies": []string{"Ya te atiende una persona."}, "options": []string{}, "handoff": true})
			return
		}
		svc.JSON(w, 200, map[string]any{"state": map[string]any{"nodeId": "start", "variables": map[string]any{}}, "replies": []string{"Hola"}, "options": []string{"Ayuda"}, "handoff": false})
	}))
	t.Cleanup(srv.Close)
	return srv
}

type sent struct {
	To      string
	Text    string
	Options []string
}

type fakeConnector struct {
	mu      sync.Mutex
	sent    []sent
	queue   []Event
	cursors []string
}

func (f *fakeConnector) server(t *testing.T) *httptest.Server {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /v1/send", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Config  map[string]string `json:"config"`
			To      string            `json:"to"`
			Message struct {
				Text    string   `json:"text"`
				Options []string `json:"options"`
			} `json:"message"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		if req.Config["botToken"] != "good" {
			svc.JSON(w, 502, map[string]any{"error": map[string]any{"code": "service_error", "message": "Unauthorized"}})
			return
		}
		f.mu.Lock()
		f.sent = append(f.sent, sent{req.To, req.Message.Text, req.Message.Options})
		f.mu.Unlock()
		svc.JSON(w, 200, map[string]string{"externalId": "x"})
	})
	mux.HandleFunc("POST /v1/poll", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Cursor string `json:"cursor"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		f.mu.Lock()
		defer f.mu.Unlock()
		f.cursors = append(f.cursors, req.Cursor)
		n, _ := strconv.Atoi(req.Cursor)
		events := []Event{}
		if n < len(f.queue) {
			events = f.queue[n:]
		}
		svc.JSON(w, 200, map[string]any{"events": events, "cursor": strconv.Itoa(len(f.queue))})
	})
	mux.HandleFunc("POST /v1/inbound", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Config  map[string]string `json:"config"`
			Request struct {
				Method  string            `json:"method"`
				Query   map[string]string `json:"query"`
				Headers map[string]string `json:"headers"`
				Body    string            `json:"body"`
			} `json:"request"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		if req.Request.Method == "GET" && req.Request.Query["hub.verify_token"] == req.Config["webhookSecret"] {
			// Los eventos de una verificación no se atienden.
			svc.JSON(w, 200, map[string]any{"events": []Event{event("v1", "9", "hola")},
				"respond": map[string]any{"status": 200, "contentType": "text/plain", "body": req.Request.Query["hub.challenge"]}})
			return
		}
		if req.Request.Headers["X-Secret"] != req.Config["webhookSecret"] {
			svc.JSON(w, 401, map[string]any{"error": map[string]any{"code": "invalid_signature", "message": "no"}})
			return
		}
		f.mu.Lock()
		events := f.queue
		f.mu.Unlock()
		svc.JSON(w, 200, map[string]any{"events": events})
	})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer conn" {
			w.WriteHeader(401)
			return
		}
		mux.ServeHTTP(w, r)
	}))
	t.Cleanup(srv.Close)
	return srv
}

type fakeDeps struct {
	mu        sync.Mutex
	bots      map[string]RuntimeBot
	flows     map[string]bool
	members   map[string]svc.Identity
	memberErr error
	// afterMember corre después de cada consulta de un miembro, para simular un cambio de rol.
	afterMember func()
}

func (d *fakeDeps) Member(_ context.Context, org, user string) (svc.Identity, error) {
	if d.memberErr != nil {
		return svc.Identity{}, d.memberErr
	}
	m, ok := d.members[user]
	if d.afterMember != nil {
		d.afterMember()
	}
	if !ok || m.OrgID != org {
		return m, &svc.CallError{Status: 404, Code: svc.CodeNotFound}
	}
	return m, nil
}

func (d *fakeDeps) Bot(_ context.Context, id string) (RuntimeBot, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	b, ok := d.bots[id]
	if !ok {
		return b, &svc.CallError{Status: 404, Code: svc.CodeNotFound}
	}
	return b, nil
}

func (d *fakeDeps) PollingBots(context.Context) ([]RuntimeBot, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	out := []RuntimeBot{}
	for _, b := range d.bots {
		if b.Mode == "polling" && b.Connected {
			out = append(out, b)
		}
	}
	return out, nil
}

func (d *fakeDeps) Flow(_ context.Context, org, id string) (json.RawMessage, error) {
	if !d.flows[org+"/"+id] {
		return nil, &svc.CallError{Status: 404, Code: svc.CodeNotFound}
	}
	return json.RawMessage(`{"start":"start","nodes":{}}`), nil
}

type harness struct {
	t    *testing.T
	app  *App
	conn *fakeConnector
	deps *fakeDeps
	h    http.Handler
}

func newHarness(t *testing.T, mode string) *harness {
	t.Helper()
	conn := &fakeConnector{}
	url := conn.server(t).URL
	deps := &fakeDeps{
		bots: map[string]RuntimeBot{"b1": {ID: "b1", OrgID: "o1", Service: "telegram", FlowID: "f1", Active: true, Connected: true, Mode: mode,
			ConnectorURL: url, Config: map[string]string{"botToken": "good", "webhookSecret": "s3cret"}}},
		flows: map[string]bool{"o1/f1": true},
	}
	a := &App{DB: svctest.DB(t, migrations.FS), Deps: deps, Engine: svc.NewClient(fakeEngine(t).URL, "x"), ConnectorToken: "conn"}
	return &harness{t: t, app: a, conn: conn, deps: deps, h: a.Routes("internal")}
}

func event(id, contact, text string) Event {
	ev := Event{Type: "message", ExternalID: id, Text: text}
	ev.Contact.ID = contact
	ev.Contact.Name = "Ana"
	ev.Contact.Handle = "@ana"
	return ev
}

var owner = &svc.Identity{UserID: "u1", OrgID: "o1", Role: "owner"}

func (h *harness) do(method, path string, id *svc.Identity, headers map[string]string, body any, out any) int {
	h.t.Helper()
	var buf bytes.Buffer
	if body != nil {
		_ = json.NewEncoder(&buf).Encode(body)
	}
	req := httptest.NewRequest(method, path, &buf)
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	if id != nil {
		req.Header.Set(svc.HeaderInternalToken, "internal")
		svc.SetIdentity(req.Header, *id)
	}
	rec := httptest.NewRecorder()
	h.h.ServeHTTP(rec, req)
	if out != nil {
		if err := json.Unmarshal(rec.Body.Bytes(), out); err != nil {
			h.t.Fatalf("%s %s: %v (%s)", method, path, err, rec.Body.String())
		}
	}
	return rec.Code
}

type inbox struct {
	Conversations []Conversation `json:"conversations"`
	Messages      []Message      `json:"messages"`
}

func TestConsultaYRespuesta(t *testing.T) {
	h := newHarness(t, "polling")
	ctx := context.Background()
	h.conn.queue = []Event{event("100:1", "100", "hola")}
	h.app.PollOnce(ctx)
	if len(h.conn.sent) != 1 || h.conn.sent[0].Text != "Hola" || h.conn.sent[0].To != "100" || h.conn.sent[0].Options[0] != "Ayuda" {
		t.Fatalf("primera respuesta: %+v", h.conn.sent)
	}
	// La segunda consulta sigue desde el cursor guardado y no repite.
	h.app.PollOnce(ctx)
	if len(h.conn.sent) != 1 || h.conn.cursors[1] != "1" {
		t.Fatalf("repitió: %+v %v", h.conn.sent, h.conn.cursors)
	}
	h.conn.queue = append(h.conn.queue, event("100:2", "100", "Ayuda"))
	h.app.PollOnce(ctx)
	if len(h.conn.sent) != 2 || h.conn.sent[1].Text != "Ya te atiende una persona." {
		t.Fatalf("segunda respuesta: %+v", h.conn.sent)
	}
	var box inbox
	h.do("GET", "/v1/conversations", owner, nil, nil, &box)
	if len(box.Conversations) != 1 || len(box.Messages) != 4 {
		t.Fatalf("bandeja: %+v", box)
	}
	c := box.Conversations[0]
	if c.HandledBy != "waiting" || c.Contact != "@ana" || c.ContactName != "Ana" || *c.CurrentNode != "human" || c.Variables["pidio"] != "ayuda" || c.LastInboundAt == nil {
		t.Fatalf("conversación: %+v", c)
	}
	if box.Messages[0].Direction != "in" || box.Messages[1].Author.Kind != "bot" || *box.Messages[1].Status != "delivered" {
		t.Fatalf("mensajes: %+v", box.Messages)
	}
	// Esperando a un asesor, el bot no responde.
	h.conn.queue = append(h.conn.queue, event("100:3", "100", "¿hola?"))
	h.app.PollOnce(ctx)
	if len(h.conn.sent) != 2 {
		t.Fatalf("respondió esperando a un asesor: %+v", h.conn.sent)
	}
	// Una persona responde y después lo devuelve al bot.
	var m Message
	if code := h.do("POST", "/v1/conversations/"+c.ID+"/messages", owner, nil, map[string]string{"body": "Hola, soy Juan"}, &m); code != 201 || m.Author.Kind != "human" || len(h.conn.sent) != 3 {
		t.Fatalf("respuesta humana: %d %+v", code, m)
	}
	h.do("POST", "/v1/conversations/"+c.ID+"/hand-back", owner, nil, nil, &c)
	if c.HandledBy != "bot" {
		t.Fatalf("devolver: %+v", c)
	}
	// Otra organización no ve la conversación.
	h.do("GET", "/v1/conversations", &svc.Identity{UserID: "x", OrgID: "o2", Role: "owner"}, nil, nil, &box)
	if len(box.Conversations) != 0 {
		t.Fatal("otra organización ve conversaciones ajenas")
	}
}

// Con el bot pausado, los mensajes se guardan al llegar y no se responden, tampoco al reanudarlo.
func TestPausado(t *testing.T) {
	h := newHarness(t, "polling")
	ctx := context.Background()
	activo := func(v bool) {
		b := h.deps.bots["b1"]
		b.Active = v
		h.deps.bots["b1"] = b
	}
	activo(false)
	h.conn.queue = []Event{event("100:1", "100", "hola"), event("100:2", "100", "¿están?")}
	h.app.PollOnce(ctx)
	var box inbox
	h.do("GET", "/v1/conversations", owner, nil, nil, &box)
	if len(h.conn.sent) != 0 || len(box.Conversations) != 1 || len(box.Messages) != 2 {
		t.Fatalf("pausado: %+v %+v", h.conn.sent, box)
	}
	activo(true)
	h.app.PollOnce(ctx)
	if len(h.conn.sent) != 0 {
		t.Fatalf("al reanudar respondió mensajes viejos: %+v", h.conn.sent)
	}
	h.conn.queue = append(h.conn.queue, event("100:3", "100", "hola"))
	h.app.PollOnce(ctx)
	if len(h.conn.sent) != 1 {
		t.Fatalf("no volvió a responder: %+v", h.conn.sent)
	}
}

func TestReintentoSiFallaElMotor(t *testing.T) {
	h := newHarness(t, "polling")
	h.app.Engine = svc.NewClient("http://127.0.0.1:1", "x") // no responde
	h.conn.queue = []Event{event("100:1", "100", "hola")}
	h.app.PollOnce(context.Background())
	if len(h.conn.cursors) != 1 {
		t.Fatal("no consultó")
	}
	var n int
	_ = h.app.DB.QueryRow(context.Background(), `SELECT count(*) FROM messages`).Scan(&n)
	if n != 1 || len(h.conn.sent) != 0 {
		t.Fatalf("tiene que quedar guardado y pendiente: %d, %+v", n, h.conn.sent)
	}
	h.app.Engine = svc.NewClient(fakeEngine(t).URL, "x")
	h.app.PollOnce(context.Background())
	if h.conn.cursors[1] == "" || len(h.conn.sent) != 1 {
		t.Fatalf("no reintentó: %v %+v", h.conn.cursors, h.conn.sent)
	}
}

func TestWebhook(t *testing.T) {
	h := newHarness(t, "webhook")
	h.conn.queue = []Event{event("200:1", "200", "hola")}
	if code := h.do("POST", "/webhooks/b1", nil, map[string]string{"X-Secret": "mal"}, map[string]any{}, nil); code != 401 || len(h.conn.sent) != 0 {
		t.Fatalf("firma inválida: %d", code)
	}
	if code := h.do("POST", "/webhooks/b1", nil, map[string]string{"X-Secret": "s3cret"}, map[string]any{}, nil); code != 200 || len(h.conn.sent) != 1 {
		t.Fatalf("webhook: %d %+v", code, h.conn.sent)
	}
	// El servicio reenvía el mismo webhook: se descarta.
	h.do("POST", "/webhooks/b1", nil, map[string]string{"X-Secret": "s3cret"}, map[string]any{}, nil)
	if len(h.conn.sent) != 1 {
		t.Fatalf("respondió dos veces: %+v", h.conn.sent)
	}
	if code := h.do("POST", "/webhooks/nope", nil, nil, map[string]any{}, nil); code != 404 {
		t.Fatalf("bot desconocido: %d", code)
	}
	// Un bot en modo consulta no acepta webhooks.
	b := h.deps.bots["b1"]
	b.Mode = "polling"
	h.deps.bots["b1"] = b
	if code := h.do("POST", "/webhooks/b1", nil, map[string]string{"X-Secret": "s3cret"}, map[string]any{}, nil); code != 404 {
		t.Fatalf("webhook en modo consulta: %d", code)
	}
	// Los endpoints de la bandeja exigen el token interno.
	req := httptest.NewRequest("GET", "/v1/conversations", nil)
	rec := httptest.NewRecorder()
	h.h.ServeHTTP(rec, req)
	if rec.Code != 401 {
		t.Fatalf("sin token interno: %d", rec.Code)
	}
}

func TestEnvioFallidoYBorrar(t *testing.T) {
	h := newHarness(t, "polling")
	b := h.deps.bots["b1"]
	b.Config = map[string]string{"botToken": "revocado"}
	h.deps.bots["b1"] = b
	h.conn.queue = []Event{event("100:1", "100", "hola")}
	h.app.PollOnce(context.Background())
	var box inbox
	h.do("GET", "/v1/conversations", owner, nil, nil, &box)
	if len(box.Messages) != 2 || *box.Messages[1].Status != "failed" || *box.Messages[1].Error != "Unauthorized" {
		t.Fatalf("envío fallido: %+v", box.Messages)
	}
	if code := h.do("DELETE", "/v1/conversations/"+box.Conversations[0].ID, agente, nil, nil, nil); code != 403 {
		t.Fatalf("asesor borra: %d", code)
	}
	req := httptest.NewRequest("DELETE", "/internal/bots/b1", nil)
	req.Header.Set(svc.HeaderInternalToken, "internal")
	rec := httptest.NewRecorder()
	h.h.ServeHTTP(rec, req)
	h.do("GET", "/v1/conversations", owner, nil, nil, &box)
	if rec.Code != 204 || len(box.Conversations) != 0 || len(box.Messages) != 0 {
		t.Fatalf("borrar bot: %d %+v", rec.Code, box)
	}
}

func TestFlujoBorrado(t *testing.T) {
	h := newHarness(t, "polling")
	h.deps.flows = map[string]bool{}
	h.conn.queue = []Event{event("100:1", "100", "hola")}
	h.app.PollOnce(context.Background())
	// Sin flujo no responde, pero no traba la consulta: el cursor avanza.
	h.app.PollOnce(context.Background())
	if len(h.conn.sent) != 0 || h.conn.cursors[1] != "1" {
		t.Fatalf("flujo borrado: %+v %v", h.conn.sent, h.conn.cursors)
	}
}

// Meta verifica la URL con un GET mientras se prueba la conexión: el bot todavía no está conectado.
func TestVerificarWebhook(t *testing.T) {
	h := newHarness(t, "")
	bot := h.deps.bots["b1"]
	bot.Connected = false
	h.deps.bots["b1"] = bot
	get := func(path string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		h.h.ServeHTTP(rec, httptest.NewRequest("GET", path, nil))
		return rec
	}
	rec := get("/webhooks/b1?hub.mode=subscribe&hub.verify_token=s3cret&hub.challenge=1158")
	if rec.Code != 200 || rec.Body.String() != "1158" || rec.Header().Get("Content-Type") != "text/plain" {
		t.Fatalf("verificación: %d %q %v", rec.Code, rec.Body, rec.Header())
	}
	if len(h.conn.sent) != 0 {
		t.Fatalf("una verificación atendió mensajes: %+v", h.conn.sent)
	}
	if rec := get("/webhooks/b1?hub.verify_token=otro&hub.challenge=1158"); rec.Code != 401 || rec.Body.String() == "1158" {
		t.Fatalf("token equivocado: %d %q", rec.Code, rec.Body)
	}
	if rec := get("/webhooks/nope"); rec.Code != 404 {
		t.Fatalf("bot desconocido: %d", rec.Code)
	}
	// Sin conectar, los mensajes se siguen rechazando.
	if code := h.do("POST", "/webhooks/b1", nil, map[string]string{"X-Secret": "s3cret"}, map[string]any{}, nil); code != 404 {
		t.Fatalf("mensaje a un bot sin conectar: %d", code)
	}
}

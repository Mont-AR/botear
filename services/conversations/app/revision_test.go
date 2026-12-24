package app

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Mont-AR/botear/pkg/svc"
)

// Casos que encontró la revisión adversaria del core único.

func (h *harness) motor(fn http.HandlerFunc) {
	srv := httptest.NewServer(fn)
	h.t.Cleanup(srv.Close)
	h.app.Engine = svc.NewClient(srv.URL, "x")
}

func (h *harness) guardados(direction string) (n int) {
	h.t.Helper()
	if err := h.app.DB.QueryRow(context.Background(), `SELECT count(*) FROM messages WHERE direction = $1`, direction).Scan(&n); err != nil {
		h.t.Fatal(err)
	}
	return n
}

func (h *harness) enviados() int {
	h.conn.mu.Lock()
	defer h.conn.mu.Unlock()
	return len(h.conn.sent)
}

func respuesta(w http.ResponseWriter, vars map[string]any, replies ...string) {
	svc.JSON(w, 200, map[string]any{"state": map[string]any{"nodeId": "start", "variables": vars}, "replies": replies, "options": []string{}, "handoff": false})
}

func TestWebhookCortado(t *testing.T) {
	h := newHarness(t, "webhook")
	h.conn.queue = []Event{event("1", "5", "hola")}
	h.motor(func(w http.ResponseWriter, _ *http.Request) {
		time.Sleep(400 * time.Millisecond)
		respuesta(w, map[string]any{}, "Hola")
	})
	ctx, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
	defer cancel()
	req := httptest.NewRequest("POST", "/webhooks/b1", bytes.NewBufferString("{}")).WithContext(ctx)
	req.Header.Set("X-Secret", "s3cret")
	h.h.ServeHTTP(httptest.NewRecorder(), req)
	limite := time.Now().Add(2 * time.Second)
	for time.Now().Before(limite) && (h.guardados("in") == 0 || h.enviados() == 0) {
		time.Sleep(50 * time.Millisecond)
	}
	if in, out := h.guardados("in"), h.enviados(); in != 1 || out != 1 {
		t.Fatalf("webhook cortado: %d mensajes guardados y %d respuestas; se esperaba 1 y 1", in, out)
	}
}

func TestNulEnRespuestaHumana(t *testing.T) {
	h := newHarness(t, "polling")
	h.conversacion("c1", "b1", "waiting", "")
	code := h.do("POST", "/v1/conversations/c1/messages", owner, nil, map[string]string{"body": "hola\u0000x"}, nil)
	if sent, out := h.enviados(), h.guardados("out"); sent != out {
		t.Fatalf("respuesta %d: %d enviados y %d guardados", code, sent, out)
	}
}

func TestNulEntranteTrabaLaCola(t *testing.T) {
	h := newHarness(t, "polling")
	h.conn.queue = []Event{event("1", "5", "a\u0000b"), event("2", "6", "hola")}
	h.app.PollOnce(context.Background())
	h.app.PollOnce(context.Background())
	for _, s := range h.conn.sent {
		if s.To == "6" {
			return
		}
	}
	t.Fatalf("el segundo contacto no recibió respuesta; enviados: %+v", h.conn.sent)
}

func TestNulEnVariableRepiteLaRespuesta(t *testing.T) {
	h := newHarness(t, "polling")
	h.conn.queue = []Event{event("1", "5", "hola")}
	h.motor(func(w http.ResponseWriter, _ *http.Request) { respuesta(w, map[string]any{"x": "a\u0000b"}, "Hola") })
	for range 3 {
		h.app.PollOnce(context.Background())
	}
	if n := h.enviados(); n != 1 {
		t.Fatalf("el contacto recibió la misma respuesta %d veces", n)
	}
}

func TestPausarMientrasResponde(t *testing.T) {
	h := newHarness(t, "polling")
	h.conn.queue = []Event{event("1", "5", "hola")}
	h.motor(func(w http.ResponseWriter, _ *http.Request) {
		b := h.deps.bots["b1"]
		b.Active = false
		h.deps.bots["b1"] = b
		respuesta(w, map[string]any{}, "Hola")
	})
	h.app.PollOnce(context.Background())
	if n := h.enviados(); n != 0 {
		t.Fatalf("un bot ya pausado envió %d mensajes", n)
	}
}

func TestTokenInternoNoLlegaAlConector(t *testing.T) {
	h := newHarness(t, "webhook")
	var got string
	var body struct {
		Request struct {
			Headers map[string]string `json:"headers"`
		} `json:"request"`
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if svc.Decode(w, r, &body) {
			got = body.Request.Headers[svc.HeaderInternalToken]
			svc.JSON(w, 200, map[string]any{"events": []Event{}})
		}
	}))
	defer srv.Close()
	b := h.deps.bots["b1"]
	b.ConnectorURL = srv.URL
	h.deps.bots["b1"] = b
	h.do("POST", "/webhooks/b1", nil, map[string]string{svc.HeaderInternalToken: "internal"}, map[string]any{}, nil)
	if got != "" {
		t.Fatalf("el conector recibió el token interno: %q", got)
	}
}

// Cubre el aislamiento, que no tenía prueba.
func TestOtraOrganizacionNoTocaConversaciones(t *testing.T) {
	h := newHarness(t, "polling")
	h.conversacion("c1", "b1", "waiting", "")
	ajena := &svc.Identity{UserID: "u9", OrgID: "o2", Role: "owner"}
	h.deps.members = map[string]svc.Identity{"u9": *ajena}
	for _, c := range []struct {
		method, path string
		body         any
	}{
		{"POST", "/take-over", nil}, {"POST", "/hand-back", nil}, {"PUT", "/assignee", map[string]any{"assignee": nil}}, {"PUT", "/assignee", map[string]any{"assignee": "u9"}},
		{"POST", "/messages", map[string]string{"body": "hola"}}, {"DELETE", "", nil},
	} {
		if code := h.do(c.method, "/v1/conversations/c1"+c.path, ajena, nil, c.body, nil); code != 404 {
			t.Errorf("%s %s con otra organización: %d", c.method, c.path, code)
		}
	}
	if handled, assigned := h.estado("c1"); handled != "waiting" || assigned != nil {
		t.Errorf("la conversación cambió: %s %v", handled, assigned)
	}
}

// Meta admite avisos de hasta 3 MB.
func TestWebhookDeDosMegas(t *testing.T) {
	h := newHarness(t, "webhook")
	body := map[string]string{"relleno": strings.Repeat("a", 2<<20)}
	if code := h.do("POST", "/webhooks/b1", nil, map[string]string{"X-Secret": "s3cret"}, body, nil); code != 200 {
		t.Fatalf("webhook de 2 MB: %d", code)
	}
}

// Devolver al bot exige permiso de editar.
func TestDevolverPideEditar(t *testing.T) {
	h := newHarness(t, "polling")
	h.conversacion("c1", "b1", "agent", "u1")
	id := &svc.Identity{UserID: "u2", OrgID: "o1", Role: "r_x", Access: svc.Access{ConversationDefault: []string{"conversations.view", "conversations.create"}}}
	if code := h.do("POST", "/v1/conversations/c1/hand-back", id, nil, nil, nil); code != 403 {
		t.Fatalf("devolver sin editar: %d", code)
	}
}

// Un reintento que llega mientras se atiende el mismo mensaje no espera ni lo atiende dos veces.
func TestReintentoMientrasResponde(t *testing.T) {
	h := newHarness(t, "webhook")
	h.conn.queue = []Event{event("1", "5", "hola")}
	started, release := make(chan struct{}), make(chan struct{})
	h.motor(func(w http.ResponseWriter, _ *http.Request) {
		started <- struct{}{}
		<-release
		respuesta(w, map[string]any{}, "Hola")
	})
	post := func() int {
		return h.do("POST", "/webhooks/b1", nil, map[string]string{"X-Secret": "s3cret"}, map[string]any{}, nil)
	}
	first := make(chan int)
	go func() { first <- post() }()
	<-started
	if code := post(); code != 503 {
		t.Errorf("reintento a la vez: %d", code)
	}
	close(release)
	if code := <-first; code != 200 {
		t.Errorf("el primero: %d", code)
	}
	if code := post(); code != 200 || h.enviados() != 1 || h.guardados("in") != 1 {
		t.Errorf("reintento después: %d, %d enviados, %d guardados", code, h.enviados(), h.guardados("in"))
	}
}

// Soltar las asignaciones de una organización no toca las de otra.
func TestSoltarSoloEnSuOrganizacion(t *testing.T) {
	h := newHarness(t, "polling")
	h.conversacion("c1", "b1", "agent", "u1")
	if code := h.do("POST", "/internal/orgs/o2/assignments/release", owner, nil, svc.ReplyAccessOf(nil), nil); code != 200 {
		t.Fatalf("soltar: %d", code)
	}
	if handled, assigned := h.estado("c1"); handled != "agent" || assigned == nil {
		t.Fatalf("cambió una conversación de o1: %s %v", handled, assigned)
	}
}

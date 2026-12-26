package app

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Mont-AR/botear/pkg/svc"
)

// Casos de la revisión adversaria de todo el proyecto.

func (h *harness) demora(d time.Duration) {
	h.motor(func(w http.ResponseWriter, _ *http.Request) {
		time.Sleep(d)
		respuesta(w, map[string]any{}, "Hola")
	})
}

func TestUnMensajeQueFallaNoDejaMudosALosDemas(t *testing.T) {
	h := newHarness(t, "polling")
	h.motor(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		if strings.Contains(string(raw), `"input":"lento"`) {
			w.WriteHeader(http.StatusGatewayTimeout)
			return
		}
		respuesta(w, map[string]any{}, "Hola")
	})
	h.conn.queue = []Event{event("1", "a", "lento"), event("2", "b", "hola")}
	for range 5 {
		h.app.PollOnce(context.Background())
	}
	if n := h.enviados(); n == 0 {
		t.Error("el segundo contacto nunca recibió respuesta")
	}
}

func TestLaEsperaDelMotorNoTrabaLaBandeja(t *testing.T) {
	h := newHarness(t, "webhook")
	h.demora(2 * time.Second)
	bot, max := h.deps.bots["b1"], int(h.app.DB.Config().MaxConns)
	fin := make(chan error, max)
	for i := range max {
		go func() {
			fin <- h.app.Process(context.Background(), bot, event(fmt.Sprint("e", i), fmt.Sprint("c", i), "hola"))
		}()
	}
	time.Sleep(500 * time.Millisecond)
	start := time.Now()
	h.do("GET", "/v1/conversations", &svc.Identity{UserID: "z", OrgID: "otra", Role: "owner"}, nil, nil, nil)
	if took := time.Since(start); took > 500*time.Millisecond {
		t.Errorf("con %d contactos esperando, la bandeja de otra organización tardó %s", max, took)
	}
	for range max {
		<-fin
	}
}

func TestUnEstadoGrandeNoDejaMudoAlContacto(t *testing.T) {
	h := newHarness(t, "polling")
	h.motor(func(w http.ResponseWriter, r *http.Request) {
		// El mismo tope que engine/server.MaxBodyBytes.
		if _, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20)); err != nil {
			svc.Error(w, http.StatusRequestEntityTooLarge, "too_large", "The request is over 1 MB.")
			return
		}
		respuesta(w, map[string]any{"v": strings.Repeat("x", 1<<20-100)}, "Hola")
	})
	for i := range 3 {
		h.conn.queue = append(h.conn.queue, event(fmt.Sprint(i), "5", "hola"))
		h.app.PollOnce(context.Background())
	}
	if n := h.enviados(); n != 3 {
		t.Errorf("de 3 mensajes, se respondieron %d", n)
	}
}

func TestUnMotorLentoNoRepiteLasLlamadas(t *testing.T) {
	h := newHarness(t, "polling")
	var pasos atomic.Int32
	h.motor(func(w http.ResponseWriter, _ *http.Request) {
		pasos.Add(1)
		time.Sleep(400 * time.Millisecond)
		respuesta(w, map[string]any{}, "Hola")
	})
	h.app.Engine.HTTP = &http.Client{Timeout: 200 * time.Millisecond}
	h.conn.queue = []Event{event("1", "5", "hola")}
	for range 3 {
		h.app.PollOnce(context.Background())
	}
	if n := pasos.Load(); n != 1 {
		t.Errorf("un mensaje ejecutó el paso %d veces, con sus llamadas a APIs", n)
	}
}

func TestTomarLaConversacionFrenaAlBot(t *testing.T) {
	h := newHarness(t, "webhook")
	h.conversacion("c1", "b1", "bot", "")
	var contacto string
	if err := h.app.DB.QueryRow(context.Background(), `SELECT contact_id FROM conversations WHERE id = 'c1'`).Scan(&contacto); err != nil {
		t.Fatal(err)
	}
	h.demora(1500 * time.Millisecond)
	fin := make(chan error, 1)
	go func() { fin <- h.app.Process(context.Background(), h.deps.bots["b1"], event("2", contacto, "hola")) }()
	time.Sleep(300 * time.Millisecond)
	start := time.Now()
	if code := h.do("POST", "/v1/conversations/c1/take-over", owner, nil, nil, nil); code >= 300 {
		t.Fatalf("tomar: %d", code)
	}
	if took := time.Since(start); took > 500*time.Millisecond {
		t.Errorf("tomar la conversación tardó %s", took)
	}
	<-fin
	if n := h.enviados(); n != 0 {
		t.Errorf("el bot mandó %d mensajes después de que la tomaron", n)
	}
}

func TestUnBotLentoNoFrenaALosDemas(t *testing.T) {
	h := newHarness(t, "polling")
	h.demora(time.Second)
	otro := h.deps.bots["b1"]
	otro.ID, otro.OrgID = "b2", "o2"
	h.deps.bots["b2"] = otro
	h.deps.flows["o2/f1"] = true
	h.conn.queue = []Event{event("1", "5", "hola"), event("2", "6", "hola")}
	start := time.Now()
	h.app.PollOnce(context.Background())
	if took := time.Since(start); took > 3*time.Second {
		t.Errorf("2 bots con 2 mensajes y un motor de 1 s tardaron %s", took)
	}
}

func TestUnEnvioQueFallaUnRatoSeReintenta(t *testing.T) {
	h := newHarness(t, "polling")
	var envios atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/poll") {
			var in struct{ Cursor string }
			_ = json.NewDecoder(r.Body).Decode(&in)
			events := []Event{}
			if in.Cursor == "" {
				events = append(events, event("1", "5", "hola"))
			}
			svc.JSON(w, 200, map[string]any{"events": events, "cursor": "1"})
			return
		}
		if envios.Add(1) == 1 {
			svc.JSON(w, 429, map[string]any{"error": map[string]any{"code": "service_error", "message": "Too Many Requests", "retryable": true}})
			return
		}
		svc.JSON(w, 200, map[string]string{"externalId": "x"})
	}))
	defer srv.Close()
	b := h.deps.bots["b1"]
	b.ConnectorURL = srv.URL
	h.deps.bots["b1"] = b
	for range 3 {
		h.app.PollOnce(context.Background())
	}
	if n := envios.Load(); n < 2 {
		t.Errorf("hubo %d intento, y el contacto quedó sin la respuesta", n)
	}
}

func TestBorrarUnBotMientrasAtiendeNoDejaHuerfanos(t *testing.T) {
	h := newHarness(t, "webhook")
	h.demora(time.Second)
	fin := make(chan error, 1)
	go func() { fin <- h.app.Process(context.Background(), h.deps.bots["b1"], event("1", "5", "hola")) }()
	time.Sleep(300 * time.Millisecond)
	req := httptest.NewRequest("DELETE", "/internal/bots/b1", nil)
	req.Header.Set(svc.HeaderInternalToken, "internal")
	rec := httptest.NewRecorder()
	h.h.ServeHTTP(rec, req)
	if rec.Code >= 300 {
		t.Fatalf("borrar: %d", rec.Code)
	}
	h.deps.mu.Lock()
	delete(h.deps.bots, "b1")
	h.deps.mu.Unlock()
	<-fin
	if n := h.guardados("in"); n != 0 {
		t.Errorf("quedaron %d mensajes de un bot borrado", n)
	}
}

func TestPerderLaBaseDespuesDeEnviarNoRepiteLaRespuesta(t *testing.T) {
	h := newHarness(t, "polling")
	h.motor(func(w http.ResponseWriter, _ *http.Request) { respuesta(w, map[string]any{}, "Hola") })
	var corte sync.Once
	real := h.deps.bots["b1"].ConnectorURL
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		req, _ := http.NewRequest(r.Method, real+r.URL.Path, r.Body)
		req.Header = r.Header
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			return
		}
		defer res.Body.Close()
		if strings.HasSuffix(r.URL.Path, "/send") {
			// La conexión que tiene bloqueada la conversación se pierde cuando Telegram ya aceptó el mensaje.
			corte.Do(func() {
				if _, err := h.app.DB.Exec(context.Background(), `SELECT pg_terminate_backend(pid) FROM pg_locks
					WHERE relation = 'conversations'::regclass AND pid <> pg_backend_pid()`); err != nil {
					t.Error(err)
				}
			})
		}
		w.WriteHeader(res.StatusCode)
		_, _ = io.Copy(w, res.Body)
	}))
	defer proxy.Close()
	b := h.deps.bots["b1"]
	b.ConnectorURL = proxy.URL
	h.deps.bots["b1"] = b
	h.conn.queue = []Event{event("1", "5", "hola")}
	h.app.PollOnce(context.Background())
	h.app.PollOnce(context.Background())
	if n := h.enviados(); n != 1 {
		t.Errorf("el contacto recibió la misma respuesta %d veces", n)
	}
}

func TestLaBandejaLlegaALasConversacionesViejas(t *testing.T) {
	h := newHarness(t, "polling")
	h.conversacion("vieja", "b1", "waiting", "")
	if _, err := h.app.DB.Exec(context.Background(), `UPDATE conversations SET updated_at = now() - interval '1 day'`); err != nil {
		t.Fatal(err)
	}
	for i := range 200 {
		h.conversacion(fmt.Sprint("c", i), "b1", "bot", "")
	}
	var out json.RawMessage
	h.do("GET", "/v1/conversations", owner, nil, nil, &out)
	if !strings.Contains(string(out), `"id":"vieja"`) {
		t.Errorf("una conversación que espera a una persona no aparece, y la respuesta no dice que falta nada")
	}
}

// Botear se detuvo mientras el motor ejecutaba un paso: pudo llamar a una API, así que no se repite.
func TestUnPasoCortadoNoSeRepite(t *testing.T) {
	h := newHarness(t, "polling")
	h.conversacion("c1", "b1", "bot", "")
	if _, err := h.app.DB.Exec(context.Background(), `INSERT INTO messages (id, conversation_id, bot_id, direction, author_kind, body, external_id, pending_at, started_at)
		VALUES ('cortado', 'c1', 'b1', 'in', 'contact', 'pagar', '1', now(), now()),
			('en-espera', 'c1', 'b1', 'in', 'contact', 'hola', '2', now(), NULL)`); err != nil {
		t.Fatal(err)
	}
	var inputs []string
	h.motor(func(w http.ResponseWriter, r *http.Request) {
		var in struct{ Input string }
		_ = json.NewDecoder(r.Body).Decode(&in)
		inputs = append(inputs, in.Input)
		respuesta(w, map[string]any{}, "Hola")
	})
	for range 2 {
		h.app.PollOnce(context.Background())
	}
	if len(inputs) != 1 || inputs[0] != "hola" || h.enviados() != 1 {
		t.Errorf("pasos: %v, enviados: %d", inputs, h.enviados())
	}
}

func TestUnEnvioSinConfirmarFiguraComoFallido(t *testing.T) {
	h := newHarness(t, "polling")
	h.conversacion("c1", "b1", "bot", "")
	if _, err := h.app.DB.Exec(context.Background(), `INSERT INTO messages (id, conversation_id, bot_id, direction, author_kind, body, status, created_at)
		VALUES ('m1', 'c1', 'b1', 'out', 'bot', 'Hola', 'sending', now() - interval '1 hour')`); err != nil {
		t.Fatal(err)
	}
	h.app.PollOnce(context.Background())
	var status string
	if err := h.app.DB.QueryRow(context.Background(), `SELECT status FROM messages WHERE id = 'm1'`).Scan(&status); err != nil || status != "failed" || h.enviados() != 0 {
		t.Errorf("%s %v, enviados: %d", status, err, h.enviados())
	}
}

// Los mensajes seguidos de un contacto se responden en orden y de a uno.
func TestMensajesSeguidosEnOrden(t *testing.T) {
	h := newHarness(t, "webhook")
	h.motor(func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Input string
			State struct{ Variables map[string]any }
		}
		_ = json.NewDecoder(r.Body).Decode(&in)
		time.Sleep(20 * time.Millisecond)
		seen, _ := in.State.Variables["v"].(string)
		respuesta(w, map[string]any{"v": seen + in.Input}, seen+in.Input)
	})
	var wg sync.WaitGroup
	for i := range 5 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_ = h.app.Process(context.Background(), h.deps.bots["b1"], event(fmt.Sprint(i), "5", fmt.Sprint(i)))
		}()
		time.Sleep(5 * time.Millisecond)
	}
	wg.Wait()
	if last := h.conn.sent[len(h.conn.sent)-1].Text; len(h.conn.sent) != 5 || last != "01234" {
		t.Errorf("%d enviados, el último: %q", len(h.conn.sent), last)
	}
}

// Los ids largos de una API llegan enteros al paso siguiente.
func TestLasVariablesNoPierdenCifras(t *testing.T) {
	h := newHarness(t, "webhook")
	var last string
	h.motor(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		last = string(raw)
		_, _ = io.WriteString(w, `{"state":{"nodeId":"start","variables":{"id":1234567890123456789}},"replies":["Hola"],"options":[],"handoff":false}`)
	})
	for i := range 2 {
		_ = h.app.Process(context.Background(), h.deps.bots["b1"], event(fmt.Sprint(i), "5", "hola"))
	}
	if !strings.Contains(last, "1234567890123456789") {
		t.Errorf("el id cambió: %s", last)
	}
}

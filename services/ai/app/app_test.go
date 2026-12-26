package app

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Mont-AR/botear/pkg/svc"
	"github.com/Mont-AR/botear/pkg/svc/svctest"
	"github.com/Mont-AR/botear/services/ai/migrations"
)

const testKey = "000102030405060708090a0b0c0d0e0f101112131415161718191a1b1c1d1e1f"

var (
	owner = &svc.Identity{UserID: "u1", OrgID: "o1", Role: "owner"}
	agent = &svc.Identity{UserID: "u2", OrgID: "o1", Role: "r_agent", Access: svc.Access{Permissions: []string{"flows.view"}}}
	other = &svc.Identity{UserID: "u9", OrgID: "o2", Role: "owner"}
)

type harness struct {
	t     *testing.T
	app   *App
	inUse string
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	sealer, err := svc.NewSealer(testKey)
	if err != nil {
		t.Fatal(err)
	}
	h := &harness{t: t}
	h.app = &App{
		DB:       svctest.DB(t, migrations.FS),
		Sealer:   sealer,
		Outbound: svc.Outbound{AllowLocal: true, AllowLoopback: true},
		InUse:    func(context.Context, string, string) (string, error) { return h.inUse, nil },
	}
	return h
}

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

func (h *harness) create(input map[string]string) Connection {
	h.t.Helper()
	var c Connection
	code, body := h.do("POST", "/v1/ai-connections", owner, input, &c)
	if code != 201 {
		h.t.Fatalf("crear: %d %s", code, body)
	}
	return c
}

// fakeProviders imita Anthropic (/v1/messages) y las APIs tipo OpenAI (/chat/completions).
type fakeProviders struct {
	last map[string]any
	auth string
}

func (f *fakeProviders) server(t *testing.T) *httptest.Server {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.last = map[string]any{}
		_ = json.NewDecoder(r.Body).Decode(&f.last)
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == "GET" && r.URL.Path == "/v1/models" && r.Header.Get("anthropic-version") != "":
			f.auth = r.Header.Get("x-api-key")
			if f.auth != "sk-ant" {
				w.WriteHeader(401)
				return
			}
			// Dos páginas, como la Models API cuando hay más modelos que el límite.
			if r.URL.Query().Get("after_id") == "" {
				_, _ = w.Write([]byte(`{"data":[{"id":"claude-opus-5-5","display_name":"Claude Opus 5.5","max_tokens":128000,"capabilities":{"thinking":{"supported":true,"types":{"enabled":{"supported":false},"adaptive":{"supported":true}}},"effort":{"supported":true,"low":{"supported":true},"medium":{"supported":true},"high":{"supported":true},"xhigh":{"supported":true},"max":{"supported":true}}}}],"has_more":true,"last_id":"claude-opus-5-5"}`))
				return
			}
			_, _ = w.Write([]byte(`{"data":[{"id":"claude-haiku-4-5","display_name":"Claude Haiku 4.5","max_tokens":64000,"capabilities":{"thinking":{"supported":true,"types":{"enabled":{"supported":true},"adaptive":{"supported":false}}},"effort":{"supported":false,"low":{"supported":false}}}}],"has_more":false,"last_id":"claude-haiku-4-5"}`))
		case r.Method == "GET" && strings.HasSuffix(r.URL.Path, "/models"):
			f.auth = r.Header.Get("Authorization")
			_, _ = w.Write([]byte(`{"object":"list","data":[{"id":"gpt-5.5"},{"id":"text-embedding-3-small"},{"id":"gpt-4o"},{"id":"dall-e-3"}]}`))
		case strings.HasSuffix(r.URL.Path, "/v1/messages"):
			f.auth = r.Header.Get("x-api-key")
			if f.auth != "sk-ant" || r.Header.Get("anthropic-version") == "" {
				w.WriteHeader(401)
				_, _ = w.Write([]byte(`{"type":"error","error":{"type":"authentication_error","message":"invalid x-api-key"}}`))
				return
			}
			if f.last["model"] == "malo" {
				w.WriteHeader(400)
				_, _ = w.Write([]byte(`{"type":"error","error":{"type":"invalid_request_error","message":"thinking.type: disabled is not supported\nfor this model (key sk-ant)"}}`))
				return
			}
			if f.last["model"] == "cortada" {
				_, _ = w.Write([]byte(`{"content":[{"type":"text","text":"{\"start\": \"hola\", \"nod"}],"stop_reason":"max_tokens"}`))
				return
			}
			if f.last["model"] == "corto" {
				_, _ = w.Write([]byte(`{"content":[{"type":"thinking","thinking":""}],"stop_reason":"max_tokens"}`))
				return
			}
			if f.last["model"] == "rechaza" {
				_, _ = w.Write([]byte(`{"content":[],"stop_reason":"refusal"}`))
				return
			}
			_, _ = w.Write([]byte(`{"content":[{"type":"thinking","thinking":""},{"type":"text","text":"Connection OK."}],"stop_reason":"end_turn"}`))
		case strings.HasSuffix(r.URL.Path, "/chat/completions"):
			f.auth = r.Header.Get("Authorization")
			if f.last["model"] == "no-existe" {
				w.WriteHeader(404)
				return
			}
			if f.last["model"] == "lento" {
				select {
				case <-time.After(3 * time.Second):
				case <-r.Context().Done():
				}
			}
			_, _ = w.Write([]byte(`{"choices":[{"message":{"role":"assistant","content":"<think>pienso</think>Hola desde el modelo."}}]}`))
		default:
			w.WriteHeader(404)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestCrearListarYValidar(t *testing.T) {
	h := newHarness(t)
	c := h.create(map[string]string{"name": "Claude", "provider": "anthropic", "model": "claude-opus-5-5", "secret": "sk-ant-secreta"})
	if c.BaseURL != "https://api.anthropic.com" || !c.SecretSet {
		t.Fatalf("conexión: %+v", c)
	}
	_, body := h.do("GET", "/v1/ai-connections", agent, nil, nil)
	if strings.Contains(body, "sk-ant-secreta") || !strings.Contains(body, c.ID) {
		t.Fatalf("lista: %s", body)
	}
	// Sin ver flujos, la lista viene vacía.
	if code, body := h.do("GET", "/v1/ai-connections", &svc.Identity{UserID: "u3", OrgID: "o1", Role: "r_bots", Access: svc.Access{Permissions: []string{"bots.view"}}}, nil, nil); code != 200 || strings.Contains(body, c.ID) {
		t.Fatalf("sin ver flujos: %d %s", code, body)
	}
	if code, _ := h.do("GET", "/v1/ai-connections", other, nil, nil); code != 200 {
		t.Fatal("otra organización no puede listar")
	}
	_, body = h.do("GET", "/v1/ai-connections", other, nil, nil)
	if strings.Contains(body, c.ID) {
		t.Fatal("otra organización ve la conexión")
	}
	if code, _ := h.do("POST", "/v1/ai-connections", agent, map[string]string{"name": "x", "provider": "openai", "model": "m", "secret": "k"}, nil); code != 403 {
		t.Fatalf("un agente creó una conexión: %d", code)
	}
	casos := []map[string]string{
		{"name": "", "provider": "openai", "model": "m", "secret": "k"},
		{"name": "x", "provider": "otro", "model": "m", "secret": "k"},
		{"name": "x", "provider": "openai", "model": "", "secret": "k"},
		{"name": "x", "provider": "openai", "model": "con espacio", "secret": "k"},
		{"name": "x", "provider": "openai", "model": "m"},
		{"name": "x", "provider": "lmstudio", "model": "m"},
		{"name": "x", "provider": "openai", "model": "m", "secret": "k", "baseUrl": "http://169.254.169.254/v1"},
	}
	for _, in := range casos {
		if code, body := h.do("POST", "/v1/ai-connections", owner, in, nil); code != 400 {
			t.Errorf("%v: esperaba 400 y llegó %d %s", in, code, body)
		}
	}
	local := h.create(map[string]string{"name": "Local", "provider": "lmstudio", "model": "qwen", "baseUrl": "http://host.docker.internal:1234/v1/"})
	if local.SecretSet || local.BaseURL != "http://host.docker.internal:1234/v1" {
		t.Fatalf("LM Studio sin clave: %+v", local)
	}
}

func TestCambiarURLPideLaClave(t *testing.T) {
	h := newHarness(t)
	c := h.create(map[string]string{"name": "GPT", "provider": "openai", "model": "gpt", "secret": "k1"})
	in := map[string]string{"name": "GPT", "provider": "openai", "model": "gpt", "baseUrl": "https://otro.example.com/v1"}
	if code, _ := h.do("PUT", "/v1/ai-connections/"+c.ID, owner, in, nil); code != 400 {
		t.Fatalf("cambió la URL sin pedir la clave: %d", code)
	}
	in["baseUrl"] = ""
	in["model"] = "gpt-2"
	var back Connection
	if code, body := h.do("PUT", "/v1/ai-connections/"+c.ID, owner, in, &back); code != 200 || back.Model != "gpt-2" || !back.SecretSet {
		t.Fatalf("cambio sin clave nueva: %d %s", code, body)
	}
}

func TestBorrarConexionEnUso(t *testing.T) {
	h := newHarness(t)
	c := h.create(map[string]string{"name": "GPT", "provider": "openai", "model": "gpt", "secret": "k1"})
	h.inUse = "Ventas"
	if code, body := h.do("DELETE", "/v1/ai-connections/"+c.ID, owner, nil, nil); code != 409 || !strings.Contains(body, "Ventas") {
		t.Fatalf("borró una conexión en uso: %d %s", code, body)
	}
	h.inUse = ""
	if code, _ := h.do("DELETE", "/v1/ai-connections/"+c.ID, owner, nil, nil); code != 204 {
		t.Fatalf("no borró: %d", code)
	}
}

func TestProbarYResponder(t *testing.T) {
	h := newHarness(t)
	fake := &fakeProviders{}
	srv := fake.server(t)

	claude := h.create(map[string]string{"name": "Claude", "provider": "anthropic", "model": "claude-opus-5-5", "secret": "sk-ant", "baseUrl": srv.URL})
	var test struct{ Reply string }
	if code, body := h.do("POST", "/v1/ai-connections/"+claude.ID+"/test", owner, nil, &test); code != 200 || test.Reply != "Connection OK." {
		t.Fatalf("probar Claude: %d %s", code, body)
	}
	if code, _ := h.do("POST", "/v1/ai-connections/"+claude.ID+"/test", agent, nil, nil); code != 403 {
		t.Fatal("un agente probó la conexión")
	}

	var out struct{ Text string }
	req := map[string]any{"system": "Sos un bot.", "messages": []Message{{Role: "assistant", Content: "Hola"}, {Role: "user", Content: "¿Precio?"}}}
	if code, body := h.do("POST", "/internal/orgs/o1/ai-connections/"+claude.ID+"/complete", nil, req, &out); code != 200 || out.Text != "Connection OK." {
		t.Fatalf("completar Claude: %d %s", code, body)
	}
	msgs := fake.last["messages"].([]any)
	if fake.last["system"] != "Sos un bot." || msgs[0].(map[string]any)["role"] != "user" || fake.last["max_tokens"] != float64(ThinkingMinTokens) {
		t.Fatalf("pedido a Anthropic: %v", fake.last)
	}
	if code, _ := h.do("POST", "/internal/orgs/o2/ai-connections/"+claude.ID+"/complete", nil, req, nil); code != 404 {
		t.Fatal("otra organización usó la conexión")
	}

	gpt := h.create(map[string]string{"name": "GPT", "provider": "openai", "model": "gpt", "secret": "sk-oa", "baseUrl": srv.URL + "/v1"})
	if code, body := h.do("POST", "/internal/orgs/o1/ai-connections/"+gpt.ID+"/complete", nil, req, &out); code != 200 || out.Text != "Hola desde el modelo." {
		t.Fatalf("completar OpenAI: %d %s", code, body)
	}
	all := fake.last["messages"].([]any)
	if fake.auth != "Bearer sk-oa" || all[0].(map[string]any)["role"] != "system" || fake.last["max_completion_tokens"] == nil {
		t.Fatalf("pedido a OpenAI: %v %s", fake.last, fake.auth)
	}

	local := h.create(map[string]string{"name": "Local", "provider": "lmstudio", "model": "qwen", "baseUrl": srv.URL + "/v1"})
	if code, _ := h.do("POST", "/internal/orgs/o1/ai-connections/"+local.ID+"/complete", nil, req, &out); code != 200 || fake.auth != "" || fake.last["max_tokens"] == nil {
		t.Fatalf("LM Studio: %d %s %v", code, fake.auth, fake.last)
	}

	// Errores del proveedor: mensajes claros y nunca la clave.
	bad := h.create(map[string]string{"name": "Mala", "provider": "anthropic", "model": "claude-opus-5-5", "secret": "sk-mala", "baseUrl": srv.URL})
	code, body := h.do("POST", "/v1/ai-connections/"+bad.ID+"/test", owner, nil, nil)
	if code != svc.StatusUpstream || !strings.Contains(body, "rejected the API key") || strings.Contains(body, "sk-mala") {
		t.Fatalf("clave mala: %d %s", code, body)
	}
	refusal := h.create(map[string]string{"name": "R", "provider": "anthropic", "model": "rechaza", "secret": "sk-ant", "baseUrl": srv.URL})
	if code, body := h.do("POST", "/v1/ai-connections/"+refusal.ID+"/test", owner, nil, nil); code != svc.StatusUpstream || !strings.Contains(body, "declined") {
		t.Fatalf("rechazo: %d %s", code, body)
	}
	missing := h.create(map[string]string{"name": "N", "provider": "deepseek", "model": "no-existe", "secret": "k", "baseUrl": srv.URL})
	if code, body := h.do("POST", "/v1/ai-connections/"+missing.ID+"/test", owner, nil, nil); code != svc.StatusUpstream || !strings.Contains(body, "doesn't know this model") {
		t.Fatalf("modelo inexistente: %d %s", code, body)
	}
	if code, _ := h.do("POST", "/internal/orgs/o1/ai-connections/"+gpt.ID+"/complete", nil, map[string]any{"messages": []Message{{Role: "system", Content: "x"}}}, nil); code != 400 {
		t.Fatal("aceptó un rol desconocido")
	}

	// Quien llama elige cuánto esperar, y ese dato no llega al proveedor.
	slow := h.create(map[string]string{"name": "L", "provider": "openai", "model": "lento", "secret": "k", "baseUrl": srv.URL + "/v1"})
	waitReq := map[string]any{"messages": []Message{{Role: "user", Content: "hola"}}, "timeoutSeconds": 1}
	if code, body := h.do("POST", "/internal/orgs/o1/ai-connections/"+slow.ID+"/complete", nil, waitReq, nil); code != svc.StatusUpstream || !strings.Contains(body, "took too long") {
		t.Fatalf("modelo lento: %d %s", code, body)
	}
	if _, sent := fake.last["timeoutSeconds"]; sent {
		t.Fatal("el tiempo de espera llegó al proveedor")
	}
}

func TestNormalize(t *testing.T) {
	got := normalize([]Message{{Role: "assistant", Content: "a"}, {Role: "assistant", Content: "b"}, {Role: "user", Content: " "}, {Role: "user", Content: "c"}})
	if len(got) != 3 || got[0].Role != "user" || got[1].Content != "a\n\nb" || got[2].Content != "c" {
		t.Fatalf("%+v", got)
	}
	if stripThinking("<think>x</think>Hola<think>y") != "Hola" {
		t.Fatal("stripThinking")
	}
}

func TestOpcionesAvanzadas(t *testing.T) {
	h := newHarness(t)
	fake := &fakeProviders{}
	srv := fake.server(t)

	casos := []map[string]any{
		{"name": "x", "provider": "openai", "model": "gpt-5.5", "secret": "k", "thinking": "off"},
		{"name": "x", "provider": "anthropic", "model": "claude-opus-5-5", "secret": "k", "thinking": "off"},
		{"name": "x", "provider": "anthropic", "model": "claude-opus-5", "secret": "k", "thinking": "off", "effort": "max"},
		{"name": "x", "provider": "anthropic", "model": "claude-opus-5", "secret": "k", "thinking": "siempre"},
		{"name": "x", "provider": "anthropic", "model": "claude-opus-5", "secret": "k", "maxTokens": 100},
		{"name": "x", "provider": "anthropic", "model": "claude-opus-5", "secret": "k", "maxTokens": 32000},
		{"name": "x", "provider": "anthropic", "model": "claude-haiku-4-5", "secret": "k", "thinking": "enabled", "maxTokens": 1000},
		{"name": "x", "provider": "openai", "model": "gpt-5.5", "secret": "k", "effort": "xhigh"},
		{"name": "x", "provider": "openai", "model": "gpt-4o", "secret": "k", "effort": "low"},
		{"name": "x", "provider": "deepseek", "model": "deepseek-chat", "secret": "k", "effort": "low"},
	}
	for _, in := range casos {
		if code, body := h.do("POST", "/v1/ai-connections", owner, in, nil); code != 400 {
			t.Errorf("%v: esperaba 400 y llegó %d %s", in, code, body)
		}
	}

	req := map[string]any{"messages": []Message{{Role: "user", Content: "hola"}}, "maxTokens": 1000}
	complete := func(c Connection) (int, string) {
		t.Helper()
		return h.do("POST", "/internal/orgs/o1/ai-connections/"+c.ID+"/complete", nil, req, nil)
	}
	create := func(in map[string]any) Connection {
		t.Helper()
		var c Connection
		if code, body := h.do("POST", "/v1/ai-connections", owner, in, &c); code != 201 {
			t.Fatalf("crear %v: %d %s", in, code, body)
		}
		return c
	}

	// Claude con pensamiento adaptativo, esfuerzo y máximo propio: el máximo de la conexión manda.
	c := create(map[string]any{"name": "C", "provider": "anthropic", "model": "claude-opus-5", "secret": "sk-ant", "baseUrl": srv.URL, "thinking": "adaptive", "effort": "high", "maxTokens": 3000})
	if c.MaxTokens != 3000 || c.Thinking != "adaptive" || c.Effort != "high" {
		t.Fatalf("opciones guardadas: %+v", c)
	}
	if code, body := complete(c); code != 200 {
		t.Fatalf("completar: %d %s", code, body)
	}
	if fake.last["max_tokens"] != float64(3000) || fake.last["thinking"].(map[string]any)["type"] != "adaptive" ||
		fake.last["output_config"].(map[string]any)["effort"] != "high" {
		t.Fatalf("pedido con opciones: %v", fake.last)
	}

	// Pensar con presupuesto fijo y sin máximo propio: al menos ThinkingMinTokens, la mitad para pensar.
	in := map[string]any{"name": "H", "provider": "anthropic", "model": "claude-haiku-4-5", "secret": "sk-ant", "baseUrl": srv.URL, "thinking": "enabled"}
	c = create(in)
	if code, body := complete(c); code != 200 {
		t.Fatalf("completar: %d %s", code, body)
	}
	thinking := fake.last["thinking"].(map[string]any)
	if fake.last["max_tokens"] != float64(ThinkingMinTokens) || thinking["budget_tokens"] != float64(ThinkingMinTokens/2) {
		t.Fatalf("presupuesto de pensamiento: %v", fake.last)
	}
	if _, sent := fake.last["output_config"]; sent {
		t.Fatal("mandó esfuerzo sin que la conexión lo pida")
	}

	// Sin pensar: Sonnet 5.5 usa between_tools, el resto disabled.
	for model, want := range map[string]string{"claude-sonnet-5-5": "between_tools", "claude-opus-5": "disabled"} {
		c = create(map[string]any{"name": model, "provider": "anthropic", "model": model, "secret": "sk-ant", "baseUrl": srv.URL, "thinking": "off"})
		if code, body := complete(c); code != 200 || fake.last["thinking"].(map[string]any)["type"] != want {
			t.Fatalf("%s sin pensar: %d %s %v", model, code, body, fake.last)
		}
	}

	// Claude sin pensar respeta lo que pide quien llama; con su pensamiento por defecto, al menos ThinkingMinTokens.
	c = create(map[string]any{"name": "Sin", "provider": "anthropic", "model": "claude-opus-5", "secret": "sk-ant", "baseUrl": srv.URL, "thinking": "off"})
	if code, _ := complete(c); code != 200 || fake.last["max_tokens"] != float64(1000) {
		t.Fatalf("sin pensar: %v", fake.last)
	}
	c = create(map[string]any{"name": "Def", "provider": "anthropic", "model": "claude-opus-5-5", "secret": "sk-ant", "baseUrl": srv.URL})
	if code, _ := complete(c); code != 200 || fake.last["max_tokens"] != float64(ThinkingMinTokens) {
		t.Fatalf("pensamiento por defecto: %v", fake.last)
	}
	// Un modelo que no piensa por defecto conserva el largo que pide quien llama.
	c = create(map[string]any{"name": "Viejo", "provider": "anthropic", "model": "claude-opus-4-8", "secret": "sk-ant", "baseUrl": srv.URL})
	if code, _ := complete(c); code != 200 || fake.last["max_tokens"] != float64(1000) {
		t.Fatalf("modelo que no piensa: %v", fake.last)
	}

	// Un modelo de Claude que no se conoce se trata como uno que piensa.
	c = create(map[string]any{"name": "Nuevo", "provider": "anthropic", "model": "claude-sonnet-6", "secret": "sk-ant", "baseUrl": srv.URL})
	if code, _ := complete(c); code != 200 || fake.last["max_tokens"] != float64(ThinkingMinTokens) {
		t.Fatalf("modelo nuevo: %v", fake.last)
	}
	// El máximo que fija la persona se respeta también cuando se pide la respuesta entera.
	c2 := create(map[string]any{"name": "Chico", "provider": "anthropic", "model": "claude-opus-4-8", "secret": "sk-ant", "baseUrl": srv.URL, "maxTokens": 1000})
	big := map[string]any{"messages": []Message{{Role: "user", Content: "hola"}}, "maxTokens": 8000, "whole": true}
	if code, body := h.do("POST", "/internal/orgs/o1/ai-connections/"+c2.ID+"/complete", nil, big, nil); code != 200 || fake.last["max_tokens"] != float64(1000) {
		t.Fatalf("respuesta entera con tope: %d %s %v", code, body, fake.last)
	}

	// Con el prefijo de una pasarela, la familia se reconoce igual.
	c = create(map[string]any{"name": "Pasarela", "provider": "anthropic", "model": "us.anthropic.claude-sonnet-4-6", "secret": "sk-ant", "baseUrl": srv.URL})
	if code, _ := complete(c); code != 200 || fake.last["max_tokens"] != float64(1000) {
		t.Fatalf("pasarela con un modelo que no piensa: %v", fake.last)
	}
	if cleanOptions("anthropic", "us.anthropic.claude-opus-5-5", 0, "off", "") == "" {
		t.Fatal("Opus 5.5 detrás de una pasarela tampoco se puede apagar")
	}
	if cleanOptions("anthropic", "anthropic/claude-opus-5.5", 0, "off", "") == "" || cleanOptions("openai", "openai/o3", 0, "", "high") != "" {
		t.Fatal("nombres de pasarela con punto o con el proveedor adelante")
	}
	if thinksByDefault("anthropic.claude-v2:1") {
		t.Fatal("Claude 2 en Bedrock no piensa")
	}
	if offThinkingType("anthropic/claude-sonnet-5.5") != "between_tools" {
		t.Fatal("Sonnet 5.5 detrás de una pasarela se apaga con between_tools")
	}
	// deepseek-reasoner piensa siempre; deepseek-chat no.
	c = create(map[string]any{"name": "R", "provider": "deepseek", "model": "deepseek-reasoner", "secret": "sk-ds", "baseUrl": srv.URL + "/v1"})
	if code, body := complete(c); code != 200 || fake.last["max_tokens"] != float64(ThinkingMinTokens) {
		t.Fatalf("deepseek-reasoner: %d %s %v", code, body, fake.last)
	}

	// OpenAI: el esfuerzo va como reasoning_effort.
	c = create(map[string]any{"name": "G", "provider": "openai", "model": "gpt-5.5", "secret": "sk-oa", "baseUrl": srv.URL + "/v1", "effort": "low"})
	if code, body := complete(c); code != 200 || fake.last["reasoning_effort"] != "low" || fake.last["max_completion_tokens"] != float64(ThinkingMinTokens) {
		t.Fatalf("OpenAI con esfuerzo: %d %s %v", code, body, fake.last)
	}

	// Una conexión guardada antes de la regla, con esfuerzo en un modelo que no razona, no lo manda.
	c = create(map[string]any{"name": "Vieja", "provider": "openai", "model": "gpt-4o", "secret": "sk-oa", "baseUrl": srv.URL + "/v1"})
	if _, err := h.app.DB.Exec(context.Background(), `UPDATE ai_connections SET effort = 'low' WHERE id = $1`, c.ID); err != nil {
		t.Fatal(err)
	}
	if code, body := complete(c); code != 200 || fake.last["reasoning_effort"] != nil || fake.last["max_completion_tokens"] != float64(1000) {
		t.Fatalf("esfuerzo viejo: %d %s %v", code, body, fake.last)
	}

	// Si el proveedor rechaza una opción, se ve su motivo en una línea y sin la clave.
	c = create(map[string]any{"name": "M", "provider": "anthropic", "model": "malo", "secret": "sk-ant", "baseUrl": srv.URL})
	code, body := complete(c)
	if code != svc.StatusUpstream || !strings.Contains(body, "rejected the request: thinking.type: disabled is not supported for this model") || strings.Contains(body, "sk-ant") {
		t.Fatalf("motivo del rechazo: %d %s", code, body)
	}

	// Una respuesta cortada por el máximo de tokens se usa igual, salvo que se pida entera.
	c = create(map[string]any{"name": "Cortada", "provider": "anthropic", "model": "cortada", "secret": "sk-ant", "baseUrl": srv.URL})
	if code, body := complete(c); code != 200 || !strings.Contains(body, "hola") || !strings.Contains(body, `"cut":true`) {
		t.Fatalf("respuesta cortada: %d %s", code, body)
	}
	whole := map[string]any{"messages": []Message{{Role: "user", Content: "hola"}}, "maxTokens": 1000, "whole": true}
	if code, body := h.do("POST", "/internal/orgs/o1/ai-connections/"+c.ID+"/complete", nil, whole, nil); code != svc.StatusUpstream || !strings.Contains(body, "before finishing") {
		t.Fatalf("respuesta cortada pedida entera: %d %s", code, body)
	}

	// Si piensa hasta gastar todos los tokens, el mensaje dice qué hacer.
	c = create(map[string]any{"name": "K", "provider": "anthropic", "model": "corto", "secret": "sk-ant", "baseUrl": srv.URL})
	if code, body := complete(c); code != svc.StatusUpstream || !strings.Contains(body, "used all its tokens") {
		t.Fatalf("sin tokens: %d %s", code, body)
	}
}

func TestListarModelos(t *testing.T) {
	h := newHarness(t)
	fake := &fakeProviders{}
	srv := fake.server(t)

	var claude struct{ Models []Model }
	in := map[string]string{"provider": "anthropic", "baseUrl": srv.URL, "secret": "sk-ant"}
	if code, body := h.do("POST", "/v1/ai-connections/models", owner, in, &claude); code != 200 || len(claude.Models) != 2 {
		t.Fatalf("modelos de Claude: %d %s", code, body)
	}
	opus, haiku := claude.Models[0], claude.Models[1]
	if opus.Name != "Claude Opus 5.5" || opus.MaxTokens != 128000 || strings.Join(opus.Thinking, ",") != "adaptive" || len(opus.Efforts) != 5 {
		t.Fatalf("Opus 5.5 (siempre piensa): %+v", opus)
	}
	if strings.Join(haiku.Thinking, ",") != "enabled,off" || len(haiku.Efforts) != 0 {
		t.Fatalf("Haiku 4.5: %+v", haiku)
	}
	if code, _ := h.do("POST", "/v1/ai-connections/models", agent, in, nil); code != 403 {
		t.Fatal("un agente listó modelos")
	}
	if code, body := h.do("POST", "/v1/ai-connections/models", owner, map[string]string{"provider": "anthropic", "baseUrl": srv.URL, "secret": "otra"}, nil); code != svc.StatusUpstream || !strings.Contains(body, "rejected the API key") {
		t.Fatalf("clave mala: %d %s", code, body)
	}

	// Al editar, sin escribir la clave se usa la guardada, pero solo con la misma URL.
	c := h.create(map[string]string{"name": "C", "provider": "anthropic", "model": "claude-opus-5-5", "secret": "sk-ant", "baseUrl": srv.URL})
	if code, body := h.do("POST", "/v1/ai-connections/models", owner, map[string]string{"id": c.ID, "provider": "anthropic", "baseUrl": srv.URL}, nil); code != 200 {
		t.Fatalf("con la clave guardada: %d %s", code, body)
	}
	if code, _ := h.do("POST", "/v1/ai-connections/models", owner, map[string]string{"id": c.ID, "provider": "anthropic", "baseUrl": "https://otro.example.com"}, nil); code != 400 {
		t.Fatal("mandó la clave guardada a otra URL")
	}
	if code, _ := h.do("POST", "/v1/ai-connections/models", other, map[string]string{"id": c.ID, "provider": "anthropic", "baseUrl": srv.URL}, nil); code != 404 {
		t.Fatal("otra organización usó la clave de la conexión")
	}

	// Tipo OpenAI: la lista entera, ordenada; el esfuerzo en los que razonan.
	var gpt struct{ Models []Model }
	if code, body := h.do("POST", "/v1/ai-connections/models", owner, map[string]string{"provider": "openai", "baseUrl": srv.URL + "/v1", "secret": "sk-oa"}, &gpt); code != 200 || len(gpt.Models) != 4 || len(gpt.Models[2].Efforts) != 3 {
		t.Fatalf("modelos de OpenAI: %d %s", code, body)
	}
	if !reasons("gpt-5.5") || reasons("gpt-5-chat-latest") || reasons("o1-mini") || !reasons("o3") {
		t.Fatal("modelos de OpenAI que razonan")
	}
	if gpt.Models[1].ID != "gpt-4o" || len(gpt.Models[1].Efforts) != 0 || gpt.Models[2].ID != "gpt-5.5" || len(gpt.Models[2].Efforts) != 3 || fake.auth != "Bearer sk-oa" {
		t.Fatalf("modelos de OpenAI: %+v", gpt.Models)
	}
	// LM Studio no pide clave.
	if code, body := h.do("POST", "/v1/ai-connections/models", owner, map[string]string{"provider": "lmstudio", "baseUrl": srv.URL + "/v1"}, nil); code != 200 || fake.auth != "" {
		t.Fatalf("LM Studio: %d %s", code, body)
	}
	if code, _ := h.do("POST", "/v1/ai-connections/models", owner, map[string]string{"provider": "openai", "baseUrl": "http://169.254.169.254/v1", "secret": "k"}, nil); code != 400 {
		t.Fatal("listó modelos en una dirección bloqueada")
	}
}

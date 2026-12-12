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
	agent = &svc.Identity{UserID: "u2", OrgID: "o1", Role: "agent"}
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
		req.Header.Set(svc.HeaderUser, id.UserID)
		req.Header.Set(svc.HeaderOrg, id.OrgID)
		req.Header.Set(svc.HeaderRole, id.Role)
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
		case strings.HasSuffix(r.URL.Path, "/v1/messages"):
			f.auth = r.Header.Get("x-api-key")
			if f.auth != "sk-ant" || r.Header.Get("anthropic-version") == "" {
				w.WriteHeader(401)
				_, _ = w.Write([]byte(`{"type":"error","error":{"type":"authentication_error","message":"invalid x-api-key"}}`))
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
	if fake.last["system"] != "Sos un bot." || msgs[0].(map[string]any)["role"] != "user" || fake.last["max_tokens"] != float64(DefaultMaxTokens) {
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
	if code != 502 || !strings.Contains(body, "rejected the API key") || strings.Contains(body, "sk-mala") {
		t.Fatalf("clave mala: %d %s", code, body)
	}
	refusal := h.create(map[string]string{"name": "R", "provider": "anthropic", "model": "rechaza", "secret": "sk-ant", "baseUrl": srv.URL})
	if code, body := h.do("POST", "/v1/ai-connections/"+refusal.ID+"/test", owner, nil, nil); code != 502 || !strings.Contains(body, "declined") {
		t.Fatalf("rechazo: %d %s", code, body)
	}
	missing := h.create(map[string]string{"name": "N", "provider": "deepseek", "model": "no-existe", "secret": "k", "baseUrl": srv.URL})
	if code, body := h.do("POST", "/v1/ai-connections/"+missing.ID+"/test", owner, nil, nil); code != 502 || !strings.Contains(body, "doesn't know this model") {
		t.Fatalf("modelo inexistente: %d %s", code, body)
	}
	if code, _ := h.do("POST", "/internal/orgs/o1/ai-connections/"+gpt.ID+"/complete", nil, map[string]any{"messages": []Message{{Role: "system", Content: "x"}}}, nil); code != 400 {
		t.Fatal("aceptó un rol desconocido")
	}

	// Quien llama elige cuánto esperar, y ese dato no llega al proveedor.
	slow := h.create(map[string]string{"name": "L", "provider": "openai", "model": "lento", "secret": "k", "baseUrl": srv.URL + "/v1"})
	waitReq := map[string]any{"messages": []Message{{Role: "user", Content: "hola"}}, "timeoutSeconds": 1}
	if code, body := h.do("POST", "/internal/orgs/o1/ai-connections/"+slow.ID+"/complete", nil, waitReq, nil); code != 502 || !strings.Contains(body, "took too long") {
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

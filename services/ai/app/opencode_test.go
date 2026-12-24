package app

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

const openCodeList = `{"data":[
	{"id":"glm-5.3","name":"GLM 5.3","type":"chat","api":{"chat-completions":{}},"limit":{"output":131072},"capabilities":{"tools":{"supported":true}},"cost":{"text":{"input":{"price":0.56},"output":{"price":1.76}}}},
	{"id":"qwen3.8-flash","name":"Qwen3.8 Flash","type":"chat","api":{"messages":{}},"cost":{"text":{"input":{"price":0.15},"output":{"price":0.47}}}},
	{"id":"big-pickle","type":"chat","api":{"chat-completions":{}},"cost":{"text":{"input":{"price":0},"output":{"price":0}}}},
	{"id":"gpt-6-sol","type":"chat","api":{"responses":{}}},
	{"id":"gemini-4-argon","type":"chat","api":{"generate-content":{},"interactions":{}}},
	{"id":"sin-herramientas","type":"chat","api":{"chat-completions":{}},"capabilities":{"tools":{"supported":false}}},
	{"id":"bge-m3","type":"embedding","api":{"embeddings":{}}}]}`

type openCodeFake struct {
	calls    []string
	body     map[string]any
	noList   bool
	toolTurn bool
}

func (f *openCodeFake) server(t *testing.T) string {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth := r.Header.Get("Authorization")
		f.calls = append(f.calls, strings.TrimSpace(r.Method+" "+r.URL.Path+" "+auth))
		w.Header().Set("Content-Type", "application/json")
		if auth != "" && auth != "Bearer sk" || r.Header.Get("x-api-key") != "" {
			w.WriteHeader(401)
			_, _ = w.Write([]byte(`{"error":{"message":"Invalid credential"}}`))
			return
		}
		f.body = nil
		_ = json.NewDecoder(r.Body).Decode(&f.body)
		switch r.URL.Path {
		case "/inference/v1/models":
			if f.noList {
				w.WriteHeader(500)
				return
			}
			_, _ = w.Write([]byte(openCodeList))
		case "/inference/openai/v1/chat/completions":
			if f.toolTurn {
				_, _ = w.Write([]byte(`{"choices":[{"message":{"content":null,"reasoning_content":"pienso","tool_calls":[{"id":"c1","function":{"name":"list_flows","arguments":"{}"}}]},"finish_reason":"tool_calls"}]}`))
				return
			}
			_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"por chat"},"finish_reason":"stop"}]}`))
		case "/inference/anthropic/v1/messages":
			_, _ = w.Write([]byte(`{"content":[{"type":"text","text":"por messages"}],"stop_reason":"end_turn"}`))
		default:
			w.WriteHeader(404)
		}
	}))
	t.Cleanup(srv.Close)
	return srv.URL
}

func TestOpenCodeListaLoQueBotearPuedeUsar(t *testing.T) {
	h := newHarness(t)
	f := &openCodeFake{}
	url := f.server(t)
	var out struct{ Models []Model }
	// También con la dirección anterior del servicio.
	for _, base := range []string{url + "/inference", url + "/zen/v1/"} {
		code, body := h.do("POST", "/v1/ai-connections/models", owner, map[string]string{"provider": "opencode", "baseUrl": base, "secret": "sk"}, &out)
		if code != 200 || ids(out.Models) != "glm-5.3,qwen3.8-flash" || out.Models[0].Name != "GLM 5.3" || out.Models[0].MaxTokens != 131072 {
			t.Fatalf("%s: %d %s", base, code, body)
		}
	}
	code, body := h.do("POST", "/v1/ai-connections/models", owner, map[string]string{"provider": "opencode", "baseUrl": url + "/inference", "secret": "mala"}, nil)
	if code != 502 || !strings.Contains(body, "rejected the API key") {
		t.Fatalf("clave mala: %d %s", code, body)
	}
}

func TestOpenCodeUsaLaAPIDeCadaModelo(t *testing.T) {
	h := newHarness(t)
	f := &openCodeFake{}
	base := f.server(t) + "/inference"
	for _, c := range []struct {
		model, want string
		code        int
	}{
		{"glm-5.3", "por chat", 200},
		{"qwen3.8-flash", "por messages", 200},
		{"modelo-nuevo", "por chat", 200},
		{"gpt-6-sol", "can't use this OpenCode model", 502},
		{"big-pickle", "free models only work", 502},
	} {
		conn := h.create(map[string]string{"name": c.model, "provider": "opencode", "model": c.model, "baseUrl": base, "secret": "sk"})
		if code, body := h.do("POST", "/v1/ai-connections/"+conn.ID+"/test", owner, nil, nil); code != c.code || !strings.Contains(body, c.want) {
			t.Errorf("%s: %d %s", c.model, code, body)
		}
	}
	// El catálogo se pide una sola vez y sin la clave.
	if n := strings.Count(strings.Join(f.calls, "\n"), "/v1/models"); n != 1 || f.calls[0] != "GET /inference/v1/models" {
		t.Fatalf("pedidos: %v", f.calls)
	}
}

func TestOpenCodeSinCatalogoDecidePorElNombre(t *testing.T) {
	h := newHarness(t)
	f := &openCodeFake{noList: true}
	base := f.server(t) + "/inference"
	for model, want := range map[string]string{"claude-haiku-5-5": "por messages", "glm-5.3": "por chat"} {
		conn := h.create(map[string]string{"name": model, "provider": "opencode", "model": model, "baseUrl": base, "secret": "sk"})
		if code, body := h.do("POST", "/v1/ai-connections/"+conn.ID+"/test", owner, nil, nil); code != 200 || !strings.Contains(body, want) {
			t.Errorf("%s: %d %s", model, code, body)
		}
	}
}

func TestOpenCodeRecibeSuRazonamiento(t *testing.T) {
	h := newHarness(t)
	f := &openCodeFake{toolTurn: true}
	conn := h.create(map[string]string{"name": "GLM", "provider": "opencode", "model": "glm-5.3", "baseUrl": f.server(t) + "/inference", "secret": "sk"})
	user := map[string]any{"role": "user", "content": "Hola"}
	var out ChatAnswer
	if code, body := h.do("POST", "/v1/ai-connections/"+conn.ID+"/chat", owner, map[string]any{"messages": []any{user}, "tools": chatTools}, &out); code != 200 || len(out.ToolCalls) != 1 {
		t.Fatalf("%d %s", code, body)
	}
	p, _ := FindProvider("opencode")
	history := []ChatMessage{{Role: "assistant", ToolCalls: out.ToolCalls, Raw: out.Raw}}
	if got := openAIMessages(p, "glm-5.3", "", history)[0]["reasoning_content"]; got != "pienso" {
		t.Errorf("razonamiento: %v", got)
	}
	if _, ok := openAIMessages(p, "kimi-k3", "", history)[0]["reasoning_content"]; ok {
		t.Error("volvió a otro modelo")
	}
}

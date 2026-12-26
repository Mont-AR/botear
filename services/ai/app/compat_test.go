package app

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Mont-AR/botear/pkg/svc"
)

func ids(models []Model) string {
	out := make([]string, len(models))
	for i, m := range models {
		out[i] = m.ID
	}
	return strings.Join(out, ",")
}

// La lista llega entera: quien elige es la persona.
func TestModelosDeGeminiGroqYOpenRouter(t *testing.T) {
	cases := []struct{ provider, raw, want string }{
		{"gemini", `{"data":[{"id":"models/gemini-3-flash"},{"id":"models/gemini-embedding-001"},{"id":"models/veo-3"},{"id":"models/gemini-3-flash-live"},{"id":"models/imagen-4"}]}`, "gemini-3-flash,gemini-3-flash-live,gemini-embedding-001,imagen-4,veo-3"},
		{"groq", `{"data":[{"id":"openai/gpt-oss-120b"},{"id":"whisper-large-v3"},{"id":"meta-llama/llama-guard-4-12b"},{"id":"canopylabs/orpheus-v1-english"}]}`, "canopylabs/orpheus-v1-english,meta-llama/llama-guard-4-12b,openai/gpt-oss-120b,whisper-large-v3"},
		{"openrouter", `{"data":[
			{"id":"z/chat","name":"Z: Chat","endpoints":["/api/v1/chat/completions"],"supported_parameters":["tools"]},
			{"id":"z/chat:batch","endpoints":["/api/v1/batches"],"supported_parameters":["tools"]},
			{"id":"z/sin-herramientas","endpoints":["/api/v1/chat/completions"],"supported_parameters":["max_tokens"]},
			{"id":"a/sin-datos"}]}`, "a/sin-datos,z/chat,z/chat:batch,z/sin-herramientas"},
	}
	for _, c := range cases {
		models, err := openAIModels(c.provider, []byte(c.raw))
		if err != nil || ids(models) != c.want {
			t.Errorf("%s: %v %s", c.provider, err, ids(models))
		}
		if c.provider == "openrouter" && len(models) == 4 && models[1].Name != "Z: Chat" {
			t.Errorf("nombre: %+v", models[1])
		}
	}
}

// Gemini contesta 400 con el error dentro de una lista, también cuando la clave es mala.
func TestErroresDeGemini(t *testing.T) {
	bad := []byte(`[{"error":{"code":400,"message":"Please pass a valid API key","status":"INVALID_ARGUMENT"}}]`)
	if got := statusMessage(400, bad, "k"); got != "The provider rejected the API key." {
		t.Errorf("clave mala: %s", got)
	}
	other := []byte(`[{"error":{"code":400,"message":"Unknown field (secreta)"}}]`)
	if got := statusMessage(400, other, "secreta"); !strings.Contains(got, "Unknown field") || strings.Contains(got, "secreta") {
		t.Errorf("otro error: %s", got)
	}
	if got := statusMessage(400, []byte(`[]`), "k"); !strings.Contains(got, "Check the model name") {
		t.Errorf("lista vacía: %s", got)
	}
}

func TestClaveMalaAlListarGemini(t *testing.T) {
	h := newHarness(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(400)
		_, _ = w.Write([]byte(`{"error":{"code":400,"message":"API key not valid. Please pass a valid API key."}}`))
	}))
	t.Cleanup(srv.Close)
	code, body := h.do("POST", "/v1/ai-connections/models", owner, map[string]string{"provider": "gemini", "baseUrl": srv.URL, "secret": "mala"}, nil)
	if code != svc.StatusUpstream || !strings.Contains(body, "rejected the API key") {
		t.Fatalf("%d %s", code, body)
	}
}

// chatTurns pide una herramienta y manda el resultado. Devuelve los dos pedidos que vio el proveedor.
func chatTurns(t *testing.T, provider, first string) (map[string]any, map[string]any) {
	t.Helper()
	h := newHarness(t)
	f := &chatProvider{answer: first}
	c := h.create(map[string]string{"name": provider, "provider": provider, "model": "m", "baseUrl": f.server(t).URL, "secret": "sk"})
	path := "/v1/ai-connections/" + c.ID + "/chat"
	user := map[string]any{"role": "user", "content": "Hola"}
	var out ChatAnswer
	if code, body := h.do("POST", path, owner, map[string]any{"messages": []any{user}, "tools": chatTools}, &out); code != 200 || len(out.ToolCalls) == 0 {
		t.Fatalf("%s: %d %s", provider, code, body)
	}
	request := f.last
	f.answer = `{"choices":[{"message":{"content":"Listo"},"finish_reason":"stop"}]}`
	messages := []any{user, map[string]any{"role": "assistant", "content": out.Text, "toolCalls": out.ToolCalls, "raw": out.Raw}}
	for _, call := range out.ToolCalls {
		messages = append(messages, map[string]any{"role": "tool", "toolCallId": call.ID, "content": "[]"})
	}
	if code, body := h.do("POST", path, owner, map[string]any{"messages": messages, "tools": chatTools}, &out); code != 200 || out.Text != "Listo" {
		t.Fatalf("%s, segundo turno: %d %s", provider, code, body)
	}
	return request, f.last["messages"].([]any)[1].(map[string]any)
}

func TestGeminiRecibeSusFirmas(t *testing.T) {
	// El segundo id no sirve y se cambia por uno propio: su firma tiene que seguirlo.
	_, turn := chatTurns(t, "gemini", `{"choices":[{"message":{"extra_content":{"google":{"thought_signature":"mensaje"}},"tool_calls":[
		{"id":"call-1","extra_content":{"google":{"thought_signature":"uno"}},"function":{"name":"list_flows","arguments":"{}"}},
		{"id":"","extra_content":{"google":{"thought_signature":"dos"}},"function":{"name":"list_flows","arguments":"{}"}},
		{"id":"call-3","function":{"name":"list_flows","arguments":"{}"}}]},"finish_reason":"tool_calls"}]}`)
	signature := func(v any) string {
		extra, _ := v.(map[string]any)["extra_content"].(map[string]any)
		google, _ := extra["google"].(map[string]any)
		s, _ := google["thought_signature"].(string)
		return s
	}
	calls := turn["tool_calls"].([]any)
	if signature(turn) != "mensaje" || signature(calls[0]) != "uno" || signature(calls[1]) != "dos" {
		t.Fatalf("firmas: %v", turn)
	}
	if _, ok := calls[2].(map[string]any)["extra_content"]; ok {
		t.Fatalf("firma inventada: %v", calls[2])
	}
}

func TestOpenRouterRecibeSuRazonamiento(t *testing.T) {
	_, turn := chatTurns(t, "openrouter", `{"choices":[{"message":{"content":null,"reasoning_details":[{"type":"reasoning.encrypted","data":"abc"}],"tool_calls":[{"id":"c1","function":{"name":"list_flows","arguments":"{}"}}]},"finish_reason":"tool_calls"}]}`)
	details, _ := turn["reasoning_details"].([]any)
	if len(details) != 1 || details[0].(map[string]any)["data"] != "abc" {
		t.Fatalf("razonamiento: %v", turn)
	}

	// Lo firmado por un modelo no vuelve a otro, ni a otro proveedor.
	raw, _ := json.Marshal(openAIReplay{Details: []json.RawMessage{[]byte(`{}`)}, Model: "m"})
	history := []ChatMessage{{Role: "assistant", Content: "x", Raw: raw}}
	for _, c := range []struct{ provider, model string }{{"openrouter", "otro"}, {"groq", "m"}} {
		p, _ := FindProvider(c.provider)
		if _, ok := openAIMessages(p, c.model, "", history)[0]["reasoning_details"]; ok {
			t.Errorf("volvió a %s/%s", c.provider, c.model)
		}
	}
}

func TestGroqUsaSuLimiteDeTokens(t *testing.T) {
	request, turn := chatTurns(t, "groq", `{"choices":[{"message":{"reasoning":"pienso","tool_calls":[{"id":"c1","function":{"name":"list_flows","arguments":"{}"}}]},"finish_reason":"tool_calls"}]}`)
	if request["max_completion_tokens"] == nil || request["max_tokens"] != nil {
		t.Fatalf("pedido: %v", request)
	}
	if turn["reasoning"] != nil || turn["extra_content"] != nil {
		t.Fatalf("turno: %v", turn)
	}
}

package app

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Mont-AR/botear/pkg/svc"
)

// chatProvider responde lo que se le cargue y guarda el último pedido.
type chatProvider struct {
	last   map[string]any
	answer string
}

func (f *chatProvider) server(t *testing.T) *httptest.Server {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.last = map[string]any{}
		_ = json.NewDecoder(r.Body).Decode(&f.last)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(f.answer))
	}))
	t.Cleanup(srv.Close)
	return srv
}

var chatTools = []map[string]any{{
	"name":        "list_flows",
	"description": "Lists the flows.",
	"parameters":  map[string]any{"type": "object", "properties": map[string]any{}},
}}

func TestChatConClaude(t *testing.T) {
	h := newHarness(t)
	f := &chatProvider{answer: `{"content":[{"type":"thinking","thinking":"","signature":"firma"},{"type":"text","text":"Miro tus flujos."},{"type":"tool_use","id":"toolu_1","name":"list_flows","input":{}},{"type":"tool_use","id":"toolu_2","name":"list_flows","input":{"page":2}}],"stop_reason":"tool_use"}`}
	srv := f.server(t)
	c := h.create(map[string]string{"name": "Claude", "provider": "anthropic", "model": "claude-opus-5-5", "baseUrl": srv.URL, "secret": "sk-ant", "effort": "high"})

	var out ChatAnswer
	code, body := h.do("POST", "/v1/ai-connections/"+c.ID+"/chat", owner, map[string]any{
		"system":   "Sos el asistente.",
		"messages": []map[string]any{{"role": "user", "content": "¿Qué flujos tengo?"}},
		"tools":    chatTools,
	}, &out)
	if code != 200 {
		t.Fatalf("chat: %d %s", code, body)
	}
	if out.Text != "Miro tus flujos." || len(out.ToolCalls) != 2 || out.ToolCalls[0].ID != "toolu_1" || out.ToolCalls[1].ID != "toolu_2" || out.ToolCalls[0].Name != "list_flows" {
		t.Fatalf("respuesta: %+v", out)
	}
	tools, _ := f.last["tools"].([]any)
	if len(tools) != 1 || tools[0].(map[string]any)["input_schema"] == nil || f.last["system"] != "Sos el asistente." {
		t.Fatalf("pedido: %v", f.last)
	}
	if oc, _ := f.last["output_config"].(map[string]any); oc["effort"] != "high" {
		t.Fatalf("esfuerzo: %v", f.last["output_config"])
	}

	// El turno siguiente devuelve los bloques de Claude tal cual (con el pensamiento) y el resultado.
	f.answer = `{"content":[{"type":"text","text":"Tenés un flujo."}],"stop_reason":"end_turn"}`
	code, body = h.do("POST", "/v1/ai-connections/"+c.ID+"/chat", owner, map[string]any{
		"messages": []map[string]any{
			{"role": "user", "content": "¿Qué flujos tengo?"},
			{"role": "assistant", "content": out.Text, "toolCalls": out.ToolCalls, "raw": out.Raw},
			{"role": "tool", "toolCallId": "toolu_1", "content": `[{"id":"f1"}]`},
			{"role": "tool", "toolCallId": "toolu_2", "content": "no existe", "isError": true},
			{"role": "user", "content": "Gracias"},
		},
		"tools": chatTools,
	}, &out)
	if code != 200 || out.Text != "Tenés un flujo." || len(out.ToolCalls) != 0 {
		t.Fatalf("segundo turno: %d %s", code, body)
	}
	messages := f.last["messages"].([]any)
	if len(messages) != 3 {
		t.Fatalf("mensajes: %v", messages)
	}
	assistant := messages[1].(map[string]any)["content"].([]any)
	if first := assistant[0].(map[string]any); first["type"] != "thinking" || first["signature"] != "firma" {
		t.Fatalf("el pensamiento no volvió tal cual: %v", assistant)
	}
	results := messages[2].(map[string]any)["content"].([]any)
	if len(results) != 3 || results[0].(map[string]any)["tool_use_id"] != "toolu_1" || results[1].(map[string]any)["is_error"] != true || results[2].(map[string]any)["type"] != "text" {
		t.Fatalf("resultados: %v", results)
	}
}

func TestChatConFormaOpenAI(t *testing.T) {
	h := newHarness(t)
	f := &chatProvider{answer: `{"choices":[{"message":{"content":null,"reasoning_content":"pienso","tool_calls":[{"id":"call_1","type":"function","function":{"name":"list_flows","arguments":"{}"}},{"id":"call_2","type":"function","function":{"name":"list_flows","arguments":"{roto"}}]},"finish_reason":"tool_calls"}]}`}
	srv := f.server(t)
	c := h.create(map[string]string{"name": "DeepSeek", "provider": "deepseek", "model": "deepseek-reasoner", "baseUrl": srv.URL, "secret": "sk"})

	var out ChatAnswer
	code, body := h.do("POST", "/v1/ai-connections/"+c.ID+"/chat", owner, map[string]any{
		"system":   "Sos el asistente.",
		"messages": []map[string]any{{"role": "user", "content": "Hola"}},
		"tools":    chatTools,
	}, &out)
	if code != 200 || len(out.ToolCalls) != 2 || out.ToolCalls[0].Invalid || !out.ToolCalls[1].Invalid {
		t.Fatalf("respuesta: %d %s", code, body)
	}
	if !strings.Contains(string(out.Raw), "pienso") {
		t.Fatalf("razonamiento: %s", out.Raw)
	}
	tool := f.last["tools"].([]any)[0].(map[string]any)
	if tool["type"] != "function" || tool["function"].(map[string]any)["parameters"] == nil {
		t.Fatalf("herramientas: %v", tool)
	}

	f.answer = `{"choices":[{"message":{"content":"Listo"},"finish_reason":"stop"}]}`
	code, body = h.do("POST", "/v1/ai-connections/"+c.ID+"/chat", owner, map[string]any{
		"system": "Sos el asistente.",
		"messages": []map[string]any{
			{"role": "user", "content": "Hola"},
			{"role": "assistant", "content": "", "toolCalls": out.ToolCalls, "raw": out.Raw},
			{"role": "tool", "toolCallId": "call_1", "content": "[]"},
			{"role": "tool", "toolCallId": "call_2", "content": "Arguments must be JSON.", "isError": true},
		},
		"tools": chatTools,
	}, &out)
	if code != 200 || out.Text != "Listo" {
		t.Fatalf("segundo turno: %d %s", code, body)
	}
	messages := f.last["messages"].([]any)
	if len(messages) != 5 || messages[0].(map[string]any)["role"] != "system" {
		t.Fatalf("mensajes: %v", messages)
	}
	assistant := messages[2].(map[string]any)
	if assistant["reasoning_content"] != "pienso" || assistant["content"] != nil || len(assistant["tool_calls"].([]any)) != 2 {
		t.Fatalf("turno del modelo: %v", assistant)
	}
	if last := messages[4].(map[string]any); last["role"] != "tool" || last["tool_call_id"] != "call_2" || !strings.HasPrefix(last["content"].(string), "Error: ") {
		t.Fatalf("resultado: %v", last)
	}
}

func TestChatValida(t *testing.T) {
	h := newHarness(t)
	f := &chatProvider{answer: `{"content":[{"type":"tool_use"`}
	srv := f.server(t)
	c := h.create(map[string]string{"name": "Claude", "provider": "anthropic", "model": "claude-opus-5-5", "baseUrl": srv.URL, "secret": "sk-ant"})
	path := "/v1/ai-connections/" + c.ID + "/chat"
	user := []map[string]any{{"role": "user", "content": "Hola"}}

	if code, _ := h.do("POST", path, agent, map[string]any{"messages": user}, nil); code != 403 {
		t.Fatalf("un agente no usa el asistente: %d", code)
	}
	if code, _ := h.do("POST", path, other, map[string]any{"messages": user}, nil); code != 404 {
		t.Fatalf("otra organización: %d", code)
	}
	bad := []map[string]any{
		{"messages": []map[string]any{}},
		{"messages": user, "tools": []map[string]any{{"name": "con espacio", "parameters": map[string]any{"type": "object"}}}},
		{"messages": user, "tools": []map[string]any{{"name": "a", "parameters": []int{1}}}},
		{"messages": []map[string]any{{"role": "tool", "content": "x"}}},
		{"messages": []map[string]any{{"role": "system", "content": "x"}}},
		{"messages": []map[string]any{{"role": "user", "content": "x", "toolCallId": "a"}}},
		{"messages": []map[string]any{{"role": "assistant", "toolCalls": []map[string]any{{"id": "a b", "name": "x"}}}}},
	}
	for i, b := range bad {
		if code, body := h.do("POST", path, owner, b, nil); code != 400 {
			t.Fatalf("pedido %d: %d %s", i, code, body)
		}
	}

	// Una respuesta que no se puede leer, y una herramienta cortada por el máximo, son errores claros.
	if code, _ := h.do("POST", path, owner, map[string]any{"messages": user}, nil); code != svc.StatusUpstream {
		t.Fatalf("respuesta rota: %d", code)
	}
	f.answer = `{"content":[{"type":"tool_use","id":"toolu_1","name":"list_flows","input":{}}],"stop_reason":"max_tokens"}`
	if code, body := h.do("POST", path, owner, map[string]any{"messages": user}, nil); code != svc.StatusUpstream || !strings.Contains(body, "max tokens") {
		t.Fatalf("cortada: %d %s", code, body)
	}
	f.answer = `{"content":[{"type":"text","text":"no"}],"stop_reason":"refusal"}`
	if code, body := h.do("POST", path, owner, map[string]any{"messages": user}, nil); code != svc.StatusUpstream || !strings.Contains(body, "declined") {
		t.Fatalf("rechazo: %d %s", code, body)
	}
}

func TestMensajesDeClaude(t *testing.T) {
	// Un turno del modelo sin bloques propios se arma con el texto y las herramientas, y la
	// conversación empieza siempre por la persona.
	out := anthropicMessages([]ChatMessage{
		{Role: "assistant", Content: "Hola", ToolCalls: []ToolCall{{ID: "t1", Name: "x"}}},
		{Role: "tool", ToolCallID: "t1", Content: ""},
	})
	if len(out) != 3 || out[0]["role"] != "user" || out[1]["role"] != "assistant" {
		t.Fatalf("%v", out)
	}
	blocks := out[1]["content"].([]any)
	if len(blocks) != 2 || string(blocks[1].(map[string]any)["input"].(json.RawMessage)) != "{}" {
		t.Fatalf("%v", blocks)
	}
	if out[2]["content"].([]any)[0].(map[string]any)["content"] != "(no output)" {
		t.Fatalf("%v", out[2])
	}
	// Bloques de otro tipo en raw no vuelven: se usa el texto.
	got := anthropicAssistant(ChatMessage{Role: "assistant", Content: "Texto", Raw: json.RawMessage(`[{"type":"server_tool_use"}]`)})
	if len(got) != 1 || got[0].(map[string]any)["text"] != "Texto" {
		t.Fatalf("%v", got)
	}
}

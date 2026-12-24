// fake-apis imita las APIs externas que usa Botear, para probarlo de punta a punta sin
// claves reales. Nunca se usa en producción.
//
//	GET /stock   API de ejemplo de un negocio. Pide "Authorization: Bearer <FAKE_API_KEY>".
//	POST /anthropic/v1/messages  imita la API de Claude. Pide "x-api-key: <FAKE_API_KEY>".
//	POST /openai/v1/chat/completions  imita las APIs con la forma de OpenAI (ChatGPT,
//	   DeepSeek, Gemini, Groq, OpenRouter, OpenCode, LM Studio). Pide "Authorization: Bearer <FAKE_API_KEY>".
//	GET /anthropic/v1/models y GET /openai/v1/models  listan los modelos simulados, con la
//	   misma clave que la respuesta.
//	GET /test/calls  pedidos que recibió, sin los encabezados ni las claves.
//
// El modelo simulado contesta con reglas fijas (ver answer), para que las pruebas
// sepan qué esperar. Guarda la instrucción del sistema y el último mensaje de cada pedido.
package main

import (
	"encoding/json"
	"io"
	"log"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
)

type state struct {
	mu    sync.Mutex
	key   string
	calls []map[string]string
}

func reply(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func (s *state) record(r *http.Request, extra map[string]string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	call := map[string]string{"method": r.Method, "path": r.URL.RequestURI()}
	for k, v := range extra {
		call[k] = v
	}
	s.calls = append(s.calls, call)
}

type chatMessage struct {
	Role    string `json:"role"`
	Content string `json:"-"`
	// Blocks son los bloques de Claude (tool_use, tool_result) cuando el contenido es una lista.
	Blocks []map[string]any `json:"-"`
}

func (m *chatMessage) UnmarshalJSON(b []byte) error {
	var raw struct {
		Role    string          `json:"role"`
		Content json.RawMessage `json:"content"`
	}
	if err := json.Unmarshal(b, &raw); err != nil {
		return err
	}
	m.Role = raw.Role
	if json.Unmarshal(raw.Content, &m.Content) == nil {
		return nil
	}
	if err := json.Unmarshal(raw.Content, &m.Blocks); err != nil && len(raw.Content) > 0 && string(raw.Content) != "null" {
		return err
	}
	for _, block := range m.Blocks {
		switch block["type"] {
		case "text":
			m.Content, _ = block["text"].(string)
		case "tool_result":
			m.Content, _ = block["content"].(string)
		}
	}
	return nil
}

type chatRequest struct {
	Model    string           `json:"model"`
	System   string           `json:"system"`
	Messages []chatMessage    `json:"messages"`
	Tools    []map[string]any `json:"tools"`
}

// toolName devuelve el nombre de la primera herramienta, en la forma de Claude o de OpenAI.
func (in chatRequest) toolName() string {
	if len(in.Tools) == 0 {
		return ""
	}
	if fn, ok := in.Tools[0]["function"].(map[string]any); ok {
		name, _ := fn["name"].(string)
		return name
	}
	name, _ := in.Tools[0]["name"].(string)
	return name
}

// toolTurn: con herramientas, el "modelo" llama a la primera y, cuando recibe el
// resultado, contesta con él. Devuelve "" en el primer caso.
func toolTurn(in chatRequest) (string, bool) {
	last := in.Messages[len(in.Messages)-1]
	for _, block := range last.Blocks {
		if block["type"] == "tool_result" {
			return "Listo. La herramienta dijo: " + last.Content, true
		}
	}
	if last.Role == "tool" {
		return "Listo. La herramienta dijo: " + last.Content, true
	}
	return "", false
}

// readChat lee el pedido de un modelo. En la forma de OpenAI, la instrucción del
// sistema viaja como primer mensaje.
func readChat(r *http.Request) (chatRequest, bool) {
	var in chatRequest
	body, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if err != nil || json.Unmarshal(body, &in) != nil || in.Model == "" || len(in.Messages) == 0 {
		return in, false
	}
	if in.Messages[0].Role == "system" {
		in.System = in.Messages[0].Content
		in.Messages = in.Messages[1:]
	}
	return in, len(in.Messages) > 0
}

// answer es el "modelo": reglas fijas para que las pruebas sepan qué esperar.
func answer(in chatRequest) string {
	last := in.Messages[len(in.Messages)-1].Content
	lower := strings.ToLower(last)
	switch {
	case strings.Contains(last, "Connection OK"):
		return "Connection OK."
	// Crear un flujo conversando: la primera versión trae un paso vacío para probar la corrección.
	case strings.Contains(in.System, "<flow_format>"):
		return flowDraft(lower, strings.Contains(in.System, "<current_flow>"))
	// En un paso de IA con salidas, pedir una persona elige la primera.
	case strings.Contains(in.System, "OPTION") && (strings.Contains(lower, "asesor") || strings.Contains(lower, "persona")):
		return "OPTION 1"
	// Si el paso tiene información del negocio, contesta con su primera línea.
	case strings.Contains(in.System, "<business_information>"):
		info := strings.SplitN(in.System, "<business_information>\n", 2)[1]
		return "Según la información del negocio: " + strings.SplitN(info, "\n", 2)[0]
	default:
		return "Respuesta de prueba a: " + last
	}
}

// flowDraft arma la respuesta del modelo con un flujo de pizzería en el formato que pide flows.
func flowDraft(last string, hasDraft bool) string {
	options := []map[string]string{
		{"label": "Ver el menú", "next": "menu"},
		{"label": "Hacer una consulta", "next": "consulta"},
	}
	nodes := map[string]any{
		"menu": map[string]any{"message": "Muzzarella y napolitana.", "options": []any{}},
		"consulta": map[string]any{
			"kind": "ai", "message": "Contame qué querés saber.", "instructions": "Respondé corto.",
			"knowledge": "Abrimos de martes a domingo de 19 a 24.", "onError": "persona",
			"options": []map[string]string{{"label": "Hablar con alguien", "next": "persona"}},
		},
		"persona": map[string]any{"message": "Te paso con alguien del local.", "options": []any{}, "handoff": true},
	}
	reply := "Armé el flujo de la pizzería."
	switch {
	case !hasDraft && !strings.HasPrefix(last, "these problems"):
		nodes["menu"] = map[string]any{"message": "", "options": []any{}}
	case strings.Contains(last, "promo"):
		options = append(options, map[string]string{"label": "Promos", "next": "promos"})
		nodes["promos"] = map[string]any{"message": "Martes 2x1 en muzzarella.", "options": []any{}}
		reply = "Agregué las promos."
	}
	nodes["inicio"] = map[string]any{"message": "¡Hola! Somos la pizzería.", "options": options}
	out, _ := json.Marshal(map[string]any{
		"reply": reply, "name": "Pizzería",
		"flow": map[string]any{"start": "inicio", "nodes": nodes},
	})
	return "```json\n" + string(out) + "\n```"
}

func llmCall(in chatRequest) map[string]string {
	if len(in.Messages) == 0 {
		return map[string]string{"model": in.Model}
	}
	return map[string]string{
		"model": in.Model, "system": in.System, "last": in.Messages[len(in.Messages)-1].Content,
		"messages": strconv.Itoa(len(in.Messages)),
	}
}

func (s *state) anthropic(w http.ResponseWriter, r *http.Request) {
	in, ok := readChat(r)
	s.record(r, llmCall(in))
	switch {
	case r.Header.Get("x-api-key") != s.key:
		reply(w, http.StatusUnauthorized, map[string]any{"type": "error", "error": map[string]string{"type": "authentication_error", "message": "invalid x-api-key"}})
	case r.Header.Get("anthropic-version") == "" || !ok:
		reply(w, http.StatusBadRequest, map[string]any{"type": "error", "error": map[string]string{"type": "invalid_request_error", "message": "bad request"}})
	case in.toolName() != "":
		if text, done := toolTurn(in); done {
			reply(w, http.StatusOK, map[string]any{
				"type": "message", "role": "assistant", "model": in.Model, "stop_reason": "end_turn",
				"content": []map[string]any{{"type": "text", "text": text}},
			})
			return
		}
		reply(w, http.StatusOK, map[string]any{
			"type": "message", "role": "assistant", "model": in.Model, "stop_reason": "tool_use",
			"content": []map[string]any{
				{"type": "text", "text": "Voy a mirar."},
				{"type": "tool_use", "id": "toolu_fake_1", "name": in.toolName(), "input": map[string]any{}},
			},
		})
	default:
		reply(w, http.StatusOK, map[string]any{
			"type": "message", "role": "assistant", "model": in.Model, "stop_reason": "end_turn",
			"content": []map[string]string{{"type": "text", "text": answer(in)}},
		})
	}
}

func (s *state) openai(w http.ResponseWriter, r *http.Request) {
	in, ok := readChat(r)
	s.record(r, llmCall(in))
	switch {
	case r.Header.Get("Authorization") != "Bearer "+s.key:
		reply(w, http.StatusUnauthorized, map[string]any{"error": map[string]string{"message": "Incorrect API key provided."}})
	case !ok:
		reply(w, http.StatusBadRequest, map[string]any{"error": map[string]string{"message": "bad request"}})
	case in.toolName() != "":
		if text, done := toolTurn(in); done {
			reply(w, http.StatusOK, map[string]any{
				"object": "chat.completion", "model": in.Model,
				"choices": []map[string]any{{"index": 0, "finish_reason": "stop", "message": map[string]string{"role": "assistant", "content": text}}},
			})
			return
		}
		reply(w, http.StatusOK, map[string]any{
			"object": "chat.completion", "model": in.Model,
			"choices": []map[string]any{{"index": 0, "finish_reason": "tool_calls", "message": map[string]any{
				"role": "assistant", "content": nil,
				"tool_calls": []map[string]any{{"id": "call_fake_1", "type": "function", "function": map[string]string{"name": in.toolName(), "arguments": "{}"}}},
			}}},
		})
	default:
		reply(w, http.StatusOK, map[string]any{
			"object": "chat.completion", "model": in.Model,
			"choices": []map[string]any{{"index": 0, "finish_reason": "stop", "message": map[string]string{"role": "assistant", "content": answer(in)}}},
		})
	}
}

// anthropicModels imita la Models API: dice qué admite cada modelo.
func (s *state) anthropicModels(w http.ResponseWriter, r *http.Request) {
	s.record(r, nil)
	if r.Header.Get("x-api-key") != s.key || r.Header.Get("anthropic-version") == "" {
		reply(w, http.StatusUnauthorized, map[string]any{"type": "error", "error": map[string]string{"type": "authentication_error", "message": "invalid x-api-key"}})
		return
	}
	supported := map[string]bool{"supported": true}
	reply(w, http.StatusOK, map[string]any{
		"data": []map[string]any{{
			"type": "model", "id": "claude-opus-5-5", "display_name": "Claude Opus 5.5", "max_tokens": 128000,
			"capabilities": map[string]any{
				"thinking": map[string]any{"supported": true, "types": map[string]any{"enabled": map[string]bool{"supported": false}, "adaptive": supported}},
				"effort":   map[string]any{"supported": true, "low": supported, "medium": supported, "high": supported, "xhigh": supported, "max": supported},
			},
		}},
		"has_more": false, "first_id": "claude-opus-5-5", "last_id": "claude-opus-5-5",
	})
}

// openAIModels imita GET /models de las APIs tipo OpenAI.
func (s *state) openAIModels(w http.ResponseWriter, r *http.Request) {
	s.record(r, nil)
	if r.Header.Get("Authorization") != "Bearer "+s.key {
		reply(w, http.StatusUnauthorized, map[string]any{"error": map[string]string{"message": "Incorrect API key provided."}})
		return
	}
	reply(w, http.StatusOK, map[string]any{"object": "list", "data": []map[string]string{
		{"id": "deepseek-chat", "object": "model"}, {"id": "deepseek-reasoner", "object": "model"},
	}})
}

// openCodeModels imita el catálogo de OpenCode: público, pero rechaza una clave mala.
func (s *state) openCodeModels(w http.ResponseWriter, r *http.Request) {
	s.record(r, nil)
	if auth := r.Header.Get("Authorization"); auth != "" && auth != "Bearer "+s.key {
		reply(w, http.StatusUnauthorized, map[string]any{"error": map[string]string{"message": "Invalid credential"}})
		return
	}
	model := func(id, api string) map[string]any {
		return map[string]any{"id": id, "name": id, "type": "chat", "api": map[string]any{api: map[string]any{}}}
	}
	reply(w, http.StatusOK, map[string]any{"object": "list", "data": []map[string]any{
		model("gpt-6-sol", "responses"), model("claude-haiku-5-5", "messages"), model("glm-5.3", "chat-completions"),
	}})
}

func (s *state) stock(w http.ResponseWriter, r *http.Request) {
	s.record(r, nil)
	if r.Header.Get("Authorization") != "Bearer "+s.key {
		reply(w, http.StatusUnauthorized, map[string]string{"error": "invalid key"})
		return
	}
	reply(w, http.StatusOK, map[string]any{"items": []map[string]any{
		{"name": "Mate de calabaza", "stock": 12},
		{"name": "Bombilla de alpaca", "stock": 4},
	}})
}

func (s *state) list(w http.ResponseWriter, _ *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	reply(w, http.StatusOK, map[string]any{"calls": s.calls})
}

// openAPI publica el documento de la API de stock, para probar la detección de endpoints.
func openAPI(w http.ResponseWriter, _ *http.Request) {
	reply(w, http.StatusOK, map[string]any{
		"openapi": "3.0.3",
		"info":    map[string]any{"title": "Stock", "version": "1.0.0"},
		"paths": map[string]any{
			"/stock": map[string]any{"get": map[string]any{"summary": "Stock", "responses": map[string]any{"200": map[string]any{"description": "OK"}}}},
		},
	})
}

// Handler arma el servidor con la clave que aceptan las APIs simuladas.
func Handler(key string) http.Handler {
	s := &state{key: key, calls: []map[string]string{}}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /stock", s.stock)
	mux.HandleFunc("GET /openapi.json", openAPI)
	mux.HandleFunc("POST /anthropic/v1/messages", s.anthropic)
	mux.HandleFunc("POST /openai/v1/chat/completions", s.openai)
	mux.HandleFunc("GET /anthropic/v1/models", s.anthropicModels)
	mux.HandleFunc("GET /openai/v1/models", s.openAIModels)
	// OpenCode sirve cada modelo por una de las dos formas, y su catálogo dice cuál.
	mux.HandleFunc("GET /opencode/v1/models", s.openCodeModels)
	mux.HandleFunc("POST /opencode/openai/v1/chat/completions", s.openai)
	mux.HandleFunc("POST /opencode/anthropic/v1/messages", func(w http.ResponseWriter, r *http.Request) {
		r.Header.Set("x-api-key", strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "))
		s.anthropic(w, r)
	})
	mux.HandleFunc("GET /test/calls", s.list)
	return mux
}

func main() {
	key := os.Getenv("FAKE_API_KEY")
	if key == "" {
		log.Fatal("falta FAKE_API_KEY")
	}
	addr := ":" + envOr("PORT", "8091")
	log.Printf("fake-apis escuchando en %s", addr)
	log.Fatal(http.ListenAndServe(addr, Handler(key)))
}

func envOr(k, v string) string {
	if x := os.Getenv(k); x != "" {
		return x
	}
	return v
}

package app

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/Mont-AR/botear/pkg/svc"
)

// Límites del chat con herramientas del asistente de Botear.
const (
	MaxChatMessages    = 400
	MaxChatTools       = 32
	MaxToolDescription = 4000
	MaxToolSchemaBytes = 16 << 10
	MaxToolCallID      = 128
	ChatMaxTokens      = 4096
	// ChatTimeout es lo que se espera cada turno: un modelo que piensa y arma un flujo tarda.
	ChatTimeout = MaxProviderTimeout
)

// ToolSpec es una herramienta que el modelo puede pedir. Parameters es un JSON Schema de objeto.
type ToolSpec struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	Parameters  json.RawMessage `json:"parameters"`
}

// ToolCall es una herramienta que pide el modelo. Invalid dice que los argumentos no eran un
// objeto JSON: quien llama responde con un error para que el modelo lo corrija.
type ToolCall struct {
	ID      string          `json:"id"`
	Name    string          `json:"name"`
	Input   json.RawMessage `json:"input"`
	Invalid bool            `json:"invalid,omitempty"`
}

// ChatMessage es un turno del chat: de la persona (user), del modelo (assistant) o el resultado
// de una herramienta (tool). Raw es lo que devolvió el proveedor en un turno del modelo y vuelve
// tal cual, como piden los modelos que piensan entre herramientas.
type ChatMessage struct {
	Role       string          `json:"role"`
	Content    string          `json:"content"`
	ToolCalls  []ToolCall      `json:"toolCalls,omitempty"`
	Raw        json.RawMessage `json:"raw,omitempty"`
	ToolCallID string          `json:"toolCallId,omitempty"`
	IsError    bool            `json:"isError,omitempty"`
}

// ChatRequest es un turno del asistente.
type ChatRequest struct {
	System   string        `json:"system"`
	Messages []ChatMessage `json:"messages"`
	Tools    []ToolSpec    `json:"tools"`
}

// ChatAnswer es la respuesta del modelo: texto, herramientas que pide, o las dos cosas.
type ChatAnswer struct {
	Text      string          `json:"text"`
	ToolCalls []ToolCall      `json:"toolCalls"`
	Raw       json.RawMessage `json:"raw,omitempty"`
	Cut       bool            `json:"cut,omitempty"`
}

var (
	toolNamePattern = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,64}$`)
	toolIDPattern   = regexp.MustCompile(`^[a-zA-Z0-9_-]+$`)
)

// checkChat valida el pedido. Devuelve un mensaje para la interfaz, o "".
func checkChat(in *ChatRequest) string {
	if len(in.Messages) == 0 || len(in.Messages) > MaxChatMessages {
		return "This chat is empty or too long. Start a new chat."
	}
	if len(in.Tools) > MaxChatTools {
		return "Too many tools for the assistant."
	}
	seen := map[string]bool{}
	for _, t := range in.Tools {
		switch {
		case !toolNamePattern.MatchString(t.Name) || seen[t.Name]:
			return "Each tool needs a different name with letters, numbers, - or _."
		case len(t.Description) > MaxToolDescription:
			return "A tool's description is too long."
		case len(t.Parameters) > MaxToolSchemaBytes || !jsonObject(t.Parameters):
			return "Each tool's parameters must be a JSON object."
		}
		seen[t.Name] = true
	}
	for _, m := range in.Messages {
		switch m.Role {
		case "user":
			if m.ToolCallID != "" || len(m.ToolCalls) > 0 || len(m.Raw) > 0 {
				return "A message from the person can't carry tool calls."
			}
		case "assistant":
			for _, c := range m.ToolCalls {
				if !validToolID(c.ID) || !toolNamePattern.MatchString(c.Name) || (len(c.Input) > 0 && !jsonObject(c.Input)) {
					return "A tool call in the chat isn't valid."
				}
			}
			if len(m.Raw) > 0 && !json.Valid(m.Raw) {
				return "A message from the assistant isn't valid."
			}
		case "tool":
			if !validToolID(m.ToolCallID) || len(m.ToolCalls) > 0 || len(m.Raw) > 0 {
				return "A tool result in the chat isn't valid."
			}
		default:
			return "Each message is from the person, the assistant or a tool."
		}
	}
	return ""
}

func validToolID(id string) bool {
	return len(id) <= MaxToolCallID && toolIDPattern.MatchString(id)
}

func jsonObject(raw json.RawMessage) bool {
	var v map[string]json.RawMessage
	return json.Unmarshal(raw, &v) == nil && v != nil
}

// anthropicBlock es un bloque de contenido de la Messages API.
type anthropicBlock = map[string]any

// anthropicReplayTypes son los bloques de un turno del modelo que vuelven tal cual.
var anthropicReplayTypes = map[string]bool{"text": true, "thinking": true, "redacted_thinking": true, "tool_use": true}

// anthropicAssistant es el turno del modelo: lo que devolvió Claude, si se puede usar, o el
// texto y las herramientas.
func anthropicAssistant(m ChatMessage) []any {
	if len(m.Raw) > 0 {
		var blocks []map[string]any
		if json.Unmarshal(m.Raw, &blocks) == nil && len(blocks) > 0 {
			ok := true
			for _, b := range blocks {
				t, _ := b["type"].(string)
				ok = ok && anthropicReplayTypes[t]
			}
			if ok {
				out := make([]any, len(blocks))
				for i, b := range blocks {
					out[i] = b
				}
				return out
			}
		}
	}
	var out []any
	if strings.TrimSpace(m.Content) != "" {
		out = append(out, anthropicBlock{"type": "text", "text": m.Content})
	}
	for _, c := range m.ToolCalls {
		out = append(out, anthropicBlock{"type": "tool_use", "id": c.ID, "name": c.Name, "input": toolInput(c.Input)})
	}
	return out
}

func toolInput(raw json.RawMessage) json.RawMessage {
	if len(raw) == 0 || !jsonObject(raw) {
		return json.RawMessage(`{}`)
	}
	return raw
}

// anthropicMessages arma la conversación para la Messages API: los resultados de herramientas van
// en un turno de la persona, y los turnos seguidos del mismo rol se juntan.
func anthropicMessages(messages []ChatMessage) []map[string]any {
	var out []map[string]any
	add := func(role string, blocks []any) {
		if len(blocks) == 0 {
			return
		}
		if n := len(out); n > 0 && out[n-1]["role"] == role {
			out[n-1]["content"] = append(out[n-1]["content"].([]any), blocks...)
			return
		}
		out = append(out, map[string]any{"role": role, "content": blocks})
	}
	for _, m := range messages {
		switch m.Role {
		case "user":
			if strings.TrimSpace(m.Content) != "" {
				add("user", []any{anthropicBlock{"type": "text", "text": m.Content}})
			}
		case "assistant":
			add("assistant", anthropicAssistant(m))
		case "tool":
			block := anthropicBlock{"type": "tool_result", "tool_use_id": m.ToolCallID, "content": toolResult(m.Content)}
			if m.IsError {
				block["is_error"] = true
			}
			add("user", []any{block})
		}
	}
	if len(out) == 0 || out[0]["role"] != "user" {
		out = append([]map[string]any{{"role": "user", "content": []any{anthropicBlock{"type": "text", "text": "(The conversation starts.)"}}}}, out...)
	}
	return out
}

func toolResult(s string) string {
	if strings.TrimSpace(s) == "" {
		return "(no output)"
	}
	return s
}

// openAIReplay es lo que un proveedor con la forma de OpenAI pide de vuelta de un turno del modelo.
type openAIReplay struct {
	// Reasoning es el razonamiento de DeepSeek y de los modelos de OpenCode en un turno con
	// herramientas. En OpenCode vuelve solo al modelo que lo escribió (Model).
	Reasoning string `json:"reasoning_content,omitempty"`
	// Extra y CallExtra son el extra_content de Gemini, con la firma de su pensamiento: el del
	// mensaje y el de cada herramienta, por id. Gemini 3 rechaza una herramienta sin su firma.
	Extra     json.RawMessage            `json:"extra_content,omitempty"`
	CallExtra map[string]json.RawMessage `json:"call_extra_content,omitempty"`
	// Details es el razonamiento de OpenRouter en un turno con herramientas. Va firmado por el
	// modelo que lo escribió (Model), así que no vuelve a otro.
	Details []json.RawMessage `json:"reasoning_details,omitempty"`
	Model   string            `json:"model,omitempty"`
}

// openAIMessages arma la conversación con la forma de chat completions, con lo que cada proveedor
// pide de vuelta.
func openAIMessages(p Provider, model, system string, messages []ChatMessage) []map[string]any {
	var out []map[string]any
	if system != "" {
		out = append(out, map[string]any{"role": "system", "content": system})
	}
	for _, m := range messages {
		switch m.Role {
		case "user":
			if strings.TrimSpace(m.Content) != "" {
				out = append(out, map[string]any{"role": "user", "content": m.Content})
			}
		case "assistant":
			var replay openAIReplay
			if len(m.Raw) > 0 && json.Unmarshal(m.Raw, &replay) != nil {
				replay = openAIReplay{}
			}
			msg := map[string]any{"role": "assistant", "content": m.Content}
			if len(m.ToolCalls) > 0 {
				calls := make([]map[string]any, len(m.ToolCalls))
				for i, c := range m.ToolCalls {
					calls[i] = map[string]any{"id": c.ID, "type": "function", "function": map[string]any{"name": c.Name, "arguments": string(toolInput(c.Input))}}
					if extra := replay.CallExtra[c.ID]; p.ID == "gemini" && jsonObject(extra) {
						calls[i]["extra_content"] = extra
					}
				}
				msg["tool_calls"] = calls
				if strings.TrimSpace(m.Content) == "" {
					msg["content"] = nil
				}
			}
			switch {
			case replay.Reasoning != "" && (p.ID == "deepseek" || p.ID == "opencode" && replay.Model == model):
				msg["reasoning_content"] = replay.Reasoning
			case p.ID == "gemini" && jsonObject(replay.Extra):
				msg["extra_content"] = replay.Extra
			case p.ID == "openrouter" && len(replay.Details) > 0 && replay.Model == model:
				msg["reasoning_details"] = replay.Details
			}
			if msg["content"] == "" && len(m.ToolCalls) == 0 {
				continue
			}
			out = append(out, msg)
		case "tool":
			content := toolResult(m.Content)
			if m.IsError {
				content = "Error: " + content
			}
			out = append(out, map[string]any{"role": "tool", "tool_call_id": m.ToolCallID, "content": content})
		}
	}
	return out
}

// Chat hace un turno del asistente con herramientas.
func Chat(ctx context.Context, out svc.Outbound, p Provider, baseURL, model, key string, opts Options, maxTokens int, in ChatRequest) (ChatAnswer, error) {
	p, baseURL, err := route(ctx, out, p, baseURL, model)
	if err != nil {
		return ChatAnswer{}, err
	}
	var (
		path string
		body map[string]any
	)
	switch p.format {
	case "anthropic":
		path = "/v1/messages"
		body = anthropicBody(model, maxTokens, in.System, anthropicMessages(in.Messages), opts)
		if len(in.Tools) > 0 {
			tools := make([]map[string]any, len(in.Tools))
			for i, t := range in.Tools {
				tools[i] = map[string]any{"name": t.Name, "description": t.Description, "input_schema": t.Parameters}
			}
			body["tools"] = tools
		}
	default:
		path = "/chat/completions"
		body = map[string]any{"model": model, "messages": openAIMessages(p, model, in.System, in.Messages), p.tokensField: maxTokens}
		if opts.Effort != "" {
			body["reasoning_effort"] = opts.Effort
		}
		if len(in.Tools) > 0 {
			tools := make([]map[string]any, len(in.Tools))
			for i, t := range in.Tools {
				tools[i] = map[string]any{"type": "function", "function": map[string]any{"name": t.Name, "description": t.Description, "parameters": t.Parameters}}
			}
			body["tools"] = tools
		}
	}
	resp, err := send(ctx, out, p, baseURL, path, key, body)
	if err != nil {
		return ChatAnswer{}, err
	}
	var answer ChatAnswer
	if p.format == "anthropic" {
		answer, err = anthropicChat(resp)
	} else {
		answer, err = openAIChat(p, model, resp)
	}
	if err != nil {
		return ChatAnswer{}, err
	}
	switch {
	case answer.Cut && len(answer.ToolCalls) > 0:
		// Una herramienta pedida a medias no se puede usar.
		return ChatAnswer{}, &ProviderError{Message: "The model reached the max tokens in the middle of a step. Raise the max tokens in the connection's advanced options."}
	case answer.Cut && answer.Text == "":
		return ChatAnswer{}, &ProviderError{Message: "The model used all its tokens before answering, thinking included. Raise the max tokens in the connection's advanced options."}
	}
	if answer.ToolCalls == nil {
		answer.ToolCalls = []ToolCall{}
	}
	return answer, nil
}

func anthropicChat(raw []byte) (ChatAnswer, error) {
	var r struct {
		Content    json.RawMessage `json:"content"`
		StopReason string          `json:"stop_reason"`
	}
	var blocks []struct {
		Type  string          `json:"type"`
		Text  string          `json:"text"`
		ID    string          `json:"id"`
		Name  string          `json:"name"`
		Input json.RawMessage `json:"input"`
	}
	if json.Unmarshal(raw, &r) != nil || json.Unmarshal(r.Content, &blocks) != nil {
		return ChatAnswer{}, &ProviderError{Message: "The provider's answer couldn't be read."}
	}
	if r.StopReason == "refusal" {
		return ChatAnswer{}, &ProviderError{Message: "The model declined to answer."}
	}
	out := ChatAnswer{Cut: r.StopReason == "max_tokens"}
	var text strings.Builder
	for _, b := range blocks {
		switch b.Type {
		case "text":
			text.WriteString(b.Text)
		case "tool_use":
			call := ToolCall{ID: b.ID, Name: b.Name, Input: b.Input}
			if !validToolID(b.ID) || !toolNamePattern.MatchString(b.Name) {
				return ChatAnswer{}, &ProviderError{Message: "The provider's answer couldn't be read."}
			}
			if !jsonObject(b.Input) {
				call.Input, call.Invalid = json.RawMessage(`{}`), true
			}
			out.ToolCalls = append(out.ToolCalls, call)
		}
	}
	out.Text = strings.TrimSpace(text.String())
	out.Raw = r.Content
	return out, nil
}

func openAIChat(p Provider, model string, raw []byte) (ChatAnswer, error) {
	var r struct {
		Choices []struct {
			Message struct {
				Content   *string           `json:"content"`
				Reasoning string            `json:"reasoning_content"`
				Details   []json.RawMessage `json:"reasoning_details"`
				Extra     json.RawMessage   `json:"extra_content"`
				ToolCalls []struct {
					ID       string          `json:"id"`
					Extra    json.RawMessage `json:"extra_content"`
					Function struct {
						Name      string `json:"name"`
						Arguments string `json:"arguments"`
					} `json:"function"`
				} `json:"tool_calls"`
			} `json:"message"`
			FinishReason string `json:"finish_reason"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(raw, &r); err != nil || len(r.Choices) == 0 {
		return ChatAnswer{}, &ProviderError{Message: "The provider's answer couldn't be read."}
	}
	choice := r.Choices[0]
	out := ChatAnswer{Cut: choice.FinishReason == "length"}
	if choice.Message.Content != nil {
		out.Text = strings.TrimSpace(stripThinking(*choice.Message.Content))
	}
	callExtra := map[string]json.RawMessage{}
	for i, c := range choice.Message.ToolCalls {
		id := c.ID
		if !validToolID(id) {
			// Algunos modelos locales no mandan un id que sirva: se arma uno.
			id = "call_" + strconv.Itoa(i+1) + "_" + strconv.FormatInt(time.Now().UnixNano()%1e9, 36)
		}
		if !toolNamePattern.MatchString(c.Function.Name) {
			return ChatAnswer{}, &ProviderError{Message: "The model asked for a tool that doesn't exist."}
		}
		call := ToolCall{ID: id, Name: c.Function.Name, Input: json.RawMessage(c.Function.Arguments)}
		if strings.TrimSpace(c.Function.Arguments) == "" {
			call.Input = json.RawMessage(`{}`)
		} else if !jsonObject(call.Input) {
			call.Input, call.Invalid = json.RawMessage(`{}`), true
		}
		out.ToolCalls = append(out.ToolCalls, call)
		if jsonObject(c.Extra) {
			callExtra[id] = c.Extra
		}
	}
	switch {
	case p.ID == "deepseek" && choice.Message.Reasoning != "" && len(out.ToolCalls) > 0:
		out.Raw, _ = json.Marshal(openAIReplay{Reasoning: choice.Message.Reasoning})
	case p.ID == "opencode" && choice.Message.Reasoning != "" && len(out.ToolCalls) > 0:
		out.Raw, _ = json.Marshal(openAIReplay{Reasoning: choice.Message.Reasoning, Model: model})
	case p.ID == "gemini" && (jsonObject(choice.Message.Extra) || len(callExtra) > 0):
		replay := openAIReplay{CallExtra: callExtra}
		if jsonObject(choice.Message.Extra) {
			replay.Extra = choice.Message.Extra
		}
		out.Raw, _ = json.Marshal(replay)
	case p.ID == "openrouter" && len(choice.Message.Details) > 0 && len(out.ToolCalls) > 0:
		out.Raw, _ = json.Marshal(openAIReplay{Details: choice.Message.Details, Model: model})
	}
	return out, nil
}

// chat es un turno del asistente de Botear, que maneja la plataforma con herramientas. Las
// herramientas corren en el navegador con los permisos de la persona; acá solo se habla con el modelo.
func (a *App) chat(w http.ResponseWriter, r *http.Request, id svc.Identity) {
	if !id.IsOwner() {
		svc.Error(w, http.StatusForbidden, svc.CodeForbidden, "Only the owner can use the assistant.")
		return
	}
	c, ok := a.find(w, r, id.OrgID)
	if !ok {
		return
	}
	var in ChatRequest
	if !svc.Decode(w, r, &in) {
		return
	}
	if msg := checkChat(&in); msg != "" {
		svc.Error(w, http.StatusBadRequest, svc.CodeInvalid, msg)
		return
	}
	p, ok := FindProvider(c.Provider)
	if !ok {
		svc.Error(w, http.StatusBadGateway, "upstream", "This connection's provider isn't available.")
		return
	}
	key, err := a.key(c)
	if err != nil {
		svc.Error(w, http.StatusBadGateway, "upstream", err.Error())
		return
	}
	opts := Options{Thinking: c.Thinking, Effort: c.Effort}
	if c.Provider == "openai" && !reasons(c.Model) {
		opts.Effort = ""
	}
	ctx, cancel := context.WithTimeout(r.Context(), ChatTimeout)
	defer cancel()
	start := time.Now()
	answer, err := Chat(ctx, a.Outbound, p, c.BaseURL, c.Model, key, opts, tokens(c, ChatMaxTokens), in)
	if err != nil {
		if pe, ok := err.(*ProviderError); ok {
			logProviderError(c, pe)
		}
		svc.Error(w, http.StatusBadGateway, "upstream", err.Error())
		return
	}
	logAnswer(c, start, fmt.Sprintf("chat, %d herramientas", len(answer.ToolCalls)))
	svc.JSON(w, http.StatusOK, answer)
}

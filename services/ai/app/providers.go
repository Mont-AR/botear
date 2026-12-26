package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/Mont-AR/botear/pkg/svc"
)

// Provider es un proveedor de IA que Botear sabe llamar.
type Provider struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// DefaultURL se usa si la conexión no trae otra. Vacío: la URL es obligatoria.
	DefaultURL string `json:"defaultUrl"`
	// KeyRequired indica si hace falta una clave. LM Studio corre en tu computadora y no la pide.
	KeyRequired bool `json:"keyRequired"`
	// format es la forma de la API: "anthropic" (Messages API) u "openai" (chat completions). En
	// OpenCode depende del modelo (ver route).
	format string
	// tokensField es el nombre del límite de salida en el formato openai.
	tokensField string
}

// Providers son los proveedores disponibles, en el orden en que se muestran.
var Providers = []Provider{
	{ID: "anthropic", Name: "Claude (Anthropic)", DefaultURL: "https://api.anthropic.com", KeyRequired: true, format: "anthropic"},
	{ID: "openai", Name: "ChatGPT (OpenAI)", DefaultURL: "https://api.openai.com/v1", KeyRequired: true, format: "openai", tokensField: "max_completion_tokens"},
	{ID: "deepseek", Name: "DeepSeek", DefaultURL: "https://api.deepseek.com", KeyRequired: true, format: "openai", tokensField: "max_tokens"},
	{ID: "gemini", Name: "Gemini (Google)", DefaultURL: "https://generativelanguage.googleapis.com/v1beta/openai", KeyRequired: true, format: "openai", tokensField: "max_tokens"},
	{ID: "groq", Name: "Groq", DefaultURL: "https://api.groq.com/openai/v1", KeyRequired: true, format: "openai", tokensField: "max_completion_tokens"},
	{ID: "openrouter", Name: "OpenRouter", DefaultURL: "https://openrouter.ai/api/v1", KeyRequired: true, format: "openai", tokensField: "max_tokens"},
	{ID: "opencode", Name: "OpenCode", DefaultURL: "https://opencode.ai/inference", KeyRequired: true, format: "openai", tokensField: "max_tokens"},
	{ID: "lmstudio", Name: "LM Studio (local)", format: "openai", tokensField: "max_tokens"},
}

// AnthropicVersion es la versión de la Messages API que se pide.
const AnthropicVersion = "2026-10-21"

// FindProvider busca un proveedor por id.
func FindProvider(id string) (Provider, bool) {
	for _, p := range Providers {
		if p.ID == id {
			return p, true
		}
	}
	return Provider{}, false
}

// Message es un turno de la conversación que se le pasa al modelo.
type Message struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

// CompleteRequest es un pedido de respuesta.
type CompleteRequest struct {
	System    string    `json:"system"`
	Messages  []Message `json:"messages"`
	MaxTokens int       `json:"maxTokens"`
	// TimeoutSeconds es lo que se espera al proveedor; 0 es ProviderTimeout. No se le manda al proveedor.
	TimeoutSeconds int `json:"timeoutSeconds,omitempty"`
	// Whole pide la respuesta entera: si el modelo llega al máximo de tokens, es un error en vez del
	// texto cortado. Lo usa quien no puede usar media respuesta, como el flujo que arma la IA.
	Whole bool `json:"whole,omitempty"`
}

// Answer es la respuesta del modelo. Cut dice que llegó al máximo de tokens antes de terminar.
type Answer struct {
	Text string `json:"text"`
	Cut  bool   `json:"cut,omitempty"`
}

// ProviderError es un fallo del proveedor, con un mensaje para la interfaz que nunca trae la clave.
type ProviderError struct {
	Status  int
	Message string
}

func (e *ProviderError) Error() string { return e.Message }

// normalize junta turnos seguidos del mismo rol y hace que la conversación empiece por el contacto,
// como pide la Messages API. Los otros proveedores aceptan lo mismo.
func normalize(messages []Message) []Message {
	out := make([]Message, 0, len(messages))
	for _, m := range messages {
		if strings.TrimSpace(m.Content) == "" {
			continue
		}
		if len(out) > 0 && out[len(out)-1].Role == m.Role {
			out[len(out)-1].Content += "\n\n" + m.Content
			continue
		}
		out = append(out, m)
	}
	if len(out) == 0 || out[0].Role != "user" {
		out = append([]Message{{Role: "user", Content: "(The conversation starts.)"}}, out...)
	}
	return out
}

// Options son las opciones avanzadas de una conexión que cambian el pedido al proveedor.
type Options struct {
	// Thinking es adaptive, enabled u off (solo Claude). Vacío: lo que haga el modelo.
	Thinking string
	// Effort es el nivel de esfuerzo. Vacío: el del modelo.
	Effort string
}

// ThinkingBudgetMin es lo mínimo que Claude acepta pensar con el modo enabled.
const ThinkingBudgetMin = 1024

// anthropicBody arma el pedido a la Messages API con las opciones de la conexión.
func anthropicBody(model string, maxTokens int, system string, messages any, opts Options) map[string]any {
	body := map[string]any{"model": model, "messages": messages}
	switch opts.Thinking {
	case "adaptive":
		body["thinking"] = map[string]any{"type": "adaptive"}
	case "enabled":
		// Los modelos que solo piensan con un presupuesto fijo: la mitad de la respuesta, y al menos lo que pide Claude.
		budget := max(ThinkingBudgetMin, maxTokens/2)
		if maxTokens <= budget {
			maxTokens = budget + ThinkingBudgetMin
		}
		body["thinking"] = map[string]any{"type": "enabled", "budget_tokens": budget}
	case "off":
		body["thinking"] = map[string]any{"type": offThinkingType(model)}
	}
	if opts.Effort != "" {
		body["output_config"] = map[string]any{"effort": opts.Effort}
	}
	body["max_tokens"] = maxTokens
	if system != "" {
		body["system"] = system
	}
	return body
}

// Complete le pide una respuesta al proveedor.
func Complete(ctx context.Context, out svc.Outbound, p Provider, baseURL, model, key string, opts Options, in CompleteRequest) (Answer, error) {
	p, baseURL = route(ctx, out, p, baseURL, model)
	messages := normalize(in.Messages)
	var (
		path string
		body map[string]any
	)
	switch p.format {
	case "anthropic":
		path = "/v1/messages"
		body = anthropicBody(model, in.MaxTokens, in.System, messages, opts)
	default:
		path = "/chat/completions"
		all := messages
		if in.System != "" {
			all = append([]Message{{Role: "system", Content: in.System}}, messages...)
		}
		body = map[string]any{"model": model, "messages": all, p.tokensField: in.MaxTokens}
		if opts.Effort != "" {
			body["reasoning_effort"] = opts.Effort
		}
	}
	resp, err := send(ctx, out, p, baseURL, path, key, body)
	if err != nil {
		return Answer{}, err
	}
	if p.format == "anthropic" {
		return anthropicText(resp, in.Whole)
	}
	return openAIText(resp, in.Whole)
}

// send manda el pedido al proveedor y devuelve el cuerpo de una respuesta 2xx, o un ProviderError
// con un mensaje para la interfaz que nunca trae la clave.
func send(ctx context.Context, out svc.Outbound, p Provider, baseURL, path, key string, body map[string]any) ([]byte, error) {
	raw, _ := json.Marshal(body)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(baseURL, "/")+path, bytes.NewReader(raw))
	if err != nil {
		return nil, &ProviderError{Message: "The connection's URL isn't valid."}
	}
	setHeaders(req, p, key)
	req.Header.Set("Content-Type", "application/json")
	status, resp, err := out.Do(ctx, req)
	if err != nil {
		var urlErr *url.Error
		if errors.As(err, &urlErr) {
			err = urlErr.Err
		}
		if errors.Is(err, svc.ErrBlockedAddress) {
			return nil, &ProviderError{Message: "This address isn't allowed."}
		}
		if errors.Is(err, context.DeadlineExceeded) || os.IsTimeout(err) {
			return nil, &ProviderError{Message: "The provider took too long to answer. Try again."}
		}
		if p.ID == "lmstudio" {
			return nil, &ProviderError{Message: "LM Studio didn't answer. Check that its local server is running and the URL is right."}
		}
		return nil, &ProviderError{Message: "The provider didn't answer. Try again."}
	}
	if status < 200 || status > 299 {
		// OpenCode contesta 403 o 429 cuando el modelo o el plan no permiten el pedido, y dice por qué.
		if p.ID == "opencode" && (status == http.StatusForbidden || status == http.StatusTooManyRequests) {
			if msg := providerMessage(resp, key); msg != "" {
				return nil, &ProviderError{Status: status, Message: "OpenCode rejected the request: " + msg}
			}
		}
		return nil, &ProviderError{Status: status, Message: statusMessage(status, resp, key)}
	}
	return resp, nil
}

// setHeaders pone los encabezados comunes y la clave en el lugar que usa cada proveedor.
func setHeaders(req *http.Request, p Provider, key string) {
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "Botear")
	if p.format == "anthropic" {
		req.Header.Set("anthropic-version", AnthropicVersion)
	}
	if key == "" {
		return
	}
	if p.format == "anthropic" {
		req.Header.Set("x-api-key", key)
	} else {
		req.Header.Set("Authorization", "Bearer "+key)
	}
}

// helpLink es una frase que termina en un enlace ("For more information, head to: https://…").
var helpLink = regexp.MustCompile(`[^.*]*https?://\S+`)

// MaxProviderMessage es lo más que se muestra del mensaje de error del proveedor.
const MaxProviderMessage = 300

// providerMessage saca el mensaje de error que mandan Anthropic y las APIs tipo OpenAI,
// en una línea, corto y sin la clave. Gemini manda el error dentro de una lista.
func providerMessage(raw []byte, key string) string {
	type failure struct {
		Error struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	var r failure
	if json.Unmarshal(raw, &r) != nil {
		var list []failure
		if json.Unmarshal(raw, &list) != nil || len(list) == 0 {
			return ""
		}
		r = list[0]
	}
	msg := strings.Join(strings.Fields(r.Error.Message), " ")
	// Si no entra, primero se van los enlaces de ayuda: Gemini los pone antes de decir qué límite se pasó.
	if utf8.RuneCountInString(msg) > MaxProviderMessage {
		if short := strings.Fields(helpLink.ReplaceAllString(msg, " ")); len(short) > 0 {
			msg = strings.Join(short, " ")
		}
	}
	if key != "" {
		msg = strings.ReplaceAll(msg, key, "…")
	}
	if utf8.RuneCountInString(msg) > MaxProviderMessage {
		msg = string([]rune(msg)[:MaxProviderMessage]) + "…"
	}
	return msg
}

// badKey dice si el proveedor rechazó la clave. Gemini contesta 400, no 401, y lo dice en el mensaje.
func badKey(status int, raw []byte) bool {
	return status == http.StatusUnauthorized || status == http.StatusForbidden ||
		(status == http.StatusBadRequest && strings.Contains(strings.ToLower(providerMessage(raw, "")), "valid api key"))
}

func statusMessage(status int, raw []byte, key string) string {
	msg := providerMessage(raw, key)
	// Un 403 con motivo puede ser del modelo, la región o los permisos de la clave.
	if status == http.StatusForbidden && msg != "" {
		return "The provider rejected the API key or its permissions: " + msg
	}
	if badKey(status, raw) {
		return "The provider rejected the API key."
	}
	// Un pedido rechazado trae el motivo, por ejemplo una opción que el modelo no acepta.
	if status == http.StatusBadRequest || status == http.StatusUnprocessableEntity {
		if msg != "" {
			return "The provider rejected the request: " + msg
		}
	}
	switch {
	case status == http.StatusNotFound:
		return "The provider doesn't know this model, or the URL is wrong."
	case status == http.StatusTooManyRequests && msg != "":
		return "The provider is limiting requests or the account has no credit: " + msg
	case status == http.StatusTooManyRequests:
		return "The provider is limiting requests or the account has no credit. Try again later."
	case status == http.StatusPaymentRequired:
		return "The provider's account has no credit."
	case status >= 400 && status < 500:
		return "The provider rejected the request. Check the model name."
	}
	return fmt.Sprintf("The provider had an error (%d). Try again later.", status)
}

func anthropicText(raw []byte, whole bool) (Answer, error) {
	var r struct {
		Content []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"content"`
		StopReason string `json:"stop_reason"`
	}
	if err := json.Unmarshal(raw, &r); err != nil {
		return Answer{}, &ProviderError{Message: "The provider's answer couldn't be read."}
	}
	cut := r.StopReason == "max_tokens"
	if r.StopReason == "refusal" {
		return Answer{}, &ProviderError{Message: "The model declined to answer."}
	}
	// Los modelos con razonamiento devuelven también bloques de tipo thinking: solo cuenta el texto.
	var text strings.Builder
	for _, block := range r.Content {
		if block.Type == "text" {
			text.WriteString(block.Text)
		}
	}
	return nonEmpty(text.String(), cut, whole)
}

func openAIText(raw []byte, whole bool) (Answer, error) {
	var r struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
			FinishReason string `json:"finish_reason"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(raw, &r); err != nil || len(r.Choices) == 0 {
		return Answer{}, &ProviderError{Message: "The provider's answer couldn't be read."}
	}
	return nonEmpty(stripThinking(r.Choices[0].Message.Content), r.Choices[0].FinishReason == "length", whole)
}

// stripThinking saca el razonamiento que algunos modelos locales escriben entre <think> y </think>.
func stripThinking(s string) string {
	for {
		start := strings.Index(s, "<think>")
		if start < 0 {
			return s
		}
		end := strings.Index(s[start:], "</think>")
		if end < 0 {
			return s[:start]
		}
		s = s[:start] + s[start+end+len("</think>"):]
	}
}

// nonEmpty devuelve el texto, o un error claro si quedó vacío. cut indica que el modelo llegó al
// máximo de tokens: pensando, puede gastarlos todos antes de responder. Una respuesta cortada se
// devuelve igual, salvo que se pida entera (whole), como el flujo que arma la IA.
func nonEmpty(s string, cut, whole bool) (Answer, error) {
	s = strings.TrimSpace(s)
	if s == "" && cut {
		return Answer{}, &ProviderError{Message: "The model used all its tokens before answering, thinking included. Raise the max tokens in the connection's advanced options."}
	}
	if cut && whole {
		return Answer{}, &ProviderError{Message: "The model reached the max tokens before finishing its answer. Raise the max tokens in the connection's advanced options."}
	}
	if s == "" {
		return Answer{}, &ProviderError{Message: "The model gave an empty answer."}
	}
	return Answer{Text: s, Cut: cut}, nil
}

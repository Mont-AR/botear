package app

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/Mont-AR/botear/pkg/svc"
)

// Valores de las opciones avanzadas.
var (
	// ThinkingModes son los modos de pensamiento que se pueden guardar (solo Claude).
	ThinkingModes = []string{"adaptive", "enabled", "off"}
	// AnthropicEfforts son los niveles de esfuerzo de Claude, de menor a mayor.
	AnthropicEfforts = []string{"low", "medium", "high", "xhigh", "max"}
	// OpenAIEfforts son los niveles que aceptan todos los modelos de OpenAI que razonan.
	OpenAIEfforts = []string{"low", "medium", "high"}
)

// Límites de las opciones avanzadas y de la lista de modelos.
const (
	MinConnectionTokens = 256
	// MaxConnectionTokens es el mismo tope que el servicio pone a quien llama.
	MaxConnectionTokens = MaxTokens
	// EnabledMinTokens es lo mínimo para pensar con presupuesto fijo: 1.024 para pensar y otro tanto para responder.
	EnabledMinTokens = 2 * ThinkingBudgetMin
	// ThinkingMinTokens es lo mínimo que se le da a una respuesta cuando la conexión pide pensar
	// y no fija el máximo, para que no gaste todo pensando.
	ThinkingMinTokens = 4096
	ModelsTimeout     = 15 * time.Second
	MaxModels         = 500
	maxModelPages     = 5
)

// versionDot es el punto entre dos números de versión, como en claude-opus-5.5.
var versionDot = regexp.MustCompile(`(\d)\.(\d)`)

// family saca el prefijo que algunas pasarelas ponen al nombre (us.anthropic.claude-…,
// anthropic/claude-…) y escribe la versión con guiones (claude-opus-5.5 es claude-opus-5-5), para
// reconocer el modelo de Claude.
func family(model string) string {
	if i := strings.Index(model, "claude-"); i >= 0 {
		return versionDot.ReplaceAllString(model[i:], "$1-$2")
	}
	return model
}

// alwaysThinks dice si el modelo de Claude no permite apagar el pensamiento. La Models API no lo
// informa, así que se sigue lo que publica Anthropic: Fable, Mythos y Opus 5.5 siempre piensan.
func alwaysThinks(model string) bool {
	model = family(model)
	return strings.HasPrefix(model, "claude-fable-") || strings.HasPrefix(model, "claude-mythos-") || strings.HasPrefix(model, "claude-opus-5-5")
}

// thinksByDefault dice si el modelo de Claude piensa cuando no se le dice nada: desde la familia 5
// (Opus 5 y 5.5, Sonnet 5 y 5.5, Haiku 5.5, Fable, Mythos). Opus 4.x, Sonnet 4.x, Haiku 4.5 y
// anteriores no. Un modelo que no se reconoce, como uno nuevo o uno de otra empresa en una
// URL compatible, se trata como uno que piensa: un tope de más no rompe nada, y quien lo necesite
// fija el máximo de tokens en la conexión.
func thinksByDefault(model string) bool {
	model = family(model)
	for _, prefix := range []string{"claude-opus-4", "claude-sonnet-4", "claude-haiku-4", "claude-3", "claude-2", "claude-instant", "claude-v"} {
		if strings.HasPrefix(model, prefix) {
			return false
		}
	}
	return true
}

// offThinkingType es cómo se apaga el pensamiento: Sonnet 5.5 no acepta "disabled" y usa
// "between_tools", que sin herramientas responde sin pensar.
func offThinkingType(model string) string {
	if strings.HasPrefix(family(model), "claude-sonnet-5-5") {
		return "between_tools"
	}
	return "disabled"
}

// reasons dice si un modelo de OpenAI razona y acepta reasoning_effort. La lista de modelos de
// OpenAI no lo informa, así que se reconoce por el nombre. Las variantes de chat de gpt-5 y los
// primeros o1 (mini y preview) no aceptan el esfuerzo.
func reasons(model string) bool {
	// Una pasarela puede anteponer el proveedor: openai/o3.
	model = model[strings.LastIndex(model, "/")+1:]
	if strings.Contains(model, "-chat") || strings.HasPrefix(model, "o1-mini") || strings.HasPrefix(model, "o1-preview") {
		return false
	}
	for _, prefix := range []string{"o1", "o3", "o4", "gpt-5"} {
		if strings.HasPrefix(model, prefix) {
			return true
		}
	}
	return false
}

// cleanOptions valida las opciones avanzadas para el proveedor y el modelo. Devuelve un mensaje
// para la interfaz, o "".
func cleanOptions(provider, model string, maxTokens int, thinking, effort string) string {
	switch {
	case maxTokens != 0 && (maxTokens < MinConnectionTokens || maxTokens > MaxConnectionTokens):
		return "The max tokens must be between 256 and 16,000, or empty to let Botear choose."
	case thinking != "" && provider != "anthropic":
		return "This provider doesn't let you set the thinking. Choose a model that thinks, or one that doesn't."
	case thinking != "" && !slices.Contains(ThinkingModes, thinking):
		return "Choose a thinking option."
	case thinking == "enabled" && maxTokens != 0 && maxTokens < EnabledMinTokens:
		return "To think, this model needs at least 2,048 tokens per answer."
	case thinking == "off" && alwaysThinks(model):
		return "This model always thinks. Lower the effort to make it think less."
	case thinking == "off" && (effort == "xhigh" || effort == "max"):
		return "A model that doesn't think can only use effort Low, Medium or High."
	}
	if effort == "" {
		return ""
	}
	switch provider {
	case "anthropic":
		if !slices.Contains(AnthropicEfforts, effort) {
			return "Choose an effort level."
		}
	case "openai":
		if !reasons(model) {
			return "This model doesn't reason, so it has no effort to set."
		}
		if !slices.Contains(OpenAIEfforts, effort) {
			return "Choose an effort level."
		}
	default:
		return "This provider doesn't let you set the effort."
	}
	return ""
}

// Model es un modelo que ofrece el proveedor, con las opciones avanzadas que admite.
type Model struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// MaxTokens es lo más que puede responder el modelo, si el proveedor lo informa.
	MaxTokens int `json:"maxTokens,omitempty"`
	// Thinking son los modos de pensamiento que se pueden elegir, además del del modelo.
	Thinking []string `json:"thinking"`
	// Efforts son los niveles de esfuerzo que acepta, de menor a mayor.
	Efforts []string `json:"efforts"`
}

// anthropicModels lee la Models API, que dice qué admite cada modelo.
func anthropicModels(raw []byte) ([]Model, bool, string, error) {
	type supported struct {
		Supported bool `json:"supported"`
	}
	var r struct {
		Data []struct {
			ID           string `json:"id"`
			DisplayName  string `json:"display_name"`
			MaxTokens    int    `json:"max_tokens"`
			Capabilities struct {
				Thinking struct {
					Supported bool `json:"supported"`
					Types     struct {
						Enabled  supported `json:"enabled"`
						Adaptive supported `json:"adaptive"`
					} `json:"types"`
				} `json:"thinking"`
				Effort map[string]json.RawMessage `json:"effort"`
			} `json:"capabilities"`
		} `json:"data"`
		HasMore bool   `json:"has_more"`
		LastID  string `json:"last_id"`
	}
	if err := json.Unmarshal(raw, &r); err != nil {
		return nil, false, "", err
	}
	out := make([]Model, 0, len(r.Data))
	for _, d := range r.Data {
		m := Model{ID: d.ID, Name: d.DisplayName, MaxTokens: d.MaxTokens, Thinking: []string{}, Efforts: []string{}}
		thinking := d.Capabilities.Thinking
		if thinking.Supported {
			switch {
			case thinking.Types.Adaptive.Supported:
				m.Thinking = append(m.Thinking, "adaptive")
			case thinking.Types.Enabled.Supported:
				m.Thinking = append(m.Thinking, "enabled")
			}
			if !alwaysThinks(d.ID) {
				m.Thinking = append(m.Thinking, "off")
			}
		}
		var effort bool
		if raw, ok := d.Capabilities.Effort["supported"]; ok && json.Unmarshal(raw, &effort) == nil && effort {
			for _, level := range AnthropicEfforts {
				var s supported
				if raw, ok := d.Capabilities.Effort[level]; ok && json.Unmarshal(raw, &s) == nil && s.Supported {
					m.Efforts = append(m.Efforts, level)
				}
			}
		}
		out = append(out, m)
	}
	return out, r.HasMore, r.LastID, nil
}

// chatModel dice si un modelo de una API tipo OpenAI sirve para chatear. OpenAI también lista
// modelos de imágenes, audio y embeddings, y LM Studio los de embeddings.
func chatModel(id string) bool {
	lower := strings.ToLower(id)
	for _, word := range []string{"embed", "tts", "whisper", "dall-e", "image", "moderation", "transcribe", "realtime", "audio", "babbage", "davinci", "sora", "rerank"} {
		if strings.Contains(lower, word) {
			return false
		}
	}
	return true
}

// otherModels son palabras de los modelos de cada proveedor que no conversan, además de las de chatModel.
var otherModels = map[string][]string{
	"gemini": {"veo", "lyria", "aqa", "-live"},
	"groq":   {"guard", "orpheus"},
}

// openRouterChat dice si un modelo de OpenRouter responde en el chat y admite herramientas, que usa
// el asistente. Los que solo corren en lotes están en la misma lista. Un dato que falta no lo descarta.
func openRouterChat(endpoints, parameters []string) bool {
	chat := len(endpoints) == 0 || slices.ContainsFunc(endpoints, func(e string) bool { return strings.HasSuffix(e, "/chat/completions") })
	return chat && (len(parameters) == 0 || slices.Contains(parameters, "tools"))
}

func openAIModels(provider string, raw []byte) ([]Model, error) {
	if provider == "opencode" {
		return openCodeModels(raw)
	}
	var r struct {
		Data []struct {
			ID         string   `json:"id"`
			Name       string   `json:"name"`
			Endpoints  []string `json:"endpoints"`
			Parameters []string `json:"supported_parameters"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &r); err != nil {
		return nil, err
	}
	out := make([]Model, 0, len(r.Data))
	for _, d := range r.Data {
		if d.ID == "" || !chatModel(d.ID) {
			continue
		}
		if slices.ContainsFunc(otherModels[provider], func(word string) bool { return strings.Contains(d.ID, word) }) {
			continue
		}
		m := Model{ID: d.ID, Name: d.ID, Thinking: []string{}, Efforts: []string{}}
		switch provider {
		case "gemini":
			// La lista los trae como models/gemini-…, y el chat los acepta sin el prefijo.
			m.ID = strings.TrimPrefix(d.ID, "models/")
			m.Name = m.ID
		case "openrouter":
			if !openRouterChat(d.Endpoints, d.Parameters) {
				continue
			}
			if d.Name != "" {
				m.Name = d.Name
			}
		}
		if provider == "openai" && reasons(d.ID) {
			m.Efforts = append(m.Efforts, OpenAIEfforts...)
		}
		out = append(out, m)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}

// ListModels le pide al proveedor los modelos que ofrece con esa URL y esa clave.
func ListModels(ctx context.Context, out svc.Outbound, p Provider, baseURL, key string) ([]Model, error) {
	base := strings.TrimRight(baseURL, "/")
	if p.ID == "opencode" {
		base = openCodeBase(base) + "/v1"
	}
	var all []Model
	after := ""
	for page := 0; page < maxModelPages; page++ {
		path := "/models"
		if p.format == "anthropic" {
			path = "/v1/models?limit=1000"
			if after != "" {
				path += "&after_id=" + url.QueryEscape(after)
			}
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+path, nil)
		if err != nil {
			return nil, &ProviderError{Message: "The connection's URL isn't valid."}
		}
		setHeaders(req, p, key)
		status, raw, err := out.Do(ctx, req)
		if err != nil {
			var urlErr *url.Error
			if errors.As(err, &urlErr) {
				err = urlErr.Err
			}
			switch {
			case errors.Is(err, svc.ErrBlockedAddress):
				return nil, &ProviderError{Message: "This address isn't allowed."}
			case errors.Is(err, context.DeadlineExceeded) || os.IsTimeout(err):
				return nil, &ProviderError{Message: "The provider took too long to list its models."}
			case p.ID == "lmstudio":
				return nil, &ProviderError{Message: "LM Studio didn't answer. Check that its local server is running and the URL is right."}
			}
			return nil, &ProviderError{Message: "The provider didn't answer."}
		}
		switch {
		case badKey(status, raw):
			return nil, &ProviderError{Status: status, Message: "The provider rejected the API key."}
		case status == http.StatusNotFound:
			return nil, &ProviderError{Status: status, Message: "This URL doesn't list models."}
		case status < 200 || status > 299:
			return nil, &ProviderError{Status: status, Message: "The provider didn't list its models."}
		}
		if p.format != "anthropic" {
			models, err := openAIModels(p.ID, raw)
			if err != nil {
				return nil, &ProviderError{Message: "The provider's list of models couldn't be read."}
			}
			all = models
			break
		}
		models, more, last, err := anthropicModels(raw)
		if err != nil {
			return nil, &ProviderError{Message: "The provider's list of models couldn't be read."}
		}
		all = append(all, models...)
		if !more || last == "" || len(all) >= MaxModels {
			break
		}
		after = last
	}
	if len(all) > MaxModels {
		all = all[:MaxModels]
	}
	return all, nil
}

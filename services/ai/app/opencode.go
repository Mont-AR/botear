package app

import (
	"context"
	"encoding/json"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/Mont-AR/botear/pkg/svc"
)

// OpenCode sirve modelos de varias empresas, y cada uno por una sola API: los abiertos por chat
// completions, Claude y algunos Qwen por la Messages API, y GPT, Grok y Gemini por otras que Botear
// no habla. Su catálogo, que es público, dice cuál usa cada modelo.

const (
	openCodeCatalogTTL     = time.Hour
	openCodeCatalogTimeout = 5 * time.Second
)

type openCodeModel struct {
	ID    string                     `json:"id"`
	Name  string                     `json:"name"`
	Type  string                     `json:"type"`
	API   map[string]json.RawMessage `json:"api"`
	Limit struct {
		Output int `json:"output"`
	} `json:"limit"`
	Capabilities struct {
		Tools struct {
			Supported *bool `json:"supported"`
		} `json:"tools"`
	} `json:"capabilities"`
	Cost struct {
		Text *struct {
			Input struct {
				Price float64 `json:"price"`
			} `json:"input"`
			Output struct {
				Price float64 `json:"price"`
			} `json:"output"`
		} `json:"text"`
	} `json:"cost"`
}

// format es la forma de la API del modelo, o "" si Botear no la habla.
func (m openCodeModel) format() string {
	if _, ok := m.API["chat-completions"]; ok {
		return "openai"
	}
	if _, ok := m.API["messages"]; ok {
		return "anthropic"
	}
	return ""
}

// free dice si el modelo es gratis: OpenCode solo los deja usar desde su propia app.
func (m openCodeModel) free() bool {
	return m.Cost.Text != nil && m.Cost.Text.Input.Price == 0 && m.Cost.Text.Output.Price == 0
}

// openCodeBase acepta también la dirección anterior del servicio (…/zen/v1).
func openCodeBase(baseURL string) string {
	base := strings.TrimRight(baseURL, "/")
	if root, ok := strings.CutSuffix(base, "/zen/v1"); ok {
		return root + "/inference"
	}
	return base
}

func parseOpenCode(raw []byte) ([]openCodeModel, error) {
	var r struct {
		Data []openCodeModel `json:"data"`
	}
	err := json.Unmarshal(raw, &r)
	return r.Data, err
}

// openCodeModels son los modelos que Botear puede usar: los de texto, pagos, con una API que
// conoce y con herramientas, que usa el asistente.
func openCodeModels(raw []byte) ([]Model, error) {
	list, err := parseOpenCode(raw)
	if err != nil {
		return nil, err
	}
	out := []Model{}
	for _, m := range list {
		tools := m.Capabilities.Tools.Supported
		if m.ID == "" || m.Type != "chat" || m.format() == "" || m.free() || (tools != nil && !*tools) {
			continue
		}
		name := m.Name
		if name == "" {
			name = m.ID
		}
		out = append(out, Model{ID: m.ID, Name: name, MaxTokens: m.Limit.Output, Thinking: []string{}, Efforts: []string{}})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}

type openCodeCatalog struct {
	at     time.Time
	models map[string]openCodeModel
}

// openCodeCatalogs guarda el último catálogo de cada dirección, para no pedirlo en cada mensaje.
var openCodeCatalogs sync.Map

// openCodeFind busca un modelo en el catálogo. No manda la clave: el catálogo es público.
func openCodeFind(ctx context.Context, out svc.Outbound, base, model string) (openCodeModel, bool) {
	saved, _ := openCodeCatalogs.Load(base)
	catalog, _ := saved.(openCodeCatalog)
	if time.Since(catalog.at) > openCodeCatalogTTL {
		ctx, cancel := context.WithTimeout(ctx, openCodeCatalogTimeout)
		defer cancel()
		if req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/v1/models", nil); err == nil {
			req.Header.Set("Accept", "application/json")
			req.Header.Set("User-Agent", "Botear")
			if status, raw, err := out.Do(ctx, req); err == nil && status == http.StatusOK {
				if list, err := parseOpenCode(raw); err == nil && len(list) > 0 {
					catalog = openCodeCatalog{at: time.Now(), models: make(map[string]openCodeModel, len(list))}
					for _, m := range list {
						catalog.models[m.ID] = m
					}
					openCodeCatalogs.Store(base, catalog)
				}
			}
		}
	}
	// Si no se pudo leer de nuevo, sirve el anterior: un modelo no cambia de API.
	m, ok := catalog.models[model]
	return m, ok
}

// route dice con qué forma y a qué dirección se le habla al modelo. Solo cambia en OpenCode; en los
// demás proveedores las dos cosas son fijas.
func route(ctx context.Context, out svc.Outbound, p Provider, baseURL, model string) (Provider, string, error) {
	if p.ID != "opencode" {
		return p, baseURL, nil
	}
	base := openCodeBase(baseURL)
	m, found := openCodeFind(ctx, out, base, model)
	switch {
	case found && m.format() == "":
		return p, "", &ProviderError{Message: "Botear can't use this OpenCode model yet. Choose one from the list."}
	case found && m.free():
		return p, "", &ProviderError{Message: "OpenCode's free models only work in its own app. Choose a paid model."}
	case found:
		p.format = m.format()
	case strings.HasPrefix(model, "claude-"):
		// Sin el catálogo se decide por el nombre.
		p.format = "anthropic"
	}
	if p.format == "anthropic" {
		return p, base + "/anthropic", nil
	}
	return p, base + "/openai/v1", nil
}

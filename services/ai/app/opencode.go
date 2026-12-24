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

// OpenCode sirve modelos de varias empresas, cada uno con su API. Su catálogo, que es público, dice
// cuál: a los de la Messages API (Claude y algunos Qwen) se les habla así, y a los demás por chat
// completions, que OpenCode traduce si el modelo usa otra.

const (
	openCodeCatalogTTL     = time.Hour
	openCodeCatalogTimeout = 5 * time.Second
)

type openCodeModel struct {
	ID    string                     `json:"id"`
	Name  string                     `json:"name"`
	API   map[string]json.RawMessage `json:"api"`
	Limit struct {
		Output int `json:"output"`
	} `json:"limit"`
}

// format es la forma con la que se le habla al modelo.
func (m openCodeModel) format() string {
	_, chat := m.API["chat-completions"]
	if _, ok := m.API["messages"]; ok && !chat {
		return "anthropic"
	}
	return "openai"
}

// openCodeURLs son las direcciones de la lista de modelos, de chat completions y de la Messages API,
// sin el final que agrega cada pedido. La dirección …/zen/v1 sirve las tres juntas.
func openCodeURLs(baseURL string) (models, openai, anthropic string) {
	base := strings.TrimRight(baseURL, "/")
	if root, ok := strings.CutSuffix(base, "/zen/v1"); ok {
		return base, base, root + "/zen"
	}
	return base + "/v1", base + "/openai/v1", base + "/anthropic"
}

func parseOpenCode(raw []byte) ([]openCodeModel, error) {
	var r struct {
		Data []openCodeModel `json:"data"`
	}
	err := json.Unmarshal(raw, &r)
	return r.Data, err
}

func openCodeModels(raw []byte) ([]Model, error) {
	list, err := parseOpenCode(raw)
	if err != nil {
		return nil, err
	}
	out := []Model{}
	for _, m := range list {
		if m.ID == "" {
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
func openCodeFind(ctx context.Context, out svc.Outbound, modelsURL, model string) (openCodeModel, bool) {
	saved, _ := openCodeCatalogs.Load(modelsURL)
	catalog, _ := saved.(openCodeCatalog)
	if time.Since(catalog.at) > openCodeCatalogTTL {
		ctx, cancel := context.WithTimeout(ctx, openCodeCatalogTimeout)
		defer cancel()
		if req, err := http.NewRequestWithContext(ctx, http.MethodGet, modelsURL+"/models", nil); err == nil {
			req.Header.Set("Accept", "application/json")
			req.Header.Set("User-Agent", "Botear")
			if status, raw, err := out.Do(ctx, req); err == nil && status == http.StatusOK {
				if list, err := parseOpenCode(raw); err == nil && len(list) > 0 {
					catalog = openCodeCatalog{at: time.Now(), models: make(map[string]openCodeModel, len(list))}
					for _, m := range list {
						catalog.models[m.ID] = m
					}
					openCodeCatalogs.Store(modelsURL, catalog)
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
func route(ctx context.Context, out svc.Outbound, p Provider, baseURL, model string) (Provider, string) {
	if p.ID != "opencode" {
		return p, baseURL
	}
	modelsURL, openai, anthropic := openCodeURLs(baseURL)
	if m, ok := openCodeFind(ctx, out, modelsURL, model); ok {
		p.format = m.format()
	} else if strings.HasPrefix(model, "claude-") {
		// Sin el catálogo se decide por el nombre.
		p.format = "anthropic"
	}
	if p.format == "anthropic" {
		return p, anthropic
	}
	return p, openai
}

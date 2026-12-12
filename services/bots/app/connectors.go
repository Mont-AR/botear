package app

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"sync"

	"github.com/Mont-AR/botear/pkg/svc"
)

// Field es un campo de configuración del manifiesto de un conector.
type Field struct {
	Key       string `json:"key"`
	Label     string `json:"label"`
	Help      string `json:"help,omitempty"`
	Secret    bool   `json:"secret,omitempty"`
	Required  bool   `json:"required,omitempty"`
	Generated bool   `json:"generated,omitempty"`
}

// Manifest es lo que devuelve GET /v1/manifest de un conector (contracts/channel/v1.md).
type Manifest struct {
	ContractVersion int            `json:"contractVersion"`
	ID              string         `json:"id"`
	Name            string         `json:"name"`
	Version         string         `json:"version"`
	Config          []Field        `json:"config"`
	Capabilities    map[string]any `json:"capabilities"`
}

// Registry son los conectores instalados. Sumar un canal es sumar su conector acá.
type Registry struct {
	clients map[string]*svc.Client
	order   []string
	mu      sync.Mutex
	cache   map[string]Manifest
}

// ParseConnectors lee BOTEAR_CONNECTORS, por ejemplo "telegram=http://connector-telegram:8082".
// Varios se separan con coma.
func ParseConnectors(spec, token string) (*Registry, error) {
	r := &Registry{clients: map[string]*svc.Client{}, cache: map[string]Manifest{}}
	for _, part := range strings.Split(spec, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		id, base, ok := strings.Cut(part, "=")
		if !ok || id == "" || base == "" {
			return nil, fmt.Errorf("conector mal escrito: %q (se espera id=url)", part)
		}
		c := svc.NewClient(strings.TrimRight(base, "/"), token)
		c.Bearer = true
		r.clients[id] = c
		r.order = append(r.order, id)
	}
	return r, nil
}

// Client devuelve el cliente de un conector, o nil si no está instalado.
func (r *Registry) Client(id string) *svc.Client { return r.clients[id] }

// URL devuelve la URL base de un conector.
func (r *Registry) URL(id string) string {
	if c := r.clients[id]; c != nil {
		return c.BaseURL
	}
	return ""
}

// Manifest pide el manifiesto y lo guarda en memoria. Si el conector no responde, no se guarda.
func (r *Registry) Manifest(ctx context.Context, id string) (Manifest, error) {
	r.mu.Lock()
	m, ok := r.cache[id]
	r.mu.Unlock()
	if ok {
		return m, nil
	}
	c := r.clients[id]
	if c == nil {
		return Manifest{}, &svc.CallError{Status: http.StatusBadRequest, Code: svc.CodeInvalid, Message: "Choose a service."}
	}
	if err := c.Do(ctx, http.MethodGet, "/v1/manifest", nil, nil, &m); err != nil {
		return Manifest{}, &svc.CallError{Status: http.StatusBadGateway, Code: svc.CodeUnavailable, Message: "The " + id + " connector is not available."}
	}
	if m.ID != id || m.ContractVersion != 1 {
		return Manifest{}, &svc.CallError{Status: http.StatusBadGateway, Code: svc.CodeUnavailable, Message: "The " + id + " connector does not follow channel contract v1."}
	}
	r.mu.Lock()
	r.cache[id] = m
	r.mu.Unlock()
	return m, nil
}

// All devuelve los manifiestos de los conectores que responden.
func (r *Registry) All(ctx context.Context) []Manifest {
	out := []Manifest{}
	for _, id := range r.order {
		if m, err := r.Manifest(ctx, id); err == nil {
			out = append(out, m)
		}
	}
	return out
}

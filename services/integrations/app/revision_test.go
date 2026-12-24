package app

import (
	"strings"
	"testing"
)

// Solo el dueño cambia conexiones y cada organización ve las suyas.
func TestConexionesDelDueno(t *testing.T) {
	h := newHarness(t)
	c := h.create("https://api.example.com", "Authorization", "s")
	if _, body := h.do("GET", "/internal/orgs/o2/api-connections", nil, nil, nil); strings.Contains(body, c.ID) {
		t.Errorf("o2 ve la conexión de o1: %s", body)
	}
	if _, body := h.do("GET", "/internal/orgs/o1/api-connections", nil, nil, nil); !strings.Contains(body, c.ID) {
		t.Errorf("o1 no ve su conexión: %s", body)
	}
	for _, x := range []struct {
		method, path string
		body         any
	}{{"PUT", "", map[string]string{"name": "X"}}, {"PUT", "/endpoints", map[string]any{"endpoints": []any{}}}, {"DELETE", "", nil}} {
		if code, _ := h.do(x.method, "/v1/api-connections/"+c.ID+x.path, agent, x.body, nil); code != 403 {
			t.Errorf("%s %s como agente: %d", x.method, x.path, code)
		}
	}
}

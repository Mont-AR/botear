package app

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// Casos de la revisión adversaria de todo el proyecto.

func TestLlamadasDeUnaConexion(t *testing.T) {
	h := newHarness(t)
	var rutas []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rutas = append(rutas, r.RequestURI)
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"id":1234567890123456789}`)
	}))
	defer srv.Close()
	c := h.create(srv.URL+"/publico", "Authorization", "Bearer s3")
	call := func(path string) (int, string) {
		return h.do("POST", "/internal/orgs/o1/api-connections/"+c.ID+"/call", nil, map[string]any{"method": "GET", "path": path}, nil)
	}
	if code, out := call("/%2e%2e/admin"); code != 400 || len(rutas) != 0 {
		t.Errorf("salió de la ruta base: %d %v %s", code, rutas, out)
	}
	if _, out := call("/pedido"); !strings.Contains(out, "1234567890123456789") {
		t.Errorf("el id llegó cambiado: %s", out)
	}
}

func TestConexionConCaracterNulo(t *testing.T) {
	h := newHarness(t)
	if code, out := h.do("POST", "/v1/api-connections", owner, map[string]string{"name": "a\x00b", "baseUrl": "https://api.example.com"}, nil); code >= 500 {
		t.Errorf("%d %s", code, out)
	}
}

func TestDosPersonasCambianLosEndpoints(t *testing.T) {
	h := newHarness(t)
	c := h.create("https://api.example.com", "", "")
	path := "/v1/api-connections/" + c.ID + "/endpoints"
	list := func(p string) []map[string]any {
		return []map[string]any{{"method": "GET", "path": p, "source": "manual", "response": nil}}
	}
	var saved Connection
	if code, out := h.do("PUT", path, owner, map[string]any{"endpoints": list("/uno"), "version": c.EndpointsVersion}, &saved); code != 200 || saved.EndpointsVersion == c.EndpointsVersion {
		t.Fatalf("guardar: %d %s", code, out)
	}
	if code, _ := h.do("PUT", path, owner, map[string]any{"endpoints": list("/dos"), "version": c.EndpointsVersion}, nil); code != 409 {
		t.Errorf("pisó lo que agregó otra persona: %d", code)
	}
	if code, _ := h.do("PUT", path, owner, map[string]any{"endpoints": list("/dos"), "version": saved.EndpointsVersion}, nil); code != 200 {
		t.Errorf("con la versión nueva: %d", code)
	}
}

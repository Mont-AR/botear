package app

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

const testOpenAPI = `{"openapi":"3.0.0","paths":{"/properties":{"get":{"summary":"List"}}}}`

func TestCandidatosOpenAPI(t *testing.T) {
	got := OpenAPICandidates("https://api.example.com/api/v2/")
	if got[0] != "https://api.example.com/api/v2" || got[1] != "https://api.example.com/api/v2/openapi.json" {
		t.Fatalf("primeras: %v", got[:2])
	}
	want := map[string]bool{"https://api.example.com/openapi.json": false, "https://api.example.com/v3/api-docs": false}
	for _, c := range got {
		if _, ok := want[c]; ok {
			want[c] = true
		}
	}
	for c, seen := range want {
		if !seen {
			t.Errorf("falta %s", c)
		}
	}
	if got := OpenAPICandidates("https://x.example/openapi.json"); len(got) != 1 {
		t.Fatalf("un archivo se prueba solo: %v", got)
	}
	if got := OpenAPICandidates("https://x.example"); len(got) != 1+len(openAPIPaths) {
		t.Fatalf("sin ruta base no repite la raíz: %v", got)
	}
}

func TestBuscarOpenAPI(t *testing.T) {
	var sawKey string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/openapi.json":
			sawKey = r.Header.Get("X-Key")
			w.Write([]byte(testOpenAPI))
		case "/api/v2":
			w.Write([]byte(`{"pokemon":"https://x/api/v2/pokemon/"}`))
		case "/yaml/openapi.yaml":
			w.Write([]byte("# doc\nopenapi: 3.0.0\npaths: {}\n"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	h := newHarness(t)

	// Con la URL base de la conexión, lo encuentra en la raíz del servidor y le manda la clave.
	c := h.create(server.URL+"/api/v2", "X-Key", "s3cret")
	var found struct{ URL, Document string }
	if code, body := h.do("POST", "/v1/api-connections/"+c.ID+"/openapi", owner, map[string]string{}, &found); code != 200 {
		t.Fatalf("buscar: %d %s", code, body)
	}
	if found.URL != server.URL+"/openapi.json" || found.Document != testOpenAPI || sawKey != "s3cret" {
		t.Fatalf("encontrado: %+v clave %q", found, sawKey)
	}

	// Una API sin documento, como la base de PokeAPI: lo dice claro.
	bare := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v2" {
			w.Write([]byte(`{"pokemon":"https://x/api/v2/pokemon/"}`))
			return
		}
		http.NotFound(w, r)
	}))
	defer bare.Close()
	plain := h.create(bare.URL+"/api/v2", "", "")
	code, body := h.do("POST", "/v1/api-connections/"+plain.ID+"/openapi", owner, map[string]string{}, nil)
	if code != 404 || !strings.Contains(body, "No OpenAPI document found") || !strings.Contains(body, "tried 19") {
		t.Fatalf("sin documento: %d %s", code, body)
	}

	// La clave no viaja a otro servidor.
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sawKey = r.Header.Get("X-Key")
		w.Write([]byte(testOpenAPI))
	}))
	defer other.Close()
	if code, body := h.do("POST", "/v1/api-connections/"+c.ID+"/openapi", owner, map[string]string{"url": other.URL + "/openapi.json"}, &found); code != 200 || sawKey != "" {
		t.Fatalf("otro servidor: %d %s clave %q", code, body, sawKey)
	}

	// YAML: avisa que lo halló pero que se pega como JSON.
	code, body = h.do("POST", "/v1/api-connections/"+plain.ID+"/openapi", owner, map[string]string{"url": server.URL + "/yaml/openapi.yaml"}, nil)
	if code != 422 || !strings.Contains(body, "YAML") {
		t.Fatalf("yaml: %d %s", code, body)
	}

	// Solo el dueño, y con las mismas reglas de URL.
	if code, _ := h.do("POST", "/v1/api-connections/"+c.ID+"/openapi", agent, map[string]string{}, nil); code != 403 {
		t.Fatalf("agente: %d", code)
	}
	if code, _ := h.do("POST", "/v1/api-connections/"+c.ID+"/openapi", owner, map[string]string{"url": "ftp://x"}, nil); code != 400 {
		t.Fatalf("url inválida: %d", code)
	}
}

func TestBaseNoEsElDocumento(t *testing.T) {
	h := newHarness(t)
	code, body := h.do("POST", "/v1/api-connections", owner, map[string]string{"name": "CRM", "baseUrl": "https://crm.example/openapi.json"}, nil)
	if code != 400 || !strings.Contains(body, "base URL") {
		t.Fatalf("base con documento: %d %s", code, body)
	}
}

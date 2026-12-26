package app

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/Mont-AR/botear/pkg/svc"
)

const geminiQuota = `[{"error":{"code":429,"message":"You exceeded your current quota, please check your plan and billing details. For more information on this error, head to: https://ai.google.dev/gemini-api/docs/rate-limits. To monitor your current usage, head to: https://ai.dev/rate-limit. \n* Quota exceeded for metric: generativelanguage.googleapis.com/generate_content_free_tier_requests, limit: 0, model: gemini-x\nPlease retry in 39s.","status":"RESOURCE_EXHAUSTED"}}]`

func TestMotivoDelLimiteDeUso(t *testing.T) {
	got := statusMessage(429, []byte(geminiQuota), "k")
	for _, want := range []string{"limiting requests", "limit: 0, model: gemini-x", "retry in 39s"} {
		if !strings.Contains(got, want) {
			t.Errorf("falta %q en %q", want, got)
		}
	}
	if strings.Contains(got, "https://") || utf8.RuneCountInString(got) > MaxProviderMessage+100 {
		t.Errorf("mensaje largo o con enlaces: %q", got)
	}
	if got := statusMessage(429, []byte(`{"error":{"message":"Rate limit for key sk-secreta"}}`), "sk-secreta"); !strings.Contains(got, "Rate limit for key …") || strings.Contains(got, "sk-secreta") {
		t.Errorf("clave en el motivo: %q", got)
	}
	if got := statusMessage(429, []byte(`no es json`), "k"); !strings.HasSuffix(got, "Try again later.") {
		t.Errorf("sin motivo: %q", got)
	}
}

func TestMotivoDelRechazoDePermisos(t *testing.T) {
	if got := statusMessage(403, []byte(`{"error":{"message":"This model isn't available in your region"}}`), "k"); !strings.Contains(got, "in your region") {
		t.Errorf("con motivo: %q", got)
	}
	for _, status := range []int{401, 403} {
		if got := statusMessage(status, nil, "k"); got != "The provider rejected the API key." {
			t.Errorf("%d sin motivo: %q", status, got)
		}
	}
}

func TestProbarSinGuardar(t *testing.T) {
	h := newHarness(t)
	fake := &fakeProviders{}
	srv := fake.server(t)
	const path = "/v1/ai-connections/test"
	in := map[string]any{"name": "Nueva", "provider": "openai", "model": "gpt", "baseUrl": srv.URL + "/v1", "secret": "sk-nueva"}
	with := func(changes map[string]any) map[string]any {
		out := map[string]any{}
		for k, v := range in {
			out[k] = v
		}
		for k, v := range changes {
			out[k] = v
		}
		return out
	}

	var ok struct{ Reply string }
	if code, body := h.do("POST", path, owner, in, &ok); code != 200 || ok.Reply == "" || fake.auth != "Bearer sk-nueva" {
		t.Fatalf("probar: %d %s %s", code, body, fake.auth)
	}
	var list struct{ Connections []Connection }
	if h.do("GET", "/v1/ai-connections", owner, nil, &list); len(list.Connections) != 0 {
		t.Fatalf("la prueba guardó la conexión: %+v", list)
	}
	if code, _ := h.do("POST", path, agent, in, nil); code != 403 {
		t.Fatalf("un agente probó: %d", code)
	}
	for name, bad := range map[string]map[string]any{
		"sin nombre": with(map[string]any{"name": " "}),
		"sin modelo": with(map[string]any{"model": ""}),
		"sin clave":  with(map[string]any{"secret": ""}),
		"proveedor":  with(map[string]any{"provider": "otro"}),
		"opciones":   with(map[string]any{"maxTokens": 5}),
		"url":        with(map[string]any{"baseUrl": "ftp://x"}),
	} {
		if code, body := h.do("POST", path, owner, bad, nil); code != 400 {
			t.Errorf("%s: %d %s", name, code, body)
		}
	}

	// Al editar se usa la clave guardada, solo con el mismo proveedor y la misma URL.
	saved := h.create(map[string]string{"name": "GPT", "provider": "openai", "model": "gpt", "baseUrl": srv.URL + "/v1", "secret": "sk-guardada"})
	edit := with(map[string]any{"id": saved.ID, "secret": ""})
	if code, body := h.do("POST", path, owner, edit, nil); code != 200 || fake.auth != "Bearer sk-guardada" {
		t.Fatalf("con la clave guardada: %d %s %s", code, body, fake.auth)
	}
	fake.auth = "nadie llamó"
	for name, changes := range map[string]map[string]any{
		"otra URL":       {"baseUrl": srv.URL + "/otra"},
		"otro proveedor": {"provider": "groq"},
	} {
		changes["id"], changes["secret"] = saved.ID, ""
		if code, body := h.do("POST", path, owner, with(changes), nil); code != 400 || !strings.Contains(body, "API key again") {
			t.Errorf("%s: %d %s", name, code, body)
		}
		delete(changes, "id")
		if code, _ := h.do("PUT", "/v1/ai-connections/"+saved.ID, owner, with(changes), nil); code != 400 {
			t.Errorf("guardar con %s: %d", name, code)
		}
	}
	if fake.auth != "nadie llamó" {
		t.Fatalf("la clave guardada salió a otro lado: %s", fake.auth)
	}
	other := *owner
	other.OrgID = "o2"
	if code, _ := h.do("POST", path, &other, edit, nil); code != 404 {
		t.Fatalf("otra organización usó la conexión: %d", code)
	}

	// La red interna sigue bloqueada, también para lo que no se guardó.
	h.app.Outbound = svc.Outbound{}
	if code, _ := h.do("POST", path, owner, in, nil); code == 200 {
		t.Fatal("probó una dirección local en la nube")
	}
}

func TestLaPruebaMuestraElMotivo(t *testing.T) {
	h := newHarness(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(429)
		_, _ = w.Write([]byte(geminiQuota))
	}))
	t.Cleanup(srv.Close)
	code, body := h.do("POST", "/v1/ai-connections/test", owner, map[string]string{"name": "G", "provider": "gemini", "model": "gemini-x", "baseUrl": srv.URL, "secret": "k"}, nil)
	// 502 y 504 no sirven: Cloudflare les cambia el cuerpo.
	if code != 424 || !strings.Contains(body, `"upstream"`) || !strings.Contains(body, "limit: 0") {
		t.Fatalf("%d %s", code, body)
	}
}

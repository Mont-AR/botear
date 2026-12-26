package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Mont-AR/botear/services/engine/flow"
)

const apiFlow = `{"schemaVersion":1,"start":"inicio","nodes":{
  "inicio":{"message":"Hola","options":[{"label":"Turnos","next":"api"}],"position":{"x":0,"y":0}},
  "api":{"kind":"api","connectionId":"api_1","method":"GET","path":"/turnos","saveAs":"t","listPath":"turnos","itemTemplate":"{{hora}}","maxItems":3,"onSuccess":"lista","onEmpty":"nada","onError":"fallo","position":{"x":0,"y":0}},
  "lista":{"message":"Hay: {{t.list}}","options":[],"position":{"x":0,"y":0}},
  "nada":{"message":"No hay","options":[],"position":{"x":0,"y":0}},
  "fallo":{"message":"Falló","options":[],"position":{"x":0,"y":0}}}}`

func TestLive(t *testing.T) {
	fail := false
	var gotToken, gotPath string
	integrations := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotToken, gotPath = r.Header.Get("X-Botear-Internal-Token"), r.URL.Path
		if fail {
			w.WriteHeader(http.StatusFailedDependency)
			_, _ = w.Write([]byte(`{"error":{"code":"upstream","message":"The API didn't answer."}}`))
			return
		}
		_, _ = w.Write([]byte(`{"status":200,"response":{"turnos":[{"hora":"10:00"},{"hora":"11:00"}]}}`))
	}))
	defer integrations.Close()
	h := New(&Remote{IntegrationsURL: integrations.URL, InternalToken: "tok"})
	step := func() map[string]any {
		body := `{"flow":` + apiFlow + `,"state":{"nodeId":"inicio"},"input":"1","apiMode":"live","orgId":"o1"}`
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/v1/flows/step", strings.NewReader(body)))
		var out map[string]any
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		return out
	}
	out := step()
	if r := out["replies"].([]any)[0].(string); r != "Hay: 10:00\n\n11:00" {
		t.Fatalf("respuesta: %q", r)
	}
	if gotToken != "tok" || gotPath != "/internal/orgs/o1/api-connections/api_1/call" {
		t.Fatalf("pedido: %q %q", gotToken, gotPath)
	}
	fail = true
	if r := step()["replies"].([]any)[0].(string); r != "Falló" {
		t.Fatalf("con error: %q", r)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/v1/flows/step", strings.NewReader(`{"flow":`+apiFlow+`,"apiMode":"live"}`)))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("live sin orgId: %d", rec.Code)
	}
}

const aiFlow = `{"schemaVersion":1,"start":"ia","nodes":{
  "ia":{"kind":"ai","connectionId":"ai_1","message":"Hola","knowledge":"Abrimos de 9 a 18.","options":[],"onError":"fallo","position":{"x":0,"y":0}},
  "fallo":{"message":"Falló","options":[],"position":{"x":0,"y":0}}}}`

func TestLiveAI(t *testing.T) {
	fail := false
	var gotPath string
	var got struct {
		System    string
		Messages  []map[string]string
		MaxTokens int
	}
	ai := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		_ = json.NewDecoder(r.Body).Decode(&got)
		if fail {
			w.WriteHeader(http.StatusFailedDependency)
			_, _ = w.Write([]byte(`{"error":{"code":"upstream","message":"The provider rejected the API key."}}`))
			return
		}
		_, _ = w.Write([]byte(`{"text":"De 9 a 18."}`))
	}))
	defer ai.Close()
	h := New(&Remote{AIURL: ai.URL, InternalToken: "tok"})
	step := func(body string) (int, map[string]any) {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/v1/flows/step", strings.NewReader(body)))
		var out map[string]any
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		return rec.Code, out
	}
	body := `{"flow":` + aiFlow + `,"state":{"nodeId":"ia"},"input":"¿Horario?","aiMode":"live","orgId":"o1"}`
	_, out := step(body)
	if r := out["replies"].([]any)[0].(string); r != "De 9 a 18." {
		t.Fatalf("respuesta: %q", r)
	}
	if gotPath != "/internal/orgs/o1/ai-connections/ai_1/complete" || !strings.Contains(got.System, "Abrimos de 9 a 18.") ||
		len(got.Messages) != 1 || got.Messages[0]["content"] != "¿Horario?" || got.MaxTokens == 0 {
		t.Fatalf("pedido: %s %+v", gotPath, got)
	}
	fail = true
	_, out = step(body)
	if r := out["replies"].([]any)[0].(string); r != "Falló" || !strings.Contains(out["trace"].([]any)[0].(string), "rejected the API key") {
		t.Fatalf("con error: %+v", out)
	}
	if code, _ := step(`{"flow":` + aiFlow + `,"aiMode":"live"}`); code != http.StatusBadRequest {
		t.Fatalf("live sin orgId: %d", code)
	}
	if code, _ := step(`{"flow":` + aiFlow + `,"aiMode":"otro"}`); code != http.StatusBadRequest {
		t.Fatalf("modo desconocido: %d", code)
	}
}

func TestRespuestaCortada(t *testing.T) {
	ai := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"text":"Abrimos de lunes a vier","cut":true}`))
	}))
	defer ai.Close()
	a := liveAssistant{remote: &Remote{AIURL: ai.URL, InternalToken: "t"}, orgID: "o1"}
	text, note, err := a.Complete(t.Context(), flow.AIRequest{ConnectionID: "ai_1", MaxTokens: 10})
	if err != nil || text != "Abrimos de lunes a vier" || !strings.Contains(note, "cut at the max tokens") {
		t.Fatalf("respuesta cortada: %q %q %v", text, note, err)
	}
}

package app

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/Mont-AR/botear/pkg/svc"
)

type assistantReply struct {
	Reply      string          `json:"reply"`
	Name       string          `json:"name"`
	Definition json.RawMessage `json:"definition"`
	Issues     []Issue         `json:"issues"`
}

func user(text string) []AIMessage { return []AIMessage{{Role: "user", Content: text}} }

func TestAsistenteCorrigeUnaVez(t *testing.T) {
	h := newHarness(t)
	var calls []AIRequest
	h.app.Complete = func(_ context.Context, org, conn string, req AIRequest) (string, error) {
		if org != "o1" || conn != "ai_ok" {
			t.Fatalf("conexión: %s %s", org, conn)
		}
		if !req.Whole {
			t.Fatal("el flujo se pide entero: uno cortado no sirve")
		}
		calls = append(calls, req)
		if len(calls) == 1 {
			// Un paso vacío: el motor lo marca y se pide la corrección.
			return "```json\n" + `{"reply":"Listo","name":"Pizzería","flow":{"start":"inicio","nodes":{
				"inicio":{"message":"Hola","options":[{"label":"Menú","next":"menu"}]},
				"menu":{"message":""}}}}` + "\n```", nil
		}
		return `{"reply":"Corregido","name":"Pizzería","flow":{"start":"inicio","nodes":{
			"inicio":{"message":"Hola","options":[{"label":"Menú","next":"menu"},{"label":"Consultas","next":"ia"}]},
			"menu":{"message":"Muzza y napo"},
			"ia":{"kind":"ai","connectionId":"otra","message":"Preguntá","options":[],"onError":"menu"}}}}`, nil
	}
	var out assistantReply
	code := h.do("POST", "/v1/flows/assistant", owner, map[string]any{"connectionId": "ai_ok", "messages": user("Una pizzería")}, &out)
	if code != 200 || out.Reply != "Corregido" || out.Name != "Pizzería" || len(out.Issues) != 0 {
		t.Fatalf("respuesta: %d %+v", code, out)
	}
	if len(calls) != 2 || calls[0].MaxTokens != AssistantMaxTokens || calls[0].TimeoutSeconds == 0 {
		t.Fatalf("llamadas: %+v", calls)
	}
	fix := calls[1].Messages
	if len(fix) != 3 || fix[1].Role != "assistant" || !strings.Contains(fix[2].Content, `step "menu": Write a message.`) {
		t.Fatalf("corrección: %+v", fix)
	}
	if !strings.Contains(calls[0].System, "<flow_format>") || strings.Contains(calls[0].System, "<current_flow>") {
		t.Fatal("prompt del sistema sin formato o con un borrador que no existe")
	}
	var def struct {
		SchemaVersion int `json:"schemaVersion"`
		Nodes         map[string]struct {
			ConnectionID string          `json:"connectionId"`
			Options      json.RawMessage `json:"options"`
			Position     struct{ X, Y int }
		} `json:"nodes"`
	}
	if err := json.Unmarshal(out.Definition, &def); err != nil {
		t.Fatal(err)
	}
	if def.SchemaVersion != 1 || def.Nodes["ia"].ConnectionID != "ai_ok" || string(def.Nodes["menu"].Options) != "[]" {
		t.Fatalf("borrador: %s", out.Definition)
	}
	if def.Nodes["inicio"].Position.X != 0 || def.Nodes["menu"].Position.X != 340 || def.Nodes["ia"].Position.Y != 200 {
		t.Fatalf("posiciones: %s", out.Definition)
	}
}

func TestAsistentePreguntaYConservaBorrador(t *testing.T) {
	h := newHarness(t)
	var system string
	calls := 0
	h.app.Complete = func(_ context.Context, _, _ string, req AIRequest) (string, error) {
		calls++
		system = req.System
		return "¿Qué horario tienen?", nil
	}
	var compact bytes.Buffer
	_ = json.Compact(&compact, []byte(DefaultDefinition))
	draft := json.RawMessage(compact.Bytes())
	msgs := []AIMessage{{Role: "user", Content: "Una pizzería"}, {Role: "assistant", Content: "Listo"}, {Role: "user", Content: "Agregá horarios"}}
	var out assistantReply
	if code := h.do("POST", "/v1/flows/assistant", owner, map[string]any{"connectionId": "ai_ok", "messages": msgs, "definition": draft}, &out); code != 200 {
		t.Fatalf("pregunta: %d", code)
	}
	// Texto sin el formato: se pide una vez más y queda el borrador anterior con la respuesta.
	if calls != 2 || out.Reply != "¿Qué horario tienen?" || string(out.Definition) != string(draft) || out.Issues == nil {
		t.Fatalf("respuesta: %d %+v", calls, out)
	}
	if !strings.Contains(system, "<current_flow>") || !strings.Contains(system, "Tell us what you need") {
		t.Fatal("el prompt no tiene el borrador")
	}
}

func TestAsistenteValidaElPedido(t *testing.T) {
	h := newHarness(t)
	h.app.Complete = func(context.Context, string, string, AIRequest) (string, error) {
		t.Fatal("no tenía que llamar a la IA")
		return "", nil
	}
	ok := map[string]any{"connectionId": "ai_ok", "messages": user("hola")}
	if code := h.do("POST", "/v1/flows/assistant", agent, ok, nil); code != 403 {
		t.Fatalf("un miembro crea con IA: %d", code)
	}
	if code := h.do("POST", "/v1/flows/assistant", other, ok, nil); code != 404 {
		t.Fatalf("conexión de otra organización: %d", code)
	}
	bad := []map[string]any{
		{"connectionId": "", "messages": user("hola")},
		{"connectionId": "ai_ok", "messages": []AIMessage{}},
		{"connectionId": "ai_ok", "messages": []AIMessage{{Role: "assistant", Content: "hola"}}},
		{"connectionId": "ai_ok", "messages": []AIMessage{{Role: "user", Content: "a"}, {Role: "assistant", Content: "b"}}},
		{"connectionId": "ai_ok", "messages": user(strings.Repeat("x", MaxAssistantMessageLength+1))},
	}
	for i, body := range bad {
		if code := h.do("POST", "/v1/flows/assistant", owner, body, nil); code != 400 {
			t.Fatalf("pedido %d: %d", i, code)
		}
	}
	h.app.Complete = nil
	if code := h.do("POST", "/v1/flows/assistant", owner, ok, nil); code != 503 {
		t.Fatalf("sin IA: %d", code)
	}
}

func TestAsistenteFallaDelProveedor(t *testing.T) {
	h := newHarness(t)
	h.app.Complete = func(context.Context, string, string, AIRequest) (string, error) {
		return "", &AIError{Message: "The AI took too long to answer."}
	}
	var out struct {
		Error struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	code := h.do("POST", "/v1/flows/assistant", owner, map[string]any{"connectionId": "ai_ok", "messages": user("hola")}, &out)
	if code != svc.StatusUpstream || out.Error.Message != "The AI took too long to answer." {
		t.Fatalf("fallo: %d %+v", code, out)
	}
}

func TestAsistenteEditaConservandoLoDelDueno(t *testing.T) {
	h := newHarness(t)
	var system string
	h.app.Complete = func(_ context.Context, _, _ string, req AIRequest) (string, error) {
		system = req.System
		// El modelo cambia el saludo, reconecta el paso de API y agrega un paso nuevo.
		return `{"reply":"Listo","name":"Otro nombre","flow":{"start":"inicio","nodes":{
			"inicio":{"message":"Buenas","options":[{"label":"Buscar","next":"buscar"},{"label":"Consultas","next":"ia"}]},
			"buscar":{"kind":"api","method":"GET","path":"/items","saveAs":"r","onSuccess":"fin","onError":"fin"},
			"ia":{"kind":"ai","connectionId":"inventada","message":"Preguntá","options":[],"onError":"fin"},
			"fin":{"message":"Gracias","options":[]}}}}`, nil
	}
	draft := json.RawMessage(`{"schemaVersion":1,"start":"inicio","nodes":{
		"inicio":{"message":"Hola","options":[{"label":"Buscar","next":"buscar"},{"label":"Consultas","next":"ia"}],"position":{"x":10,"y":20}},
		"buscar":{"kind":"api","connectionId":"api_1","method":"GET","path":"/items","body":"","saveAs":"r","listPath":"","itemTemplate":"","maxItems":3,"sampleResponse":"{\"ok\":true}","onSuccess":"inicio","onEmpty":null,"onError":"inicio","position":{"x":340,"y":0}},
		"ia":{"kind":"ai","connectionId":"ai_viejo","message":"Hola","instructions":"","knowledge":"","options":[],"onError":"inicio","position":{"x":340,"y":200}}}}`)
	var out assistantReply
	if code := h.do("POST", "/v1/flows/assistant", owner, map[string]any{"connectionId": "ai_ok", "messages": user("Cambiá el saludo y agregá un cierre"), "definition": draft}, &out); code != 200 {
		t.Fatalf("editar: %d", code)
	}
	if strings.Contains(system, "api_1") || strings.Contains(system, `"position":{`) || !strings.Contains(system, "API steps") {
		t.Fatalf("el modelo ve conexiones o posiciones, o no sabe de los pasos de API: %s", system)
	}
	var def struct {
		Nodes map[string]map[string]any `json:"nodes"`
	}
	if err := json.Unmarshal(out.Definition, &def); err != nil {
		t.Fatal(err)
	}
	pos := func(id string) [2]float64 {
		p, _ := def.Nodes[id]["position"].(map[string]any)
		x, _ := p["x"].(float64)
		y, _ := p["y"].(float64)
		return [2]float64{x, y}
	}
	if def.Nodes["inicio"]["message"] != "Buenas" || pos("inicio") != [2]float64{10, 20} || pos("buscar") != [2]float64{340, 0} || pos("ia") != [2]float64{340, 200} {
		t.Fatalf("cambios o posiciones: %s", out.Definition)
	}
	api := def.Nodes["buscar"]
	if api["connectionId"] != "api_1" || api["sampleResponse"] != `{"ok":true}` || api["maxItems"] != float64(3) || api["onSuccess"] != "fin" {
		t.Fatalf("paso de API: %v", api)
	}
	if def.Nodes["ia"]["connectionId"] != "ai_viejo" {
		t.Fatalf("paso de IA: %v", def.Nodes["ia"])
	}
	if p := pos("fin"); p == pos("buscar") || p == pos("ia") || p[0] != 680 {
		t.Fatalf("paso nuevo superpuesto: %v", p)
	}
}

func TestAsistenteArmaVueltaAlInicio(t *testing.T) {
	h := newHarness(t)
	var system string
	h.app.Complete = func(_ context.Context, _, _ string, req AIRequest) (string, error) {
		system = req.System
		return `{"reply":"Listo","name":"Menú","flow":{"start":"inicio","nodes":{
			"inicio":{"message":"Hola","options":[{"label":"Empezar de nuevo","next":"reiniciar"}]},
			"reiniciar":{"kind":"goto","mode":"restart","message":"Empezamos de cero","connectionId":"x","options":[],"saveAs":"x","handoff":true}}}}`, nil
	}
	var out assistantReply
	if code := h.do("POST", "/v1/flows/assistant", owner, map[string]any{"connectionId": "ai_ok", "messages": user("Un menú que se pueda reiniciar")}, &out); code != 200 {
		t.Fatalf("crear: %d", code)
	}
	if !strings.Contains(system, `"kind": "goto"`) {
		t.Fatal("el modelo no sabe de la vuelta al inicio")
	}
	var def struct {
		Nodes map[string]map[string]any `json:"nodes"`
	}
	if err := json.Unmarshal(out.Definition, &def); err != nil {
		t.Fatal(err)
	}
	g := def.Nodes["reiniciar"]
	if len(g) != 4 || g["mode"] != "restart" || g["message"] != "Empezamos de cero" || g["position"] == nil {
		t.Fatalf("vuelta al inicio: %v", g)
	}
}

func TestAsistenteUsaLaConexionDeRespuestas(t *testing.T) {
	h := newHarness(t)
	h.app.AIConnections = func(context.Context, string) ([]string, error) { return []string{"ai_ok", "ai_responde"}, nil }
	h.app.Complete = func(_ context.Context, _, conn string, _ AIRequest) (string, error) {
		if conn != "ai_ok" {
			t.Fatalf("armó el flujo %s", conn)
		}
		return `{"reply":"Listo","name":"X","flow":{"start":"ia","nodes":{"ia":{"kind":"ai","message":"Hola","options":[]}}}}`, nil
	}
	in := map[string]any{"connectionId": "ai_ok", "repliesConnectionId": "ai_responde", "messages": user("hola")}
	var out assistantReply
	if code := h.do("POST", "/v1/flows/assistant", owner, in, &out); code != 200 || !strings.Contains(string(out.Definition), `"connectionId":"ai_responde"`) {
		t.Fatalf("respuesta: %d %s", code, out.Definition)
	}
	in["repliesConnectionId"] = "ai_nada"
	if code := h.do("POST", "/v1/flows/assistant", owner, in, nil); code != 404 {
		t.Fatalf("conexión desconocida: %d", code)
	}
}

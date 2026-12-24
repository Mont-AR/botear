package flow

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

func aiFlow() Definition {
	return Definition{
		SchemaVersion: 1,
		Start:         "inicio",
		Nodes: map[string]Node{
			"inicio": {Message: "Hola {{nombre}}", Options: []Option{{Label: "Preguntar", Next: ref("ia")}}},
			"ia": {
				Kind: "ai", ConnectionID: "ai_1", Message: "Preguntame lo que quieras.",
				Instructions: "Sé amable.", Knowledge: "Abrimos de 9 a 18.",
				Options: []Option{{Label: "Hablar con un asesor", Next: ref("asesor")}},
				OnError: ref("falla"),
			},
			"asesor": {Message: "Ya te atiende una persona.", Handoff: true},
			"falla":  {Message: "No pude responder."},
		},
	}
}

// fakeAssistant guarda el último pedido y contesta lo que se le indique.
type fakeAssistant struct {
	reply string
	err   error
	last  AIRequest
	calls int
}

func (f *fakeAssistant) Complete(_ context.Context, req AIRequest) (string, string, error) {
	f.last = req
	f.calls++
	if f.err != nil {
		return "", "failed", f.err
	}
	return f.reply, "answered", nil
}

func aiStep(def Definition, state State, input string, a Assistant) Result {
	return Step(context.Background(), def, state, input, SampleCaller{}, a)
}

// roundTrip imita lo que pasa con el estado guardado como JSON entre mensajes.
func roundTrip(t *testing.T, s State) State {
	t.Helper()
	raw, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	var out State
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestValidateAINode(t *testing.T) {
	def := aiFlow()
	def.Nodes["inicio"] = Node{Message: "Hola", Options: []Option{{Label: "Preguntar", Next: ref("ia")}}}
	if issues := Validate(def); len(issues) != 0 {
		t.Fatalf("flujo válido con problemas: %v", messages(issues))
	}
	n := def.Nodes["ia"]
	n.ConnectionID, n.Message, n.OnError = "", " ", nil
	n.Knowledge = strings.Repeat("a", MaxKnowledgeLength+1)
	def.Nodes["ia"] = n
	got := messages(Validate(def))
	for _, want := range []string{"Choose an AI connection.", "Write the message", "information is over", "“Failed” has no next step."} {
		if !contains(got, want) {
			t.Errorf("falta %q en %v", want, got)
		}
	}
	// Un bot puede empezar directamente con la IA.
	solo := Definition{Start: "ia", Nodes: map[string]Node{
		"ia":    {Kind: "ai", ConnectionID: "ai_1", Message: "Hola", OnError: ref("falla")},
		"falla": {Message: "No pude responder."},
	}}
	if issues := Validate(solo); len(issues) != 0 {
		t.Fatalf("empezar con la IA: %v", messages(issues))
	}
}

func TestStepAI(t *testing.T) {
	def := aiFlow()
	a := &fakeAssistant{reply: "Abrimos de 9 a 18."}
	res := aiStep(def, State{NodeID: ref("inicio"), Variables: map[string]any{"nombre": "Ana"}}, "1", a)
	if nodeID(res) != "ia" || res.Replies[0] != "Preguntame lo que quieras.\n\n1. Hablar con un asesor" || a.calls != 0 {
		t.Fatalf("al llegar: %+v (%d llamadas)", res, a.calls)
	}

	res = aiStep(def, roundTrip(t, res.State), "¿A qué hora abren?", a)
	if nodeID(res) != "ia" || res.Replies[0] != "Abrimos de 9 a 18." || res.Options[0] != "Hablar con un asesor" {
		t.Fatalf("respuesta de la IA: %+v", res)
	}
	for _, want := range []string{"Sé amable.", "Abrimos de 9 a 18.", "Bot: \"Hola {{nombre}}\"", "nombre: Ana", "1. Hablar con un asesor", "OPTION"} {
		if !strings.Contains(a.last.System, want) {
			t.Errorf("el pedido no tiene %q:\n%s", want, a.last.System)
		}
	}
	if a.last.ConnectionID != "ai_1" || len(a.last.Messages) != 1 || a.last.MaxTokens != AIMaxTokens {
		t.Fatalf("pedido: %+v", a.last)
	}

	// La conversación se recuerda entre mensajes.
	a.reply = "De lunes a viernes."
	res = aiStep(def, roundTrip(t, res.State), "¿Qué días?", a)
	if len(a.last.Messages) != 3 || a.last.Messages[1] != (AIMessage{Role: "assistant", Content: "Abrimos de 9 a 18."}) {
		t.Fatalf("historial: %+v", a.last.Messages)
	}

	// El modelo elige una salida: se sigue por ahí y se olvida la conversación.
	a.reply = "OPTION 1"
	out := aiStep(def, roundTrip(t, res.State), "quiero hablar con alguien", a)
	if nodeID(out) != "asesor" || !out.Handoff || out.State.Variables[historyKey] != nil || !contains(out.Trace, "chose") {
		t.Fatalf("salida elegida por la IA: %+v", out)
	}

	// Escribir el número de la salida no llama al modelo.
	calls := a.calls
	out = aiStep(def, roundTrip(t, res.State), "1", a)
	if nodeID(out) != "asesor" || a.calls != calls {
		t.Fatalf("salida por número: %+v", out)
	}

	// Si el modelo falla, se sigue por "Failed".
	a.err = simulatedError{}
	out = aiStep(def, roundTrip(t, res.State), "hola", a)
	if nodeID(out) != "falla" || out.Replies[0] != "No pude responder." {
		t.Fatalf("con error: %+v", out)
	}
}

func TestAIHistoryLimit(t *testing.T) {
	def := aiFlow()
	a := &fakeAssistant{reply: "ok"}
	state := State{NodeID: ref("ia")}
	for i := 0; i < 10; i++ {
		state = roundTrip(t, aiStep(def, state, "pregunta "+itoa(i), a).State)
	}
	if len(a.last.Messages) != MaxAIHistory+1 || a.last.Messages[0].Role != "user" {
		t.Fatalf("historial de %d mensajes, empieza con %q", len(a.last.Messages), a.last.Messages[0].Role)
	}
}

func TestChosenOption(t *testing.T) {
	n := aiFlow().Nodes["ia"]
	for reply, want := range map[string]bool{"OPTION 1": true, " option 1. ": true, "`OPTION 1`": true, "OPTION 2": false, "OPTION 0": false, "La opción 1 es...": false} {
		if got := chosenOption(n, reply) != nil; got != want {
			t.Errorf("%q: %v", reply, got)
		}
	}
}

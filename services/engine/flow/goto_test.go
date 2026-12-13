package flow

import (
	"encoding/json"
	"testing"
)

// gotoFlow pide el nombre, ofrece volver al inicio conservándolo o empezar de cero.
func gotoFlow(mode, message string) Definition {
	return Definition{
		Start: "inicio",
		Nodes: map[string]Node{
			"inicio": {Message: "Hola {{nombre}}", Options: []Option{{Label: "Empezar", Next: s("nombre")}}},
			"nombre": {Message: "¿Cómo te llamás?", SaveAs: "nombre", FreeText: &FreeText{Next: s("menu")}},
			"menu": {Message: "Listo {{nombre}}", Options: []Option{
				{Label: "Volver", Next: s("volver")},
			}},
			"volver": {Kind: "goto", Mode: mode, Message: message},
		},
	}
}

func TestGotoFlowIsValid(t *testing.T) {
	for _, mode := range []string{GotoStart, GotoRestart} {
		if issues := Validate(gotoFlow(mode, "")); len(issues) != 0 {
			t.Fatalf("%s: issues = %v", mode, issues)
		}
	}
}

func TestGotoValidation(t *testing.T) {
	if !contains(messages(Validate(gotoFlow("", ""))), "keep the saved answers") {
		t.Fatal("expected a mode issue")
	}
	if !contains(messages(Validate(gotoFlow(GotoStart, "Chau {{apodo}}"))), "apodo") {
		t.Fatal("expected a variable issue")
	}
	withSave := gotoFlow(GotoStart, "Chau {{x}}")
	g := withSave.Nodes["volver"]
	g.SaveAs = "x"
	withSave.Nodes["volver"] = g
	if !contains(messages(Validate(withSave)), "“x”") {
		t.Fatal("a go back step saves nothing")
	}
	def := gotoFlow(GotoStart, "")
	def.Start = "volver"
	if !contains(messages(Validate(def)), "start with a message") {
		t.Fatal("a flow can't start with a go back step")
	}
	if len(Ports(def.Nodes["volver"])) != 0 {
		t.Fatal("a go back step has no exits")
	}
}

func talk(def Definition, inputs ...string) Result {
	r := step(def, State{}, "", nil)
	for _, input := range inputs {
		r = step(def, r.State, input, nil)
	}
	return r
}

func TestGotoStartKeepsSavedAnswers(t *testing.T) {
	r := talk(gotoFlow(GotoStart, "Volvemos al menú, {{nombre}}"), "1", "Ana", "1")
	if nodeID(r) != "inicio" || r.State.Variables["nombre"] != "Ana" {
		t.Fatalf("state = %+v", r.State)
	}
	if len(r.Replies) != 2 || r.Replies[0] != "Volvemos al menú, Ana" || r.Replies[1] != "Hola Ana\n\n1. Empezar" {
		t.Fatalf("replies = %q", r.Replies)
	}
	if !contains(r.Trace, "Back to start") {
		t.Fatalf("trace = %v", r.Trace)
	}
}

func TestGotoRestartClearsSavedAnswers(t *testing.T) {
	r := talk(gotoFlow(GotoRestart, "Chau {{nombre}}"), "1", "Ana", "1")
	if nodeID(r) != "inicio" || len(r.State.Variables) != 0 {
		t.Fatalf("state = %+v", r.State)
	}
	// El mensaje de la vuelta todavía ve lo guardado; el inicio ya no.
	if len(r.Replies) != 2 || r.Replies[0] != "Chau Ana" || r.Replies[1] != "Hola \n\n1. Empezar" {
		t.Fatalf("replies = %q", r.Replies)
	}
	if !contains(r.Trace, "Start over") {
		t.Fatalf("trace = %v", r.Trace)
	}
}

func TestGotoWithoutMessageSendsOnlyStart(t *testing.T) {
	r := talk(gotoFlow(GotoStart, "  "), "1", "Ana", "1")
	if len(r.Replies) != 1 || nodeID(r) != "inicio" {
		t.Fatalf("result = %+v", r)
	}
}

func TestGotoAfterAPICall(t *testing.T) {
	def := apiFlow(func(n *Node) { n.OnError = s("volver") })
	def.Nodes["volver"] = Node{Kind: "goto", Mode: GotoRestart, Message: "No pudimos buscar. Empecemos de nuevo."}
	delete(def.Nodes, "fail")
	if issues := Validate(def); len(issues) != 0 {
		t.Fatalf("issues = %v", issues)
	}
	r := run(def, ErrorCaller{})
	if nodeID(r) != def.Start || len(r.Replies) != 2 || r.Replies[0] != "No pudimos buscar. Empecemos de nuevo." {
		t.Fatalf("result = %+v", r)
	}
}

// Un flujo que cambió con conversaciones abiertas puede empezar con una vuelta: no se cuelga.
func TestGotoLoopDoesNotHang(t *testing.T) {
	def := gotoFlow(GotoStart, "Otra vez")
	def.Start = "volver"
	r := step(def, State{}, "", nil)
	if r.State.NodeID != nil || len(r.Replies) != 1 {
		t.Fatalf("result = %+v", r)
	}
}

// Si la conversación quedó en una vuelta (el flujo cambió), empieza de nuevo.
func TestStateOnGotoRestarts(t *testing.T) {
	def := gotoFlow(GotoStart, "")
	r := step(def, State{NodeID: s("volver"), Variables: map[string]any{"nombre": "Ana"}}, "hola", nil)
	if nodeID(r) != "inicio" || len(r.State.Variables) != 0 {
		t.Fatalf("result = %+v", r)
	}
}

func TestGotoRoundTripsFromJSON(t *testing.T) {
	raw := `{"start":"a","nodes":{"a":{"message":"Hola","options":[{"label":"Otra vez","next":"b"}],"position":{"x":0,"y":0}},` +
		`"b":{"kind":"goto","mode":"restart","message":"","position":{"x":340,"y":0}}}}`
	var def Definition
	if err := json.Unmarshal([]byte(raw), &def); err != nil {
		t.Fatal(err)
	}
	if !def.Nodes["b"].IsGoto() || def.Nodes["b"].Mode != GotoRestart || len(Validate(def)) != 0 {
		t.Fatalf("def = %+v, issues = %v", def, Validate(def))
	}
}

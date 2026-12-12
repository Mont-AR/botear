package flow

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

// Casos tomados de frontend/src/lib/mock/engine.test.ts, que es la especificación del motor.

func s(v string) *string { return &v }

func basic() Definition {
	return Definition{
		Start: "inicio",
		Nodes: map[string]Node{
			"inicio": {Message: "Hola", Options: []Option{
				{Label: "Horarios", Next: s("horarios")},
				{Label: "Contacto", Next: s("contacto")},
			}},
			"horarios": {Message: "De 9 a 18"},
			"contacto": {Message: "Escribinos"},
		},
	}
}

func messages(issues []Issue) []string {
	out := make([]string, len(issues))
	for i, issue := range issues {
		out[i] = issue.Message
	}
	return out
}

func contains(list []string, want string) bool {
	for _, item := range list {
		if strings.Contains(item, want) {
			return true
		}
	}
	return false
}

func step(def Definition, state State, input string, c Caller) Result {
	if c == nil {
		c = SampleCaller{}
	}
	return Step(context.Background(), def, state, input, c, SampleAssistant{})
}

func nodeID(r Result) string {
	if r.State.NodeID == nil {
		return ""
	}
	return *r.State.NodeID
}

func TestValidateAcceptsCompleteFlow(t *testing.T) {
	if issues := Validate(basic()); len(issues) != 0 {
		t.Fatalf("issues = %v", issues)
	}
}

func TestValidateRequiresStart(t *testing.T) {
	def := basic()
	def.Start = "nada"
	if issues := Validate(def); len(issues) != 1 {
		t.Fatalf("issues = %v", issues)
	}
}

func TestValidateRejectsUnknownVersion(t *testing.T) {
	def := basic()
	def.SchemaVersion = 2
	if !contains(messages(Validate(def)), "version") {
		t.Fatal("expected a version issue")
	}
	def.SchemaVersion = 1
	if issues := Validate(def); len(issues) != 0 {
		t.Fatalf("issues = %v", issues)
	}
}

func TestValidateStartNeedsOptions(t *testing.T) {
	def := basic()
	n := def.Nodes["inicio"]
	n.Options = nil
	def.Nodes["inicio"] = n
	if !contains(messages(Validate(def)), "The start message needs at least one option.") {
		t.Fatal("missing issue")
	}
}

func TestValidateOptionsWithoutTextOrReply(t *testing.T) {
	def := basic()
	n := def.Nodes["inicio"]
	n.Options = []Option{{Label: " "}, n.Options[1]}
	def.Nodes["inicio"] = n
	m := messages(Validate(def))
	if !contains(m, "Option 1 has no text.") || !contains(m, "Option 1 has no connected reply.") {
		t.Fatalf("issues = %v", m)
	}
}

func TestValidateUnreachable(t *testing.T) {
	def := basic()
	n := def.Nodes["inicio"]
	n.Options = n.Options[:1]
	def.Nodes["inicio"] = n
	issues := Validate(def)
	if len(issues) != 1 || *issues[0].NodeID != "contacto" || issues[0].Message != "This step can't be reached from the start." {
		t.Fatalf("issues = %v", issues)
	}
}

func TestValidateTooLong(t *testing.T) {
	def := basic()
	def.Nodes["horarios"] = Node{Message: strings.Repeat("x", 4001)}
	issues := Validate(def)
	if len(issues) == 0 || *issues[0].NodeID != "horarios" {
		t.Fatalf("issues = %v", issues)
	}
}

func TestStepWithoutStateSendsStart(t *testing.T) {
	r := step(basic(), State{}, "hola", nil)
	if nodeID(r) != "inicio" || r.Replies[0] != "Hola\n\n1. Horarios\n2. Contacto" {
		t.Fatalf("result = %+v", r)
	}
}

func TestStepByNumberOrText(t *testing.T) {
	if got := nodeID(step(basic(), State{NodeID: s("inicio")}, "2", nil)); got != "contacto" {
		t.Fatalf("got %q", got)
	}
	if got := nodeID(step(basic(), State{NodeID: s("inicio")}, " HORARIOS ", nil)); got != "horarios" {
		t.Fatalf("got %q", got)
	}
}

func TestStepRepeatsOnUnknownAnswer(t *testing.T) {
	r := step(basic(), State{NodeID: s("inicio")}, "quiero pizza", nil)
	if nodeID(r) != "inicio" || !strings.Contains(r.Replies[0], "1. Horarios") {
		t.Fatalf("result = %+v", r)
	}
	if got := nodeID(step(basic(), State{NodeID: s("inicio")}, "9", nil)); got != "inicio" {
		t.Fatalf("got %q", got)
	}
}

func TestStepRestartsAfterFinalOrMissingNode(t *testing.T) {
	if got := nodeID(step(basic(), State{NodeID: s("horarios")}, "gracias", nil)); got != "inicio" {
		t.Fatalf("got %q", got)
	}
	if got := nodeID(step(basic(), State{NodeID: s("borrado")}, "1", nil)); got != "inicio" {
		t.Fatalf("got %q", got)
	}
}

func TestRenderFinalNodeWithoutList(t *testing.T) {
	if got := RenderNode(basic().Nodes["horarios"], nil); got != "De 9 a 18" {
		t.Fatalf("got %q", got)
	}
}

func search() Node {
	sample, _ := json.Marshal(map[string]any{
		"items":  []any{map[string]any{"title": "A"}, map[string]any{"title": "B"}, map[string]any{"title": "C"}},
		"secret": map[string]any{"key": "x"},
	})
	return Node{
		Kind: "api", ConnectionID: "api-1", Method: "GET", Path: "/items?zone={{zone}}",
		SaveAs: "found", ListPath: "items", ItemTemplate: "{{title}}", MaxItems: 2,
		SampleResponse: string(sample), OnSuccess: s("ok"), OnEmpty: s("none"), OnError: s("fail"),
	}
}

func apiFlow(change func(*Node)) Definition {
	n := search()
	if change != nil {
		change(&n)
	}
	return Definition{
		Start: "start",
		Nodes: map[string]Node{
			"start":  {Message: "Hola", SaveAs: "kind", Options: []Option{{Label: "Alquilar", Value: "rent", Next: s("zone")}}},
			"zone":   {Message: "¿Zona?", SaveAs: "zone", FreeText: &FreeText{Next: s("search")}},
			"search": n,
			"ok":     {Message: "{{found.count}} en {{zone}} ({{kind}}):\n{{found.list}}"},
			"none":   {Message: "Nada en {{zone}}"},
			"fail":   {Message: "Falló", Handoff: true},
		},
	}
}

func run(def Definition, c Caller) Result {
	first := step(def, State{}, "hola", c)
	second := step(def, first.State, "1", c)
	return step(def, second.State, "Palermo", c)
}

func TestAPIFlowIsValid(t *testing.T) {
	if issues := Validate(apiFlow(nil)); len(issues) != 0 {
		t.Fatalf("issues = %v", issues)
	}
}

func TestAPISavesResponseAndShowsCappedList(t *testing.T) {
	r := run(apiFlow(nil), nil)
	if r.Replies[0] != "3 en Palermo (rent):\nA\n\nB" {
		t.Fatalf("reply = %q", r.Replies[0])
	}
	if !strings.Contains(r.Trace[0], "GET /items?zone=Palermo") || r.Handoff {
		t.Fatalf("result = %+v", r)
	}
}

func TestAPIEmptyAndError(t *testing.T) {
	if got := run(apiFlow(nil), EmptyCaller{}).Replies[0]; got != "Nada en Palermo" {
		t.Fatalf("got %q", got)
	}
	failed := run(apiFlow(nil), ErrorCaller{})
	if failed.Replies[0] != "Falló" || !failed.Handoff {
		t.Fatalf("result = %+v", failed)
	}
	nested := apiFlow(func(n *Node) { n.ListPath = "data.items" })
	if got := run(nested, EmptyCaller{}).Replies[0]; got != "Nada en Palermo" {
		t.Fatalf("got %q", got)
	}
}

func TestAPIWrongShapeIsFailure(t *testing.T) {
	def := apiFlow(func(n *Node) { n.SampleResponse = `{"items":"x"}` })
	if got := run(def, nil).Replies[0]; got != "Falló" {
		t.Fatalf("got %q", got)
	}
}

func TestContactValuesCannotChangePathOrBody(t *testing.T) {
	got := BuildPath("/items/{{zone}}?a={{zone}}", map[string]any{"zone": "../admin?x=1&y"})
	if got != "/items/..%2Fadmin%3Fx%3D1%26y?a=..%2Fadmin%3Fx%3D1%26y" {
		t.Fatalf("path = %q", got)
	}
	body := BuildBody(`{"zone":"{{zone}}"}`, map[string]any{"zone": `x","admin":"true`})
	var parsed map[string]any
	if err := json.Unmarshal([]byte(body), &parsed); err != nil || parsed["zone"] != `x","admin":"true` || len(parsed) != 1 {
		t.Fatalf("body = %q", body)
	}
}

func TestTemplatesExpandOnce(t *testing.T) {
	if got := FillTemplate("{{a}}", map[string]any{"a": "{{b}}", "b": "secreto"}, nil); got != "{{b}}" {
		t.Fatalf("got %q", got)
	}
	if got := FillTemplate("[{{a.constructor}}][{{__proto__}}]", map[string]any{"a": map[string]any{}}, nil); got != "[][]" {
		t.Fatalf("got %q", got)
	}
}

func TestLongMessageIsCut(t *testing.T) {
	sample, _ := json.Marshal(map[string]any{"items": []any{map[string]any{"title": strings.Repeat("x", 5000)}}})
	def := apiFlow(func(n *Node) { n.SampleResponse = string(sample) })
	if got := runeLen(run(def, nil).Replies[0]); got != 4000 {
		t.Fatalf("length = %d", got)
	}
}

func TestValidateAPINode(t *testing.T) {
	check := func(change func(*Node), want string) {
		t.Helper()
		if m := messages(Validate(apiFlow(change))); !contains(m, want) {
			t.Errorf("want %q in %v", want, m)
		}
	}
	check(func(n *Node) { n.Path = "https://evil.example.com" }, "must start with /")
	check(func(n *Node) { n.Path = "//evil.example.com" }, "must start with /")
	check(func(n *Node) { n.Path = "/a/../b" }, "must start with /")
	check(func(n *Node) { n.Path = "/x?a={{nada}}" }, "“nada”")
	check(func(n *Node) { n.SampleResponse = "{mal" }, "valid JSON")
	check(func(n *Node) { n.ConnectionID = "" }, "connection")
	check(func(n *Node) { n.OnError = nil }, "“Failed”")
	check(func(n *Node) { n.OnError = s("search") }, "API calls")
}

func TestFlowStartingWithLoopingCallDoesNotHang(t *testing.T) {
	def := apiFlow(func(n *Node) { n.OnSuccess, n.OnEmpty, n.OnError = s("search"), s("search"), s("search") })
	def.Start = "search"
	if r := step(def, State{}, "hola", nil); len(r.Replies) != 0 {
		t.Fatalf("replies = %v", r.Replies)
	}
}

func TestFreeTextNeedsVariableAndNext(t *testing.T) {
	def := apiFlow(nil)
	def.Nodes["zone"] = Node{Message: "¿Zona?", FreeText: &FreeText{}}
	m := strings.Join(messages(Validate(def)), ",")
	if !strings.Contains(m, "variable") || !strings.Contains(m, "next step") {
		t.Fatalf("issues = %s", m)
	}
}

func TestHandoffFinalNodeRestarts(t *testing.T) {
	r := step(apiFlow(nil), State{NodeID: s("fail"), Variables: map[string]any{"zone": "x"}}, "hola", nil)
	if nodeID(r) != "start" || len(r.State.Variables) != 0 {
		t.Fatalf("state = %+v", r.State)
	}
}

func TestFormatRoundTripsFromJSON(t *testing.T) {
	raw := `{"schemaVersion":1,"start":"inicio","nodes":{"inicio":{"message":"Hola","options":[{"label":"Sí","next":"fin"}],"position":{"x":0,"y":0}},"fin":{"message":"Chau","options":[],"position":{"x":1,"y":2}}}}`
	var def Definition
	if err := json.Unmarshal([]byte(raw), &def); err != nil {
		t.Fatal(err)
	}
	if issues := Validate(def); len(issues) != 0 {
		t.Fatalf("issues = %v", issues)
	}
	if got := nodeID(step(def, State{NodeID: s("inicio")}, "sí", nil)); got != "fin" {
		t.Fatalf("got %q", got)
	}
}

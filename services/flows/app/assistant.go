package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Mont-AR/botear/pkg/svc"
)

// Límites de la charla para crear un flujo con la IA.
const (
	MaxAssistantMessages      = 20
	MaxAssistantMessageLength = 4000
	MaxDraftBytes             = 64 << 10
	AssistantMaxTokens        = 8000
	// AssistantCallTimeout es lo que espera una respuesta del modelo. Un flujo largo tarda más
	// que una respuesta de un paso de IA.
	AssistantCallTimeout = 100 * time.Second
	// AssistantBudget es el total del pedido, con un reintento para corregir problemas.
	AssistantBudget = 150 * time.Second
	// assistantRetryMin es lo que tiene que quedar del total para pedir la corrección.
	assistantRetryMin = 40 * time.Second
)

// AIMessage es un mensaje de la charla con la IA.
type AIMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

// AIRequest es lo que se le pide a una conexión de IA, a través del servicio ai.
type AIRequest struct {
	System         string      `json:"system"`
	Messages       []AIMessage `json:"messages"`
	MaxTokens      int         `json:"maxTokens"`
	TimeoutSeconds int         `json:"timeoutSeconds,omitempty"`
	// Whole pide la respuesta entera: un flujo cortado no sirve.
	Whole bool `json:"whole,omitempty"`
}

// AIError es un error del proveedor que se puede mostrar en la interfaz.
type AIError struct{ Message string }

func (e *AIError) Error() string { return e.Message }

// assistant es la charla para crear o cambiar un flujo con la IA. No guarda nada: devuelve un
// borrador validado que el frontend muestra antes de crear el flujo.
func (a *App) assistant(w http.ResponseWriter, r *http.Request, id svc.Identity) {
	if !svc.OwnerOnly(w, id) {
		return
	}
	if a.Complete == nil {
		svc.Error(w, http.StatusServiceUnavailable, svc.CodeUnavailable, "Creating flows with AI isn't available.")
		return
	}
	var req struct {
		ConnectionID string `json:"connectionId"`
		// RepliesConnectionID es la conexión de los pasos de IA nuevos. Vacía: la misma que arma el flujo.
		RepliesConnectionID string          `json:"repliesConnectionId"`
		Messages            []AIMessage     `json:"messages"`
		Definition          json.RawMessage `json:"definition"`
	}
	if !svc.Decode(w, r, &req) {
		return
	}
	if msg := checkAssistantRequest(req.ConnectionID, req.Messages, req.Definition); msg != "" {
		svc.Error(w, http.StatusBadRequest, svc.CodeInvalid, msg)
		return
	}
	if req.RepliesConnectionID == "" {
		req.RepliesConnectionID = req.ConnectionID
	}
	if a.AIConnections != nil {
		ids, err := a.AIConnections(r.Context(), id.OrgID)
		if err != nil {
			svc.Pass(w, err)
			return
		}
		if !slices.Contains(ids, req.ConnectionID) || !slices.Contains(ids, req.RepliesConnectionID) {
			svc.Error(w, http.StatusNotFound, svc.CodeNotFound, "This AI connection no longer exists. Choose another one.")
			return
		}
	}
	draft := req.Definition
	if string(draft) == "null" {
		draft = nil
	}

	ctx, cancel := context.WithTimeout(r.Context(), AssistantBudget)
	defer cancel()
	system := assistantSystem(draft)
	messages := append([]AIMessage(nil), req.Messages...)
	var out draftAnswer
	for attempt := 0; ; attempt++ {
		text, err := a.callAssistant(ctx, id.OrgID, req.ConnectionID, system, messages)
		if err != nil {
			var aiErr *AIError
			if errors.As(err, &aiErr) {
				svc.Error(w, http.StatusBadGateway, "upstream", aiErr.Message)
				return
			}
			svc.Pass(w, err)
			return
		}
		out, err = a.readDraft(ctx, id.OrgID, req.RepliesConnectionID, text, draft)
		if err != nil {
			svc.Pass(w, err)
			return
		}
		fix := out.fixRequest()
		deadline, _ := ctx.Deadline()
		if fix == "" || attempt > 0 || time.Until(deadline) < assistantRetryMin {
			break
		}
		// Un solo pedido de corrección: el modelo ve su respuesta y los problemas.
		messages = append(messages, AIMessage{Role: "assistant", Content: text}, AIMessage{Role: "user", Content: fix})
	}
	if out.Definition == nil {
		// Sin un flujo que se pueda leer (una pregunta, otro formato): queda el borrador anterior.
		out.Definition = draft
		out.Issues = nil
		if draft != nil {
			issues, err := a.issues(ctx, id.OrgID, draft)
			if err != nil {
				svc.Pass(w, err)
				return
			}
			out.Issues = issues
		}
	}
	if out.Issues == nil {
		out.Issues = []Issue{}
	}
	svc.JSON(w, http.StatusOK, map[string]any{
		"reply": out.Reply, "name": out.Name, "definition": out.Definition, "issues": out.Issues,
	})
}

func checkAssistantRequest(connectionID string, messages []AIMessage, definition json.RawMessage) string {
	if connectionID == "" {
		return "Choose an AI connection."
	}
	if len(messages) == 0 || len(messages) > MaxAssistantMessages {
		return fmt.Sprintf("The conversation has to have between 1 and %d messages. Start a new one.", MaxAssistantMessages)
	}
	for i, m := range messages {
		want := "user"
		if i%2 == 1 {
			want = "assistant"
		}
		if m.Role != want || strings.TrimSpace(m.Content) == "" {
			return "The conversation alternates your messages and the AI's, starting and ending with yours."
		}
		if utf8.RuneCountInString(m.Content) > MaxAssistantMessageLength {
			return fmt.Sprintf("Each message can have up to %d characters.", MaxAssistantMessageLength)
		}
	}
	if len(messages)%2 == 0 {
		return "The conversation alternates your messages and the AI's, starting and ending with yours."
	}
	if len(definition) > MaxDraftBytes {
		return "The flow is too big to change with AI."
	}
	return ""
}

func (a *App) callAssistant(ctx context.Context, orgID, connectionID, system string, messages []AIMessage) (string, error) {
	timeout := AssistantCallTimeout
	if deadline, ok := ctx.Deadline(); ok && time.Until(deadline) < timeout {
		timeout = time.Until(deadline)
	}
	callCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	return a.Complete(callCtx, orgID, connectionID, AIRequest{
		System: system, Messages: messages, MaxTokens: AssistantMaxTokens, TimeoutSeconds: int(timeout / time.Second), Whole: true,
	})
}

// draftAnswer es lo que se entendió de una respuesta del modelo.
type draftAnswer struct {
	Reply      string
	Name       string
	Definition json.RawMessage
	Issues     []Issue
	// Parsed es false si la respuesta no era el objeto JSON pedido.
	Parsed bool
}

// fixRequest es el pedido de corrección para el modelo, o "" si no hace falta.
func (d draftAnswer) fixRequest() string {
	if !d.Parsed {
		return "Your answer wasn't the JSON object I described. Send it again as that JSON object only."
	}
	if len(d.Issues) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("These problems were found in the flow. Fix them and send the whole flow again:\n")
	for _, issue := range d.Issues {
		if issue.NodeID != nil {
			fmt.Fprintf(&b, "- step %q: %s\n", *issue.NodeID, issue.Message)
		} else {
			fmt.Fprintf(&b, "- %s\n", issue.Message)
		}
	}
	return b.String()
}

func (a *App) readDraft(ctx context.Context, orgID, connectionID, text string, previous json.RawMessage) (draftAnswer, error) {
	var raw struct {
		Reply string          `json:"reply"`
		Name  string          `json:"name"`
		Flow  json.RawMessage `json:"flow"`
	}
	body := jsonObject(text)
	if body == "" || json.Unmarshal([]byte(body), &raw) != nil {
		return draftAnswer{Reply: clip(strings.TrimSpace(text), MaxAssistantMessageLength)}, nil
	}
	out := draftAnswer{Parsed: true, Reply: clip(strings.TrimSpace(raw.Reply), MaxAssistantMessageLength), Name: clip(strings.TrimSpace(raw.Name), MaxNameLength)}
	if out.Reply == "" {
		out.Reply = "Here is the flow."
	}
	if out.Name == "" {
		out.Name = "Flow made with AI"
	}
	if len(raw.Flow) == 0 || string(raw.Flow) == "null" {
		return out, nil
	}
	definition, err := tidyDraft(raw.Flow, connectionID, previous)
	if err != nil {
		out.Issues = []Issue{{Message: "The flow is not in a valid format."}}
		return out, nil
	}
	if len(definition) > MaxDraftBytes {
		out.Issues = []Issue{{Message: "The flow is too big. Make it shorter."}}
		return out, nil
	}
	out.Definition = definition
	out.Issues, err = a.issues(ctx, orgID, definition)
	return out, err
}

// jsonObject saca el objeto JSON de una respuesta, aunque venga entre ``` o con texto alrededor.
func jsonObject(text string) string {
	start := strings.Index(text, "{")
	end := strings.LastIndex(text, "}")
	if start < 0 || end < start {
		return ""
	}
	return text[start : end+1]
}

func clip(text string, limit int) string {
	if utf8.RuneCountInString(text) <= limit {
		return text
	}
	return string([]rune(text)[:limit])
}

// tidyDraft completa lo que el modelo no tiene que pensar: la versión, la conexión de los
// pasos de IA y la posición de cada paso en el editor. Al cambiar un flujo, los pasos que siguen
// con el mismo id y tipo conservan su posición y su conexión, y los de API todo lo que el modelo
// no mandó: los configuró el dueño y el modelo no los ve completos.
func tidyDraft(flow json.RawMessage, connectionID string, previous json.RawMessage) (json.RawMessage, error) {
	var def struct {
		Start string                    `json:"start"`
		Nodes map[string]map[string]any `json:"nodes"`
	}
	if err := json.Unmarshal(flow, &def); err != nil || def.Nodes == nil {
		return nil, errors.New("formato")
	}
	before := draftNodes(previous)
	for id, node := range def.Nodes {
		if node == nil {
			return nil, errors.New("formato")
		}
		prev := before[id]
		if prev != nil && prev["kind"] != node["kind"] {
			prev = nil
		}
		delete(node, "position")
		switch node["kind"] {
		case "ai":
			node["connectionId"] = connectionID
			if c, ok := prev["connectionId"].(string); ok && c != "" {
				node["connectionId"] = c
			}
		case "api":
			delete(node, "connectionId")
			for key, value := range prev {
				if _, ok := node[key]; !ok {
					node[key] = value
				}
			}
		}
		if p, ok := prev["position"]; ok {
			node["position"] = p
		}
		if node["kind"] == "goto" {
			// Solo sus campos: un "saveAs" o unas opciones de más no harían nada en el motor.
			for key := range node {
				if key != "kind" && key != "mode" && key != "message" && key != "position" {
					delete(node, key)
				}
			}
		} else if node["kind"] != "api" {
			if _, ok := node["options"]; !ok {
				node["options"] = []any{}
			}
		}
	}
	layout(def.Start, def.Nodes)
	return json.Marshal(map[string]any{"schemaVersion": 1, "start": def.Start, "nodes": def.Nodes})
}

func draftNodes(draft json.RawMessage) map[string]map[string]any {
	var def struct {
		Nodes map[string]map[string]any `json:"nodes"`
	}
	if len(draft) == 0 || json.Unmarshal(draft, &def) != nil {
		return nil
	}
	return def.Nodes
}

// promptDraft es el borrador que ve el modelo, sin la posición ni la conexión de cada paso.
// También dice si tiene pasos de API, que el modelo conserva pero no crea.
func promptDraft(draft json.RawMessage) (json.RawMessage, bool) {
	var def map[string]any
	if json.Unmarshal(draft, &def) != nil {
		return draft, false
	}
	nodes, _ := def["nodes"].(map[string]any)
	hasAPI := false
	for _, n := range nodes {
		if node, ok := n.(map[string]any); ok {
			delete(node, "position")
			delete(node, "connectionId")
			hasAPI = hasAPI || node["kind"] == "api"
		}
	}
	delete(def, "schemaVersion")
	out, err := json.Marshal(def)
	if err != nil {
		return draft, hasAPI
	}
	return out, hasAPI
}

// layout ubica los pasos nuevos por columnas según la distancia al inicio, como los flujos de
// ejemplo. Los que ya tienen posición quedan donde están, y los nuevos no se les superponen.
func layout(start string, nodes map[string]map[string]any) {
	column := map[string]int{}
	order := []string{}
	if _, ok := nodes[start]; ok {
		column[start] = 0
		order = append(order, start)
	}
	for i := 0; i < len(order); i++ {
		for _, next := range edges(nodes[order[i]]) {
			if _, seen := column[next]; seen {
				continue
			}
			if _, ok := nodes[next]; ok {
				column[next] = column[order[i]] + 1
				order = append(order, next)
			}
		}
	}
	// Los pasos que no se alcanzan van al final; la validación los marca.
	rest := make([]string, 0)
	for id := range nodes {
		if _, ok := column[id]; !ok {
			rest = append(rest, id)
		}
	}
	sort.Strings(rest)
	last := 0
	for _, c := range column {
		last = max(last, c)
	}
	for _, id := range rest {
		column[id] = last + 1
		order = append(order, id)
	}
	type spot struct{ x, y float64 }
	taken := map[spot]bool{}
	for _, node := range nodes {
		if p, ok := node["position"].(map[string]any); ok {
			x, _ := p["x"].(float64)
			y, _ := p["y"].(float64)
			taken[spot{x, y}] = true
		}
	}
	rows := map[int]int{}
	for _, id := range order {
		if _, ok := nodes[id]["position"]; ok {
			continue
		}
		c := column[id]
		for taken[spot{float64(c * 340), float64(rows[c] * 200)}] {
			rows[c]++
		}
		taken[spot{float64(c * 340), float64(rows[c] * 200)}] = true
		nodes[id]["position"] = map[string]int{"x": c * 340, "y": rows[c] * 200}
		rows[c]++
	}
}

func edges(node map[string]any) []string {
	var out []string
	add := func(v any) {
		if s, ok := v.(string); ok && s != "" {
			out = append(out, s)
		}
	}
	if options, ok := node["options"].([]any); ok {
		for _, o := range options {
			if m, ok := o.(map[string]any); ok {
				add(m["next"])
			}
		}
	}
	if free, ok := node["freeText"].(map[string]any); ok {
		add(free["next"])
	}
	for _, key := range []string{"onSuccess", "onEmpty", "onError"} {
		add(node[key])
	}
	return out
}

func assistantSystem(draft json.RawMessage) string {
	var b strings.Builder
	b.WriteString(`You design customer chat flows for Botear, a tool that small businesses use to answer their customers on Telegram.
Talk with the business owner about the flow they want. Reply in the language they write in, in a short and friendly way.
As soon as you know enough, build the whole flow. If something essential is missing, ask one short question. When they ask for a change, send the whole updated flow.
Never invent facts about the business (hours, prices, addresses, delivery areas). Use only what the owner wrote, and ask when the flow needs a fact you don't have.

Answer with one JSON object and nothing else:
{"reply": "short message to the owner about what you did or what you need", "name": "short name for the flow", "flow": <the flow, or null>}
Send "flow": null only when you ask a question and there is no flow yet.

<flow_format>
A flow is {"start": "<id of the first step>", "nodes": {"<id>": <step>, ...}}.
Step ids are short lowercase words with letters, numbers or underscores.
The start step is a message step with at least one option, or an AI step.

Message step: {"message": "text", "options": [{"label": "text the customer picks", "next": "<step id>"}]}
- Options are sent numbered. The customer answers with the number or the label.
- Optional "handoff": true passes the conversation to a person from the team after the message.
- To ask for free text instead of options: "options": [], "freeText": {"next": "<step id>"}, "saveAs": "variable_name". Later messages can use {{variable_name}}.
- With options, "saveAs" saves the chosen label.
- A message step with no options and no freeText ends the conversation; the customer's next message starts the flow again.
- A message with its options has at most 4000 characters.

AI step: {"kind": "ai", "message": "first message", "instructions": "how to answer", "knowledge": "business information", "options": [{"label": "...", "next": "<step id>"}], "onError": "<step id>"}
- On arrival it sends "message". Then an AI model answers each customer message using "instructions" and "knowledge", until the customer picks an option.
- Use it when customers will ask open questions. Put the business information the owner gave you in "knowledge" (up to 20000 characters) and the tone and limits in "instructions" (up to 4000 characters).
- "onError" is where the customer goes if the model can't answer, usually a message step with a handoff.
- Leave out "connectionId"; Botear fills it in.

Go-back step: {"kind": "goto", "mode": "start", "message": "optional text sent first"}
- It has no exits: the conversation goes back to the start step and sends it again.
- "mode": "start" keeps what the customer already answered (saved variables). "mode": "restart" clears it and starts over from zero.
- Point an option's "next" to it for choices like "Back to the main menu" or "Start over". To go back to any other step, point "next" to that step directly.

Do not add API steps or any other kind of step. Leave out "position".
Every "next" and "onError" must be the id of a step in "nodes", and every step must be reachable from the start.
</flow_format>`)
	if draft != nil {
		current, hasAPI := promptDraft(draft)
		b.WriteString("\n\n<current_flow>\n")
		b.Write(current)
		b.WriteString("\n</current_flow>\nThis is the flow so far. Change it as the owner asks and send the whole flow. Keep the id of every step you keep, and don't change what the owner didn't ask to change.")
		if hasAPI {
			b.WriteString(` The flow has API steps ("kind": "api"), which the owner set up. Keep them exactly as they are unless the owner asks to remove them. You can change where their exits ("onSuccess", "onEmpty", "onError") go and point other steps to them.`)
		}
	}
	return b.String()
}

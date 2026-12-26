package flow

import (
	"context"
	"strconv"
	"strings"
)

// APIRequest es una llamada que pide un paso de API, ya armada con las variables.
type APIRequest struct {
	ConnectionID string
	Method       string
	Path         string
	Body         string
	Node         Node
}

// Caller hace las llamadas a APIs. Devuelve la respuesta decodificada y una nota para la traza.
// El motor no hace pedidos de red: en un bot real, el Caller habla con el servicio integrations.
type Caller interface {
	Call(ctx context.Context, req APIRequest) (response any, note string, err error)
}

// SampleCaller usa la respuesta de ejemplo del paso. Es el modo del chat de prueba.
type SampleCaller struct{}

func (SampleCaller) Call(_ context.Context, req APIRequest) (any, string, error) {
	text := req.Node.SampleResponse
	note := "sample response"
	if text == "" {
		text = "{}"
		note = "no sample response"
	}
	v, _ := parseJSON(text)
	return v, note, nil
}

// EmptyCaller simula una búsqueda sin resultados: la misma ruta de la lista, pero vacía.
type EmptyCaller struct{}

func (EmptyCaller) Call(_ context.Context, req APIRequest) (any, string, error) {
	var v any = []any{}
	if lp := req.Node.ListPath; lp != "" && lp != "." {
		keys := strings.Split(lp, ".")
		for i := len(keys) - 1; i >= 0; i-- {
			v = map[string]any{keys[i]: v}
		}
	}
	return v, "simulated empty response", nil
}

// ErrorCaller simula un fallo de la API.
type ErrorCaller struct{}

type simulatedError struct{}

func (simulatedError) Error() string { return "simulated failure" }

func (ErrorCaller) Call(context.Context, APIRequest) (any, string, error) {
	return nil, "simulated failure", simulatedError{}
}

// ApplyAPIResponse convierte la respuesta en variables y elige la salida.
func ApplyAPIResponse(n Node, response any) (*string, map[string]any) {
	value := map[string]any{}
	if obj, ok := response.(map[string]any); ok {
		for k, v := range obj {
			value[k] = v
		}
	}
	if n.ListPath == "" {
		return n.OnSuccess, value
	}
	list := response
	if n.ListPath != "." {
		list, _ = lookup(response, n.ListPath)
	}
	items, ok := list.([]any)
	// Una respuesta con otra forma es un fallo de la integración, no una búsqueda sin resultados.
	if !ok {
		return n.OnError, nil
	}
	limit := min(max(n.MaxItems, 1), 10)
	shown := make([]string, 0, limit)
	for i, item := range items {
		if i >= limit {
			break
		}
		shown = append(shown, FillTemplate(n.ItemTemplate, item, nil))
	}
	value["count"] = len(items)
	value["list"] = strings.Join(shown, "\n\n")
	if len(items) > 0 {
		return n.OnSuccess, value
	}
	return n.OnEmpty, value
}

// matchOption busca la opción que eligió el contacto: primero por su texto, que es lo que manda un botón, y
// después por su número en la lista.
func matchOption(n Node, input string) *Option {
	text := strings.ToLower(trimSpace(input))
	for i := range n.Options {
		if strings.ToLower(trimSpace(n.Options[i].Label)) == text {
			return &n.Options[i]
		}
	}
	if text == "" || strings.Trim(text, "0123456789") != "" {
		return nil
	}
	i, err := strconv.Atoi(text)
	if err != nil || i < 1 || i > len(n.Options) {
		return nil
	}
	return &n.Options[i-1]
}

func copyVars(v map[string]any) map[string]any {
	out := make(map[string]any, len(v))
	for k, x := range v {
		out[k] = x
	}
	return out
}

// Step avanza un paso con el mensaje del contacto. Se usa igual en el chat de prueba y en un bot real.
func Step(ctx context.Context, def Definition, state State, input string, caller Caller, assistant Assistant) Result {
	answer := func(nodeID string, start map[string]any) Result {
		variables := copyVars(start)
		// La conversación con la IA se olvida al salir del paso (o al volver a mostrarlo).
		delete(variables, historyKey)
		trace := []string{}
		// Mensajes de una vuelta al inicio, que van antes del mensaje del inicio.
		replies := []string{}
		id := nodeID
		n, ok := def.Nodes[id]
		for calls, jumps := 0, 0; ok && (n.IsAPI() || n.IsGoto()); {
			if n.IsGoto() {
				// En un flujo guardado el inicio es un mensaje: una segunda vuelta sería un ciclo.
				if jumps++; jumps > 1 {
					ok = false
					break
				}
				if text := trimSpace(FillTemplate(n.Message, variables, nil)); text != "" {
					replies = append(replies, limitMessage(text))
				}
				if n.Mode == GotoRestart {
					variables = map[string]any{}
					trace = append(trace, "↺ Start over: saved answers cleared")
				} else {
					trace = append(trace, "↩ Back to start")
				}
				id = def.Start
				n, ok = def.Nodes[id]
				continue
			}
			// Un flujo guardado no llega a este tope: protege a uno que cambió con conversaciones abiertas.
			if calls >= MaxAPIChain {
				ok = false
				break
			}
			calls++
			req := APIRequest{
				ConnectionID: n.ConnectionID,
				Method:       n.Method,
				Path:         BuildPath(n.Path, variables),
				Body:         BuildBody(n.Body, variables),
				Node:         n,
			}
			var next *string
			response, note, err := caller.Call(ctx, req)
			if err != nil {
				next = n.OnError
			} else {
				var value map[string]any
				next, value = ApplyAPIResponse(n, response)
				if value != nil {
					variables[n.SaveAs] = limitValue(def, n.SaveAs, value)
				}
			}
			trace = append(trace, req.Method+" "+req.Path+" → "+note)
			if exists(def, next) {
				id = *next
			} else {
				id = def.Start
			}
			n, ok = def.Nodes[id]
		}
		if !ok {
			return Result{State: State{Variables: map[string]any{}}, Replies: replies, Options: []string{}, Trace: trace}
		}
		rendered := limitMessage(RenderNode(n, variables))
		options := make([]string, len(n.Options))
		for i, o := range n.Options {
			options[i] = o.Label
		}
		return Result{
			State:   State{NodeID: ref(id), Variables: variables},
			Replies: append(replies, rendered),
			Options: options,
			Handoff: n.Handoff,
			Trace:   trace,
		}
	}

	variables := state.Variables
	if variables == nil {
		variables = map[string]any{}
	}
	var current Node
	found := false
	if state.NodeID != nil {
		current, found = def.Nodes[*state.NodeID]
	}
	// Sin conversación, paso eliminado o paso final: se vuelve a iniciar. Una conversación no se
	// detiene en una llamada a una API ni en una vuelta al inicio; si quedó ahí, el flujo cambió.
	if !found || current.IsAPI() || current.IsGoto() || (!current.IsAI() && len(current.Options) == 0 && current.FreeText == nil) {
		return answer(def.Start, map[string]any{})
	}

	if current.IsAI() {
		return stepAI(ctx, def, *state.NodeID, current, variables, input, assistant, answer)
	}

	if current.FreeText != nil {
		text := truncate(trimSpace(input), MaxAnswerLength)
		if text == "" || !exists(def, current.FreeText.Next) {
			return answer(*state.NodeID, variables)
		}
		next := copyVars(variables)
		if current.SaveAs != "" {
			next[current.SaveAs] = text
		}
		return answer(*current.FreeText.Next, next)
	}

	if option := matchOption(current, input); option != nil && exists(def, option.Next) {
		next := copyVars(variables)
		if current.SaveAs != "" {
			value := trimSpace(option.Value)
			if value == "" {
				value = option.Label
			}
			next[current.SaveAs] = value
		}
		return answer(*option.Next, next)
	}
	// Respuesta no reconocida: se repite el paso actual.
	return answer(*state.NodeID, variables)
}

// stepAI responde en un paso de IA. El contacto puede elegir una salida escribiendo su número
// o su texto; si no, el mensaje va al modelo, que contesta o elige una salida.
func stepAI(ctx context.Context, def Definition, id string, n Node, variables map[string]any, input string,
	assistant Assistant, answer func(string, map[string]any) Result) Result {
	if option := matchOption(n, input); option != nil && exists(def, option.Next) {
		return answer(*option.Next, variables)
	}
	text := truncate(trimSpace(input), MaxAnswerLength)
	if text == "" {
		return answer(id, variables)
	}
	req := BuildAIRequest(def, n, variables, text)
	reply, note, err := assistant.Complete(ctx, req)
	withTrace := func(trace string, res Result) Result {
		res.Trace = append([]string{trace}, res.Trace...)
		return res
	}
	if err != nil {
		if exists(def, n.OnError) {
			return withTrace("AI → "+note, answer(*n.OnError, variables))
		}
		return withTrace("AI → "+note, answer(def.Start, map[string]any{}))
	}
	if option := chosenOption(n, reply); option != nil && exists(def, option.Next) {
		trace := "AI → chose “" + oneLine(option.Label) + "”"
		if note != "answered" {
			trace += " (" + note + ")"
		}
		return withTrace(trace, answer(*option.Next, variables))
	}
	reply = limitMessage(trimSpace(reply))
	next := copyVars(variables)
	storeHistory(next, append(req.Messages, AIMessage{Role: "assistant", Content: reply}))
	options := make([]string, len(n.Options))
	for i, o := range n.Options {
		options[i] = o.Label
	}
	return Result{
		State:   State{NodeID: ref(id), Variables: next},
		Replies: []string{reply},
		Options: options,
		Trace:   []string{"AI → " + note},
	}
}

// limitMessage corta un mensaje al largo que acepta el canal.
func limitMessage(text string) string {
	if runeLen(text) > MaxMessageLength {
		return truncate(text, MaxMessageLength-1) + "…"
	}
	return text
}

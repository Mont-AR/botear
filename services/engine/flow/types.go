// Package flow define el formato de flujo v1 y el motor que lo ejecuta.
// No hace pedidos de red: las llamadas a APIs pasan por un Caller.
package flow

// SchemaVersion es la versión del formato que entiende este motor.
const SchemaVersion = 1

// Position es la posición de un paso en el editor. No afecta la ejecución.
type Position struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
}

// Option es una respuesta posible de un mensaje.
type Option struct {
	Label string  `json:"label"`
	Next  *string `json:"next"`
	// Value se guarda al elegirla, si difiere del texto.
	Value string `json:"value,omitempty"`
}

// FreeText indica que el mensaje acepta cualquier texto.
type FreeText struct {
	Next *string `json:"next"`
}

// Node es un paso del flujo: un mensaje (Kind vacío o "message"), una llamada a una API
// (Kind "api"), una conversación con un modelo de IA (Kind "ai") o una vuelta al inicio
// (Kind "goto").
type Node struct {
	Kind     string   `json:"kind,omitempty"`
	Position Position `json:"position"`
	SaveAs   string   `json:"saveAs,omitempty"`

	// Mensaje.
	Message  string    `json:"message,omitempty"`
	Options  []Option  `json:"options,omitempty"`
	FreeText *FreeText `json:"freeText,omitempty"`
	Handoff  bool      `json:"handoff,omitempty"`

	// Llamada a una API.
	ConnectionID   string  `json:"connectionId,omitempty"`
	Method         string  `json:"method,omitempty"`
	Path           string  `json:"path,omitempty"`
	Body           string  `json:"body,omitempty"`
	ListPath       string  `json:"listPath,omitempty"`
	ItemTemplate   string  `json:"itemTemplate,omitempty"`
	MaxItems       int     `json:"maxItems,omitempty"`
	SampleResponse string  `json:"sampleResponse,omitempty"`
	OnSuccess      *string `json:"onSuccess,omitempty"`
	OnEmpty        *string `json:"onEmpty,omitempty"`
	OnError        *string `json:"onError,omitempty"`

	// Conversación con IA. Usa también Message (lo que se manda al llegar), Options
	// (las salidas que el modelo puede elegir), ConnectionID y OnError.
	Instructions string `json:"instructions,omitempty"`
	Knowledge    string `json:"knowledge,omitempty"`

	// Vuelta al inicio. Usa también Message, que se envía antes del inicio si no está vacío.
	// Mode es GotoStart (conserva lo guardado) o GotoRestart (lo borra y empieza de cero).
	Mode string `json:"mode,omitempty"`
}

const (
	// GotoStart vuelve al inicio con las respuestas y los datos ya guardados.
	GotoStart = "start"
	// GotoRestart borra lo guardado y empieza la conversación de cero.
	GotoRestart = "restart"
)

// IsAPI indica si el paso consulta una API.
func (n Node) IsAPI() bool { return n.Kind == "api" }

// IsAI indica si el paso conversa con un modelo de IA.
func (n Node) IsAI() bool { return n.Kind == "ai" }

// IsGoto indica si el paso vuelve al inicio del flujo.
func (n Node) IsGoto() bool { return n.Kind == "goto" }

// Definition es un flujo completo.
type Definition struct {
	// SchemaVersion vale 1. Si falta, se toma como 1 (flujos de la demo).
	SchemaVersion int             `json:"schemaVersion,omitempty"`
	Start         string          `json:"start"`
	Nodes         map[string]Node `json:"nodes"`
}

// Issue es un problema de validación. NodeID es nil si afecta al flujo entero.
type Issue struct {
	NodeID  *string `json:"nodeId"`
	Message string  `json:"message"`
}

// State es la posición de una conversación en el flujo.
type State struct {
	NodeID    *string        `json:"nodeId"`
	Variables map[string]any `json:"variables,omitempty"`
}

// Result es lo que devuelve un paso.
type Result struct {
	State   State    `json:"state"`
	Replies []string `json:"replies"`
	// Options son las opciones del paso actual.
	Options []string `json:"options"`
	// Handoff indica que la conversación pasa a esperar a un asesor.
	Handoff bool `json:"handoff"`
	// Trace describe las llamadas a APIs y a la IA de este paso.
	Trace []string `json:"trace"`
}

// Port es una salida de un paso.
type Port struct {
	ID    string
	Label string
	Next  *string
}

// Ports devuelve las salidas de un paso. Una vuelta al inicio no tiene: siempre va al inicio.
func Ports(n Node) []Port {
	if n.IsGoto() {
		return nil
	}
	if n.IsAPI() {
		success := "Success"
		if n.ListPath != "" {
			success = "Results found"
		}
		ports := []Port{{ID: "onSuccess", Label: success, Next: n.OnSuccess}}
		if n.ListPath != "" {
			ports = append(ports, Port{ID: "onEmpty", Label: "No results", Next: n.OnEmpty})
		}
		return append(ports, Port{ID: "onError", Label: "Failed", Next: n.OnError})
	}
	if n.FreeText != nil && !n.IsAI() {
		return []Port{{ID: "text", Label: "Any answer", Next: n.FreeText.Next}}
	}
	ports := make([]Port, 0, len(n.Options)+1)
	for i, o := range n.Options {
		label := trimSpace(o.Label)
		if label == "" {
			label = "No text"
		}
		ports = append(ports, Port{ID: "opt-" + itoa(i), Label: label, Next: o.Next})
	}
	if n.IsAI() {
		ports = append(ports, Port{ID: "onError", Label: "Failed", Next: n.OnError})
	}
	return ports
}

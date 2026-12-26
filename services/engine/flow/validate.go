package flow

import (
	"math"
	"net/url"
	"slices"
	"sort"
	"strings"
	"unicode"
)

const (
	// MaxMessageLength es el largo máximo de un mensaje con sus opciones, en caracteres.
	MaxMessageLength = 4000
	// MaxAPIChain es la cantidad de llamadas seguidas por cada mensaje del contacto.
	MaxAPIChain = 5
	// MaxAnswerLength es el largo que se guarda de una respuesta libre.
	MaxAnswerLength = 500
)

func ref(s string) *string { return &s }

// validPath sigue las mismas reglas que el servicio integrations: relativa a la conexión y sin salir de ella,
// tampoco con los puntos o las barras codificados.
func validPath(path string) bool {
	if !strings.HasPrefix(path, "/") || strings.HasPrefix(path, "//") ||
		strings.ContainsFunc(path, func(r rune) bool { return unicode.IsSpace(r) || r == '\\' || r == '#' }) {
		return false
	}
	path, _, _ = strings.Cut(path, "?")
	decoded, err := url.PathUnescape(path)
	return err == nil && !slices.Contains(strings.FieldsFunc(decoded, func(r rune) bool { return r == '/' || r == '\\' }), "..")
}

func validateAPINode(id string, n Node, add func(string)) {
	if n.ConnectionID == "" {
		add("Choose an API connection.")
	}
	if !validPath(n.Path) {
		add("The path must start with / and stay on the connection’s server.")
	}
	if n.Method != "GET" && n.Method != "POST" {
		add("Choose the method: GET or POST.")
	}
	if !namePattern.MatchString(n.SaveAs) {
		add("The response variable needs a name with letters, numbers, or underscores.")
	}
	if n.Method == "POST" && trimSpace(n.Body) != "" {
		if _, ok := parseJSON(n.Body); !ok {
			add("The body must be valid JSON. Put variables inside quotes.")
		}
	}
	if n.ListPath != "" && trimSpace(n.ItemTemplate) == "" {
		add("Describe how to show each item of the list.")
	}
	if trimSpace(n.SampleResponse) != "" {
		if _, ok := parseJSON(n.SampleResponse); !ok {
			add("The sample response must be valid JSON.")
		}
	}
}

// apiChain es el largo de la cadena más larga de llamadas seguidas desde un paso; infinito si hay un ciclo.
// known guarda lo ya calculado, para mirar cada paso una sola vez. Mientras se calcula un paso vale
// infinito: si se vuelve a él, hay un ciclo.
func apiChain(def Definition, id string, known map[string]int) int {
	n, ok := def.Nodes[id]
	if !ok || !n.IsAPI() {
		return 0
	}
	if length, ok := known[id]; ok {
		return length
	}
	known[id] = math.MaxInt
	longest := 0
	for _, p := range Ports(n) {
		if p.Next != nil {
			longest = max(longest, apiChain(def, *p.Next, known))
		}
	}
	if longest < math.MaxInt {
		known[id] = longest + 1
	}
	return known[id]
}

func exists(def Definition, next *string) bool {
	if next == nil {
		return false
	}
	_, ok := def.Nodes[*next]
	return ok
}

// Validate devuelve los problemas del flujo, ordenados por id de paso. Vacío si es válido.
func Validate(def Definition) []Issue {
	issues := []Issue{}
	if def.SchemaVersion != 0 && def.SchemaVersion != SchemaVersion {
		return append(issues, Issue{Message: "This flow uses an unsupported format version."})
	}
	start, ok := def.Nodes[def.Start]
	if !ok {
		return append(issues, Issue{Message: "The flow needs a start message."})
	}
	if start.IsAPI() || start.IsGoto() {
		issues = append(issues, Issue{NodeID: ref(def.Start), Message: "The flow has to start with a message."})
	} else if !start.IsAI() && len(start.Options) == 0 {
		issues = append(issues, Issue{NodeID: ref(def.Start), Message: "The start message needs at least one option."})
	}

	reachable := map[string]bool{}
	pending := []string{def.Start}
	for len(pending) > 0 {
		id := pending[len(pending)-1]
		pending = pending[:len(pending)-1]
		n, ok := def.Nodes[id]
		if reachable[id] || !ok {
			continue
		}
		reachable[id] = true
		for _, p := range Ports(n) {
			if p.Next != nil {
				pending = append(pending, *p.Next)
			}
		}
	}

	chains := map[string]int{}
	saved := map[string]bool{}
	ids := make([]string, 0, len(def.Nodes))
	for id, n := range def.Nodes {
		ids = append(ids, id)
		// Una vuelta al inicio no guarda nada, aunque traiga saveAs.
		if n.SaveAs != "" && !n.IsGoto() {
			saved[n.SaveAs] = true
		}
	}
	sort.Strings(ids)

	for _, id := range ids {
		n := def.Nodes[id]
		add := func(message string) { issues = append(issues, Issue{NodeID: ref(id), Message: message}) }
		var texts []string
		if n.Kind != "" && n.Kind != "message" && !n.IsAPI() && !n.IsAI() && !n.IsGoto() {
			add("This step has an unknown type.")
		}
		if n.IsAPI() {
			validateAPINode(id, n, add)
			for _, p := range Ports(n) {
				if !exists(def, p.Next) {
					add("“" + p.Label + "” has no next step.")
				}
			}
			if apiChain(def, id, chains) > MaxAPIChain {
				add("Send a message at least every " + itoa(MaxAPIChain) + " API calls.")
			}
			texts = []string{n.Path, n.Body}
		} else if n.IsGoto() {
			if n.Mode != GotoStart && n.Mode != GotoRestart {
				add("Choose whether to keep the saved answers.")
			}
			if runeLen(n.Message) > MaxMessageLength {
				add("The message is over " + itoa(MaxMessageLength) + " characters.")
			}
			texts = []string{n.Message}
		} else if n.IsAI() {
			validateAINode(n, add)
			if runeLen(RenderNode(n, nil)) > MaxMessageLength {
				add("The message is over " + itoa(MaxMessageLength) + " characters.")
			}
			for i, o := range n.Options {
				if trimSpace(o.Label) == "" {
					add("Option " + itoa(i+1) + " has no text.")
				}
				if !exists(def, o.Next) {
					add("Option " + itoa(i+1) + " has no connected reply.")
				}
			}
			if !exists(def, n.OnError) {
				add("“Failed” has no next step.")
			}
			texts = []string{n.Message}
		} else {
			if trimSpace(n.Message) == "" {
				add("This message is empty.")
			}
			if runeLen(RenderNode(n, nil)) > MaxMessageLength {
				add("The message is over " + itoa(MaxMessageLength) + " characters.")
			}
			if n.SaveAs != "" && !namePattern.MatchString(n.SaveAs) {
				add("The variable needs a name with letters, numbers, or underscores.")
			}
			if n.FreeText != nil {
				if n.SaveAs == "" {
					add("Choose a variable to save the answer.")
				}
				if !exists(def, n.FreeText.Next) {
					add("The answer has no next step.")
				}
			}
			for i, o := range n.Options {
				if trimSpace(o.Label) == "" {
					add("Option " + itoa(i+1) + " has no text.")
				}
				if !exists(def, o.Next) {
					add("Option " + itoa(i+1) + " has no connected reply.")
				}
			}
			texts = []string{n.Message}
		}
		seen := map[string]bool{}
		for _, t := range texts {
			for _, name := range placeholders(t) {
				if !seen[name] && !saved[name] {
					add("No step saves the variable “" + name + "”.")
				}
				seen[name] = true
			}
		}
		if !reachable[id] {
			add("This step can't be reached from the start.")
		}
	}
	return issues
}

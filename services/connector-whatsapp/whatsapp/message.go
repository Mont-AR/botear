package whatsapp

import (
	"strconv"
	"strings"
	"unicode/utf8"
)

// Límites de la Cloud API, en caracteres.
const (
	MaxText        = 4096
	maxButtons     = 3
	maxButtonTitle = 20
	maxButtonBody  = 1024
	maxRows        = 10
	maxRowTitle    = 24
)

// listButton abre la lista de opciones. Se entiende igual en español y en inglés.
const listButton = "Menu"

// fits dice si las opciones entran como botones o filas: cantidad, largo y sin repetir.
func fits(options []string, count, length int) bool {
	seen := map[string]bool{}
	for _, o := range options {
		if o == "" || utf8.RuneCountInString(o) > length || seen[o] {
			return false
		}
		seen[o] = true
	}
	return len(options) > 0 && len(options) <= count
}

func text(body string) map[string]any {
	return map[string]any{"type": "text", "text": map[string]any{"body": body}}
}

// Messages arma lo que hay que enviar: botones si las opciones entran, si no una lista, y si no
// texto numerado, que el motor de flujos también entiende. Son dos mensajes solo si el texto y las
// opciones numeradas no entran en uno.
func Messages(body string, options []string) []map[string]any {
	clean := make([]string, 0, len(options))
	for _, o := range options {
		clean = append(clean, strings.TrimSpace(o))
	}
	length := utf8.RuneCountInString(body)
	switch {
	case len(clean) == 0:
		return []map[string]any{text(body)}
	case length <= maxButtonBody && fits(clean, maxButtons, maxButtonTitle):
		buttons := make([]map[string]any, len(clean))
		for i, o := range clean {
			buttons[i] = map[string]any{"type": "reply", "reply": map[string]string{"id": strconv.Itoa(i + 1), "title": o}}
		}
		return interactive("button", body, map[string]any{"buttons": buttons})
	case length <= MaxText && fits(clean, maxRows, maxRowTitle):
		rows := make([]map[string]string, len(clean))
		for i, o := range clean {
			rows[i] = map[string]string{"id": strconv.Itoa(i + 1), "title": o}
		}
		return interactive("list", body, map[string]any{"button": listButton, "sections": []map[string]any{{"title": listButton, "rows": rows}}})
	}
	lines := make([]string, len(clean))
	for i, o := range clean {
		lines[i] = strconv.Itoa(i+1) + ". " + o
	}
	numbered := strings.Join(lines, "\n")
	if strings.HasSuffix(strings.TrimSpace(body), numbered) {
		return []map[string]any{text(body)} // el motor ya las puso en el texto
	}
	if length+2+utf8.RuneCountInString(numbered) <= MaxText {
		return []map[string]any{text(body + "\n\n" + numbered)}
	}
	return []map[string]any{text(body), text(numbered)}
}

func interactive(kind, body string, action map[string]any) []map[string]any {
	return []map[string]any{{"type": "interactive", "interactive": map[string]any{
		"type": kind, "body": map[string]string{"text": body}, "action": action,
	}}}
}

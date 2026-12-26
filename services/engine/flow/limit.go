package flow

import (
	"encoding/json"
	"strings"
)

const (
	// MaxValueBytes es lo más que se guarda entero de la respuesta de una API. Lo guardado viaja con cada
	// mensaje del contacto.
	MaxValueBytes = 64 << 10
	// maxKeptText es el largo de cada texto que se conserva de una respuesta más grande.
	maxKeptText = 8000
)

// limitValue achica una respuesta muy grande: deja solo los datos que el flujo muestra o manda en algún
// paso, con la cantidad y la lista ya armadas.
func limitValue(def Definition, name string, value map[string]any) map[string]any {
	if raw, err := json.Marshal(value); err != nil || len(raw) <= MaxValueBytes {
		return value
	}
	kept := map[string]any{}
	keep := func(path string) {
		found, ok := lookup(value, path)
		if !ok {
			return
		}
		if text, isText := found.(string); isText {
			found = truncate(text, maxKeptText)
		} else if _, isScalar := scalar(found); !isScalar {
			return
		}
		keys := strings.Split(path, ".")
		at := kept
		for _, key := range keys[:len(keys)-1] {
			next, ok := at[key].(map[string]any)
			if !ok {
				next = map[string]any{}
				at[key] = next
			}
			at = next
		}
		at[keys[len(keys)-1]] = found
	}
	keep("count")
	keep("list")
	for _, n := range def.Nodes {
		for _, text := range []string{n.Message, n.Path, n.Body} {
			for _, m := range placeholderPattern.FindAllStringSubmatch(text, -1) {
				if path, ok := strings.CutPrefix(m[1], name+"."); ok {
					keep(path)
				}
			}
		}
	}
	return kept
}

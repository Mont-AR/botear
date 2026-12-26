package flow

import (
	"bytes"
	"encoding/json"
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

var (
	namePattern        = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9_]*$`)
	placeholderPattern = regexp.MustCompile(`\{\{\s*([\w.]+)\s*\}\}`)
)

func trimSpace(s string) string { return strings.TrimFunc(s, unicode.IsSpace) }
func itoa(i int) string         { return strconv.Itoa(i) }
func runeLen(s string) int      { return utf8.RuneCountInString(s) }

func truncate(s string, max int) string {
	if runeLen(s) <= max {
		return s
	}
	return string([]rune(s)[:max])
}

// lookup recorre mapas y listas. No hay propiedades heredadas que leer.
func lookup(source any, path string) (any, bool) {
	value := source
	for _, key := range strings.Split(path, ".") {
		switch v := value.(type) {
		case map[string]any:
			next, ok := v[key]
			if !ok {
				return nil, false
			}
			value = next
		case []any:
			i, err := strconv.Atoi(key)
			if err != nil || i < 0 || i >= len(v) || strconv.Itoa(i) != key {
				return nil, false
			}
			value = v[i]
		default:
			return nil, false
		}
	}
	return value, true
}

func scalar(v any) (string, bool) {
	switch x := v.(type) {
	case string:
		return x, true
	case bool:
		return strconv.FormatBool(x), true
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64), true
	case int:
		return strconv.Itoa(x), true
	case json.Number:
		// Los enteros van tal cual, para no perder cifras; el resto se escribe como un número de Go.
		if strings.Trim(x.String(), "-0123456789") == "" {
			return x.String(), true
		}
		f, err := x.Float64()
		if err != nil {
			return x.String(), true
		}
		return strconv.FormatFloat(f, 'f', -1, 64), true
	}
	return "", false
}

// FillTemplate reemplaza {{ruta}} en una sola pasada: un valor que traiga {{...}} no se vuelve a expandir.
// Solo se usan textos, números y booleanos; el resto queda vacío.
func FillTemplate(text string, variables any, encode func(string) string) string {
	return placeholderPattern.ReplaceAllStringFunc(text, func(match string) string {
		path := placeholderPattern.FindStringSubmatch(match)[1]
		value, ok := lookup(variables, path)
		if !ok {
			return ""
		}
		s, ok := scalar(value)
		if !ok {
			return ""
		}
		if encode != nil {
			return encode(s)
		}
		return s
	})
}

func placeholders(text string) []string {
	var names []string
	for _, m := range placeholderPattern.FindAllStringSubmatch(text, -1) {
		names = append(names, strings.Split(m[1], ".")[0])
	}
	return names
}

// encodeURIComponent codifica igual que la función de JavaScript del mismo nombre.
func encodeURIComponent(s string) string {
	var b strings.Builder
	for _, c := range []byte(s) {
		if c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || strings.IndexByte("-_.!~*'()", c) >= 0 {
			b.WriteByte(c)
			continue
		}
		b.WriteString("%" + strings.ToUpper(strconv.FormatInt(int64(c)>>4, 16)) + strings.ToUpper(strconv.FormatInt(int64(c)&15, 16)))
	}
	return b.String()
}

func jsonEscape(s string) string {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(s)
	out := strings.TrimSuffix(buf.String(), "\n")
	return out[1 : len(out)-1]
}

// BuildPath arma la ruta real: cada valor se codifica para que no pueda cambiarla.
func BuildPath(path string, variables map[string]any) string {
	return FillTemplate(path, variables, encodeURIComponent)
}

// BuildBody arma el cuerpo: cada valor se escapa para que no pueda cambiar la estructura del JSON.
func BuildBody(body string, variables map[string]any) string {
	return FillTemplate(body, variables, jsonEscape)
}

// RenderNode arma el texto de un mensaje con sus opciones numeradas.
func RenderNode(n Node, variables map[string]any) string {
	message := n.Message
	if variables != nil {
		message = FillTemplate(n.Message, variables, nil)
	}
	if len(n.Options) == 0 {
		return message
	}
	lines := make([]string, len(n.Options))
	for i, o := range n.Options {
		lines[i] = strconv.Itoa(i+1) + ". " + o.Label
	}
	return message + "\n\n" + strings.Join(lines, "\n")
}

func parseJSON(text string) (any, bool) {
	dec := json.NewDecoder(strings.NewReader(text))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return nil, false
	}
	if dec.More() {
		return nil, false
	}
	var extra any
	if err := dec.Decode(&extra); err == nil {
		return nil, false
	}
	return v, true
}

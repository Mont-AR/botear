package whatsapp

import (
	"encoding/json"
	"strings"
	"testing"
)

// El motor ya manda el texto con las opciones numeradas.
func TestNoRepiteLasOpciones(t *testing.T) {
	const larga = "Una opción bastante larga de verdad"
	raw, err := json.Marshal(Messages("Elegí\n\n1. "+larga+"\n2. Otra", []string{larga, "Otra"}))
	if err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(string(raw), larga); n != 1 {
		t.Errorf("la opción aparece %d veces: %s", n, raw)
	}
}

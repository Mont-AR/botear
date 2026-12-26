package app

import "testing"

// Caso de la revisión adversaria de todo el proyecto: Opus 5.6 y Sonnet 5.6 responden 400 si se
// les pide apagar el pensamiento, con "disabled" o con "between_tools".
func TestLosModelosNuevosSiemprePiensan(t *testing.T) {
	for _, model := range []string{"claude-opus-5-6", "claude-sonnet-5-6", "anthropic/claude-opus-5.6"} {
		if !alwaysThinks(model) {
			t.Errorf("%s: se ofrece apagar el pensamiento y se manda %q", model, offThinkingType(model))
		}
	}
}

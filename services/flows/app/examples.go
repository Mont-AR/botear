package app

import (
	"context"
	_ "embed"
	"encoding/json"
)

//go:embed examples.json
var examplesJSON []byte

// SeedExamples carga o actualiza los flujos de ejemplo. Se llama al arrancar.
func (a *App) SeedExamples(ctx context.Context) error {
	var examples []struct {
		ID          string          `json:"id"`
		Name        string          `json:"name"`
		Description string          `json:"description"`
		Definition  json.RawMessage `json:"definition"`
	}
	if err := json.Unmarshal(examplesJSON, &examples); err != nil {
		return err
	}
	for _, ex := range examples {
		if _, err := a.DB.Exec(ctx, `INSERT INTO flows (id, org_id, is_example, name, description, definition)
			VALUES ($1, NULL, true, $2, $3, $4)
			ON CONFLICT (id) DO UPDATE SET name = $2, description = $3, definition = $4, updated_at = now()
			WHERE flows.is_example`, ex.ID, ex.Name, ex.Description, []byte(ex.Definition)); err != nil {
			return err
		}
	}
	return nil
}

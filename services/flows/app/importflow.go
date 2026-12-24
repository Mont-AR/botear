package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/Mont-AR/botear/pkg/svc"
)

// MaxDescriptionLength es el largo máximo de la descripción de un flujo importado.
const MaxDescriptionLength = 500

// importFlow crea un flujo nuevo con lo que trae un archivo exportado. El frontend ya
// eligió las conexiones de esta instalación; acá se quitan las que no son de la organización.
// Un flujo importado puede tener problemas para resolver en el editor (por ejemplo, un paso
// sin conexión), pero tiene que tener el formato de un flujo.
func (a *App) importFlow(w http.ResponseWriter, r *http.Request, id svc.Identity) {
	if !svc.Allowed(w, id, "flows.create") {
		return
	}
	var req struct {
		Name        string          `json:"name"`
		Description string          `json:"description"`
		Definition  json.RawMessage `json:"definition"`
	}
	if !svc.Decode(w, r, &req) {
		return
	}
	name, ok := cleanName(w, req.Name)
	if !ok {
		return
	}
	description := strings.TrimSpace(req.Description)
	if utf8.RuneCountInString(description) > MaxDescriptionLength {
		svc.Error(w, http.StatusBadRequest, svc.CodeInvalid, fmt.Sprintf("The description can have up to %d characters.", MaxDescriptionLength))
		return
	}
	definition, cleared, err := a.dropUnknownConnections(r.Context(), id.OrgID, req.Definition)
	if errors.Is(err, errNotAFlow) {
		svc.Error(w, http.StatusBadRequest, svc.CodeInvalid, "This file doesn't have a Botear flow.")
		return
	}
	if err != nil {
		svc.Pass(w, err)
		return
	}
	if err := a.Engine.Do(r.Context(), http.MethodPost, "/v1/flows/validate", nil, map[string]any{"flow": json.RawMessage(definition)}, nil); err != nil {
		var call *svc.CallError
		if errors.As(err, &call) && call.Status == http.StatusBadRequest {
			svc.Error(w, http.StatusBadRequest, svc.CodeInvalid, "This file doesn't have a Botear flow.")
			return
		}
		svc.Pass(w, err)
		return
	}
	f, err := a.insert(r.Context(), id, name, description, definition)
	if err != nil {
		svc.Error(w, http.StatusInternalServerError, svc.CodeUnavailable, "Could not import the flow.")
		return
	}
	svc.JSON(w, http.StatusCreated, map[string]any{"flow": f, "clearedConnections": cleared})
}

var errNotAFlow = errors.New("not a flow")

// dropUnknownConnections deja sin conexión los pasos de API o de IA que apuntan a una
// conexión que no es de la organización. Devuelve la definición y cuántos pasos cambió.
func (a *App) dropUnknownConnections(ctx context.Context, orgID string, raw json.RawMessage) ([]byte, int, error) {
	var definition map[string]any
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	if err := decoder.Decode(&definition); err != nil || definition == nil {
		return nil, 0, errNotAFlow
	}
	nodes, ok := definition["nodes"].(map[string]any)
	if !ok {
		return nil, 0, errNotAFlow
	}
	lists := map[string]func(context.Context, string) ([]string, error){"api": a.APIConnections, "ai": a.AIConnections}
	known := map[string]map[string]bool{}
	cleared := 0
	for _, value := range nodes {
		node, ok := value.(map[string]any)
		if !ok {
			continue
		}
		kind, _ := node["kind"].(string)
		list := lists[kind]
		if list == nil {
			continue
		}
		connectionID, _ := node["connectionId"].(string)
		if connectionID == "" {
			continue
		}
		if known[kind] == nil {
			ids, err := list(ctx, orgID)
			if err != nil {
				return nil, 0, err
			}
			known[kind] = map[string]bool{}
			for _, id := range ids {
				known[kind][id] = true
			}
		}
		if !known[kind][connectionID] {
			node["connectionId"] = ""
			cleared++
		}
	}
	out, err := json.Marshal(definition)
	if err != nil {
		return nil, 0, errNotAFlow
	}
	return out, cleared, nil
}

// Package app tiene la lógica del servicio flows: los flujos de cada organización
// y los de ejemplo. Valida y simula con el servicio engine.
package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Mont-AR/botear/pkg/svc"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// MaxNameLength es el largo máximo del nombre de un flujo.
const MaxNameLength = 100

// App es el servicio flows.
type App struct {
	DB     *pgxpool.Pool
	Engine *svc.Client
	// BotUsage cuenta los bots de la organización que usan un flujo. Si es nil, no se controla.
	BotUsage func(ctx context.Context, orgID, flowID string) (int, error)
	// APIConnections da los ids de las conexiones a APIs de la organización. Si es nil, no se controla.
	APIConnections func(ctx context.Context, orgID string) ([]string, error)
	// AIConnections da los ids de las conexiones a la IA de la organización. Si es nil, no se controla.
	AIConnections func(ctx context.Context, orgID string) ([]string, error)
	// Simulator llama a engine para el chat de prueba, que puede esperar a un modelo de IA.
	// Si es nil, se usa Engine.
	Simulator *svc.Client
	// Complete pide una respuesta a una conexión de IA de la organización, para crear flujos
	// conversando. Si es nil, esa función no está disponible.
	Complete func(ctx context.Context, orgID, connectionID string, req AIRequest) (string, error)
}

// Flow es un flujo tal como lo usa el frontend.
type Flow struct {
	ID          string          `json:"id"`
	IsExample   bool            `json:"isExample"`
	Name        string          `json:"name"`
	Description string          `json:"description"`
	Definition  json.RawMessage `json:"definition"`
	CreatedBy   *string         `json:"createdBy"`
	UpdatedAt   int64           `json:"updatedAt"`
}

// Issue es un problema de un flujo, tal como lo devuelve engine.
type Issue struct {
	NodeID  *string `json:"nodeId"`
	Message string  `json:"message"`
}

// Routes arma las rutas del servicio.
func (a *App) Routes() *http.ServeMux {
	mux := http.NewServeMux()
	svc.Health(mux)
	mux.HandleFunc("GET /v1/flows", svc.Authed(a.list))
	mux.HandleFunc("POST /v1/flows", svc.Authed(a.create))
	mux.HandleFunc("POST /v1/flows/validate", svc.Authed(a.validate))
	mux.HandleFunc("POST /v1/flows/simulate", svc.Authed(a.simulate))
	mux.HandleFunc("POST /v1/flows/assistant", svc.Authed(a.assistant))
	mux.HandleFunc("POST /v1/flows/import", svc.Authed(a.importFlow))
	mux.HandleFunc("GET /v1/flows/{id}", svc.Authed(a.get))
	mux.HandleFunc("PUT /v1/flows/{id}", svc.Authed(a.save))
	mux.HandleFunc("POST /v1/flows/{id}/duplicate", svc.Authed(a.duplicate))
	mux.HandleFunc("DELETE /v1/flows/{id}", svc.Authed(a.delete))
	mux.HandleFunc("GET /internal/orgs/{org}/flows/{id}", a.internalGet)
	mux.HandleFunc("GET /internal/orgs/{org}/flows/{id}/issues", a.internalIssues)
	mux.HandleFunc("GET /internal/orgs/{org}/api-connections/{id}/usage", a.connectionUsage("api"))
	mux.HandleFunc("GET /internal/orgs/{org}/ai-connections/{id}/usage", a.connectionUsage("ai"))
	return mux
}

// FlowOption es un flujo para elegir en un bot: solo su id y su nombre.
type FlowOption struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

const columns = `id, is_example, name, description, definition, created_by, updated_at`

func scanFlow(row pgx.Row) (Flow, error) {
	var f Flow
	var updated time.Time
	var def []byte
	err := row.Scan(&f.ID, &f.IsExample, &f.Name, &f.Description, &def, &f.CreatedBy, &updated)
	f.Definition = def
	f.UpdatedAt = updated.UnixMilli()
	return f, err
}

// find busca un flujo de la organización o de ejemplo.
func (a *App) find(ctx context.Context, orgID, flowID string) (Flow, error) {
	return scanFlow(a.DB.QueryRow(ctx, `SELECT `+columns+` FROM flows
		WHERE id = $1 AND (org_id = $2 OR is_example)`, flowID, orgID))
}

func notFound(w http.ResponseWriter, err error) bool {
	if errors.Is(err, pgx.ErrNoRows) {
		svc.Error(w, http.StatusNotFound, svc.CodeNotFound, "That flow doesn't exist.")
		return true
	}
	if err != nil {
		svc.Error(w, http.StatusInternalServerError, svc.CodeUnavailable, "Could not read the flow.")
		return true
	}
	return false
}

func cleanName(w http.ResponseWriter, name string) (string, bool) {
	name = strings.TrimSpace(name)
	if name == "" {
		svc.Error(w, http.StatusBadRequest, svc.CodeInvalid, "The flow needs a name.")
		return "", false
	}
	if utf8.RuneCountInString(name) > MaxNameLength {
		svc.Error(w, http.StatusBadRequest, svc.CodeInvalid, fmt.Sprintf("The name can have up to %d characters.", MaxNameLength))
		return "", false
	}
	return name, true
}

func (a *App) list(w http.ResponseWriter, r *http.Request, id svc.Identity) {
	rows, err := a.DB.Query(r.Context(), `SELECT `+columns+` FROM flows
		WHERE org_id = $1 OR is_example ORDER BY is_example, updated_at DESC, id`, id.OrgID)
	if err != nil {
		svc.Error(w, http.StatusInternalServerError, svc.CodeUnavailable, "Could not read the flows.")
		return
	}
	defer rows.Close()
	// Quien no ve flujos recibe solo los ejemplos y, si ve bots, el nombre de cada flujo para
	// saber cuál usa cada bot.
	out := struct {
		Flows    []Flow       `json:"flows"`
		Options  []FlowOption `json:"options"`
		Examples []Flow       `json:"examples"`
	}{Flows: []Flow{}, Options: []FlowOption{}, Examples: []Flow{}}
	seeFlows, seeOptions := id.Can("flows.view"), id.Can("bots.view")
	for rows.Next() {
		f, err := scanFlow(rows)
		if err != nil {
			svc.Error(w, http.StatusInternalServerError, svc.CodeUnavailable, "Could not read the flows.")
			return
		}
		switch {
		case f.IsExample:
			out.Examples = append(out.Examples, f)
		default:
			if seeFlows {
				out.Flows = append(out.Flows, f)
			}
			if seeOptions {
				out.Options = append(out.Options, FlowOption{ID: f.ID, Name: f.Name})
			}
		}
	}
	if rows.Err() != nil {
		svc.Error(w, http.StatusInternalServerError, svc.CodeUnavailable, "Could not read the flows.")
		return
	}
	svc.JSON(w, http.StatusOK, out)
}

func (a *App) get(w http.ResponseWriter, r *http.Request, id svc.Identity) {
	if !svc.Allowed(w, id, "flows.view") {
		return
	}
	f, err := a.find(r.Context(), id.OrgID, r.PathValue("id"))
	if notFound(w, err) {
		return
	}
	svc.JSON(w, http.StatusOK, f)
}

// DefaultDefinition es el flujo con el que arranca uno nuevo.
const DefaultDefinition = `{"start":"start","nodes":{
"start":{"message":"Hi! How can we help you?","position":{"x":0,"y":40},"options":[{"label":"I want more information","next":"reply"}]},
"reply":{"message":"Tell us what you need and we'll answer here.","position":{"x":340,"y":40},"options":[]}}}`

func (a *App) insert(ctx context.Context, id svc.Identity, name, description string, definition []byte) (Flow, error) {
	return scanFlow(a.DB.QueryRow(ctx, `INSERT INTO flows (id, org_id, name, description, definition, created_by)
		VALUES ($1, $2, $3, $4, $5, $6) RETURNING `+columns,
		svc.NewID("f"), id.OrgID, name, description, definition, id.UserID))
}

func (a *App) create(w http.ResponseWriter, r *http.Request, id svc.Identity) {
	if !svc.Allowed(w, id, "flows.create") {
		return
	}
	var req struct {
		Name string `json:"name"`
	}
	if !svc.Decode(w, r, &req) {
		return
	}
	name, ok := cleanName(w, req.Name)
	if !ok {
		return
	}
	f, err := a.insert(r.Context(), id, name, "", []byte(DefaultDefinition))
	if err != nil {
		svc.Error(w, http.StatusInternalServerError, svc.CodeUnavailable, "Could not create the flow.")
		return
	}
	svc.JSON(w, http.StatusCreated, f)
}

// check valida la definición con engine. Si responde false, ya escribió el error.
func (a *App) check(w http.ResponseWriter, ctx context.Context, orgID string, definition json.RawMessage) bool {
	issues, err := a.issues(ctx, orgID, definition)
	if err != nil {
		svc.Pass(w, err)
		return false
	}
	if len(issues) > 0 {
		noun := "issues"
		if len(issues) == 1 {
			noun = "issue"
		}
		svc.Error(w, http.StatusBadRequest, svc.CodeInvalid, fmt.Sprintf("This flow has %d %s to fix.", len(issues), noun))
		return false
	}
	return true
}

func (a *App) issues(ctx context.Context, orgID string, definition json.RawMessage) ([]Issue, error) {
	if len(definition) == 0 || string(definition) == "null" {
		return []Issue{{Message: "The flow is empty."}}, nil
	}
	var res struct {
		Issues []Issue `json:"issues"`
	}
	if err := a.Engine.Do(ctx, http.MethodPost, "/v1/flows/validate", nil, map[string]any{"flow": definition}, &res); err != nil {
		var call *svc.CallError
		if errors.As(err, &call) && call.Status == http.StatusBadRequest {
			return []Issue{{Message: "The flow is not in a valid format."}}, nil
		}
		return nil, err
	}
	// Cada paso de API o de IA tiene que usar una conexión de la organización.
	var shape struct {
		Nodes map[string]struct {
			Kind         string `json:"kind"`
			ConnectionID string `json:"connectionId"`
		} `json:"nodes"`
	}
	if json.Unmarshal(definition, &shape) == nil {
		checks := []struct {
			kind    string
			list    func(ctx context.Context, orgID string) ([]string, error)
			message string
		}{
			{"api", a.APIConnections, "This API connection no longer exists. Choose another one."},
			{"ai", a.AIConnections, "This AI connection no longer exists. Choose another one."},
		}
		ids := make([]string, 0, len(shape.Nodes))
		for nodeID := range shape.Nodes {
			ids = append(ids, nodeID)
		}
		sort.Strings(ids)
		for _, c := range checks {
			if c.list == nil {
				continue
			}
			var known map[string]bool
			for _, nodeID := range ids {
				node := shape.Nodes[nodeID]
				if node.Kind != c.kind || node.ConnectionID == "" {
					continue
				}
				if known == nil {
					list, err := c.list(ctx, orgID)
					if err != nil {
						return nil, err
					}
					known = map[string]bool{}
					for _, id := range list {
						known[id] = true
					}
				}
				if !known[node.ConnectionID] {
					id := nodeID
					res.Issues = append(res.Issues, Issue{NodeID: &id, Message: c.message})
				}
			}
		}
	}
	if res.Issues == nil {
		res.Issues = []Issue{}
	}
	return res.Issues, nil
}

func (a *App) save(w http.ResponseWriter, r *http.Request, id svc.Identity) {
	current, err := a.find(r.Context(), id.OrgID, r.PathValue("id"))
	if notFound(w, err) {
		return
	}
	if current.IsExample {
		svc.Error(w, http.StatusForbidden, svc.CodeForbidden, "Example flows are read-only.")
		return
	}
	if !svc.Allowed(w, id, "flows.edit") {
		return
	}
	var req struct {
		Name       string          `json:"name"`
		Definition json.RawMessage `json:"definition"`
		// Version es el updatedAt del flujo que se leyó. Si llega y el flujo cambió desde
		// entonces, no se guarda: así un guardado no pisa otro hecho mientras tanto.
		Version *int64 `json:"version"`
	}
	if !svc.Decode(w, r, &req) {
		return
	}
	name, ok := cleanName(w, req.Name)
	if !ok || !a.check(w, r.Context(), id.OrgID, req.Definition) {
		return
	}
	// updated_at sube al menos 1 ms en cada guardado, así dos guardados seguidos
	// nunca tienen la misma versión. La versión es updated_at en milisegundos, igual
	// que UnixMilli en scanFlow.
	f, err := scanFlow(a.DB.QueryRow(r.Context(), `UPDATE flows SET name = $3, definition = $4,
			updated_at = greatest(now(), updated_at + interval '1 millisecond')
		WHERE id = $1 AND org_id = $2
			AND ($5::bigint IS NULL OR floor(extract(epoch FROM updated_at) * 1000)::bigint = $5)
		RETURNING `+columns, current.ID, id.OrgID, name, []byte(req.Definition), req.Version))
	if errors.Is(err, pgx.ErrNoRows) && req.Version != nil {
		// Sin filas puede ser otra versión o que lo borraron mientras tanto.
		_, err = a.find(r.Context(), id.OrgID, current.ID)
		if err == nil {
			svc.Error(w, http.StatusConflict, svc.CodeConflict, "This flow changed since you opened it, so nothing was saved. Open it again to see the latest version.")
			return
		}
	} else if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		svc.Error(w, http.StatusInternalServerError, svc.CodeUnavailable, "Could not save the flow.")
		return
	}
	if notFound(w, err) {
		return
	}
	svc.JSON(w, http.StatusOK, f)
}

func (a *App) duplicate(w http.ResponseWriter, r *http.Request, id svc.Identity) {
	if !svc.Allowed(w, id, "flows.create") {
		return
	}
	source, err := a.find(r.Context(), id.OrgID, r.PathValue("id"))
	if notFound(w, err) {
		return
	}
	name := source.Name + " (copy)"
	if utf8.RuneCountInString(name) > MaxNameLength {
		name = string([]rune(name)[:MaxNameLength])
	}
	f, err := a.insert(r.Context(), id, name, source.Description, source.Definition)
	if err != nil {
		svc.Error(w, http.StatusInternalServerError, svc.CodeUnavailable, "Could not copy the flow.")
		return
	}
	svc.JSON(w, http.StatusCreated, f)
}

func (a *App) delete(w http.ResponseWriter, r *http.Request, id svc.Identity) {
	current, err := a.find(r.Context(), id.OrgID, r.PathValue("id"))
	if notFound(w, err) {
		return
	}
	if current.IsExample {
		svc.Error(w, http.StatusForbidden, svc.CodeForbidden, "Example flows can't be deleted.")
		return
	}
	if !svc.Allowed(w, id, "flows.delete") {
		return
	}
	if a.BotUsage != nil {
		n, err := a.BotUsage(r.Context(), id.OrgID, current.ID)
		if err != nil {
			svc.Pass(w, err)
			return
		}
		if n > 0 {
			svc.Error(w, http.StatusConflict, svc.CodeConflict, "This flow can't be deleted because a bot uses it.")
			return
		}
	}
	if _, err := a.DB.Exec(r.Context(), `DELETE FROM flows WHERE id = $1 AND org_id = $2`, current.ID, id.OrgID); err != nil {
		svc.Error(w, http.StatusInternalServerError, svc.CodeUnavailable, "Could not delete the flow.")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *App) validate(w http.ResponseWriter, r *http.Request, id svc.Identity) {
	if !svc.Allowed(w, id, "flows.view") {
		return
	}
	var req struct {
		Definition json.RawMessage `json:"definition"`
	}
	if !svc.Decode(w, r, &req) {
		return
	}
	issues, err := a.issues(r.Context(), id.OrgID, req.Definition)
	if err != nil {
		svc.Pass(w, err)
		return
	}
	svc.JSON(w, http.StatusOK, map[string]any{"issues": issues})
}

// simulate es el chat de prueba: nunca llama a APIs ni guarda nada. Los pasos de IA sí
// responden con el modelo de la conexión, salvo cuando se simula un fallo.
func (a *App) simulate(w http.ResponseWriter, r *http.Request, id svc.Identity) {
	if !svc.Allowed(w, id, "flows.view") {
		return
	}
	var req struct {
		Definition json.RawMessage `json:"definition"`
		State      json.RawMessage `json:"state"`
		Input      string          `json:"input"`
		APIMode    string          `json:"apiMode"`
	}
	if !svc.Decode(w, r, &req) {
		return
	}
	switch req.APIMode {
	case "", "sample", "empty", "error":
	default:
		svc.Error(w, http.StatusBadRequest, svc.CodeInvalid, "The test chat can only simulate API answers.")
		return
	}
	if !a.check(w, r.Context(), id.OrgID, req.Definition) {
		return
	}
	state := req.State
	if len(state) == 0 {
		state = json.RawMessage(`{"nodeId":null}`)
	}
	aiMode := "live"
	if req.APIMode == "error" {
		aiMode = "error"
	}
	engine := a.Simulator
	if engine == nil {
		engine = a.Engine
	}
	var out json.RawMessage
	err := engine.Do(r.Context(), http.MethodPost, "/v1/flows/step", nil, map[string]any{
		"flow": req.Definition, "state": state, "input": req.Input,
		"apiMode": req.APIMode, "aiMode": aiMode, "orgId": id.OrgID,
	}, &out)
	if err != nil {
		var call *svc.CallError
		if errors.As(err, &call) && call.Status < 500 {
			svc.Error(w, http.StatusBadRequest, svc.CodeInvalid, call.Message)
			return
		}
		svc.Pass(w, err)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write(out)
}

// internalGet lo usan bots y conversations. Solo devuelve flujos propios de la organización.
func (a *App) internalGet(w http.ResponseWriter, r *http.Request) {
	f, err := scanFlow(a.DB.QueryRow(r.Context(), `SELECT `+columns+` FROM flows
		WHERE id = $1 AND org_id = $2`, r.PathValue("id"), r.PathValue("org")))
	if notFound(w, err) {
		return
	}
	svc.JSON(w, http.StatusOK, f)
}

// internalIssues lo usa bots antes de asignar un flujo: dice cuántos problemas tiene.
func (a *App) internalIssues(w http.ResponseWriter, r *http.Request) {
	f, err := scanFlow(a.DB.QueryRow(r.Context(), `SELECT `+columns+` FROM flows
		WHERE id = $1 AND org_id = $2`, r.PathValue("id"), r.PathValue("org")))
	if notFound(w, err) {
		return
	}
	issues, err := a.issues(r.Context(), r.PathValue("org"), f.Definition)
	if err != nil {
		svc.Pass(w, err)
		return
	}
	svc.JSON(w, http.StatusOK, map[string]int{"issues": len(issues)})
}

// connectionUsage lo usan integrations y ai antes de borrar una conexión: devuelve un flujo
// con un paso de ese tipo ("api" o "ai") que la usa.
func (a *App) connectionUsage(kind string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var name string
		err := a.DB.QueryRow(r.Context(), `SELECT name FROM flows WHERE org_id = $1 AND EXISTS (
			SELECT 1 FROM jsonb_each(definition->'nodes') AS n(id, node)
			WHERE node->>'kind' = $3 AND node->>'connectionId' = $2) ORDER BY name LIMIT 1`,
			r.PathValue("org"), r.PathValue("id"), kind).Scan(&name)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			svc.Error(w, http.StatusInternalServerError, svc.CodeUnavailable, "Could not check the flows.")
			return
		}
		svc.JSON(w, http.StatusOK, map[string]string{"flow": name})
	}
}

package app

import (
	"context"
	"net/http"
	"slices"

	"github.com/jackc/pgx/v5"

	"github.com/Mont-AR/botear/pkg/svc"
)

// Tasks son las tareas que puede hacer una conexión: conversar en la barra (assistant), armar
// flujos (flows), conectar APIs y crear bots (setup) y responder a los contactos (replies). Las que
// no tienen una elegida usan la del asistente; el asistente, la primera conexión.
var Tasks = []string{"assistant", "flows", "setup", "replies"}

func (a *App) tasks(ctx context.Context, orgID string) (map[string]string, error) {
	out := make(map[string]string, len(Tasks))
	for _, task := range Tasks {
		out[task] = ""
	}
	rows, err := a.DB.Query(ctx, `SELECT task, connection_id FROM ai_tasks WHERE org_id = $1`, orgID)
	if err != nil {
		return nil, err
	}
	var task, connectionID string
	_, err = pgx.ForEachRow(rows, []any{&task, &connectionID}, func() error {
		out[task] = connectionID
		return nil
	})
	return out, err
}

// saveTasks reemplaza las conexiones elegidas. Una tarea vacía o que no viene queda sin elegir.
func (a *App) saveTasks(w http.ResponseWriter, r *http.Request, id svc.Identity) {
	if !requireOwner(w, id) {
		return
	}
	var in struct {
		Tasks map[string]string `json:"tasks"`
	}
	if !svc.Decode(w, r, &in) {
		return
	}
	for task := range in.Tasks {
		if !slices.Contains(Tasks, task) {
			svc.Error(w, http.StatusBadRequest, svc.CodeInvalid, "Unknown task for an AI connection.")
			return
		}
	}
	missing := false
	err := pgx.BeginFunc(r.Context(), a.DB, func(tx pgx.Tx) error {
		if _, err := tx.Exec(r.Context(), `DELETE FROM ai_tasks WHERE org_id = $1`, id.OrgID); err != nil {
			return err
		}
		for task, connectionID := range in.Tasks {
			if connectionID == "" {
				continue
			}
			tag, err := tx.Exec(r.Context(), `INSERT INTO ai_tasks (org_id, task, connection_id)
				SELECT org_id, $3, id FROM ai_connections WHERE org_id = $1 AND id = $2`, id.OrgID, connectionID, task)
			if err != nil {
				return err
			}
			if tag.RowsAffected() == 0 {
				missing = true
				return pgx.ErrNoRows
			}
		}
		return nil
	})
	if missing {
		svc.Error(w, http.StatusNotFound, svc.CodeNotFound, "This AI connection doesn't exist.")
		return
	}
	if err != nil {
		svc.Error(w, http.StatusInternalServerError, svc.CodeUnavailable, "Could not save which AI does each task.")
		return
	}
	tasks, err := a.tasks(r.Context(), id.OrgID)
	if err != nil {
		svc.Error(w, http.StatusInternalServerError, svc.CodeUnavailable, "Could not read which AI does each task.")
		return
	}
	svc.JSON(w, http.StatusOK, map[string]any{"tasks": tasks})
}

// Package app tiene la lógica del servicio conversations: recibe los mensajes de los
// contactos, responde con el flujo del bot y guarda las conversaciones.
package app

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/Mont-AR/botear/pkg/svc"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// MaxReplyLength es el largo máximo de una respuesta escrita por una persona.
const MaxReplyLength = 4000

// RuntimeBot es lo que devuelve bots en sus endpoints internos.
type RuntimeBot struct {
	ID           string            `json:"id"`
	OrgID        string            `json:"orgId"`
	Service      string            `json:"service"`
	FlowID       string            `json:"flowId"`
	Active       bool              `json:"active"`
	Connected    bool              `json:"connected"`
	Mode         string            `json:"mode"`
	ConnectorURL string            `json:"connectorUrl"`
	Config       map[string]string `json:"config"`
}

// Deps son los otros servicios que usa conversations. Son interfaces para poder probarlo.
type Deps interface {
	// Bot devuelve un bot con su configuración.
	Bot(ctx context.Context, botID string) (RuntimeBot, error)
	// PollingBots devuelve los bots activos y conectados en modo consulta.
	PollingBots(ctx context.Context) ([]RuntimeBot, error)
	// Flow devuelve la definición del flujo de la organización.
	Flow(ctx context.Context, orgID, flowID string) (json.RawMessage, error)
	// Member devuelve lo que puede hacer un miembro de la organización (404 si no es miembro).
	Member(ctx context.Context, orgID, userID string) (svc.Identity, error)
}

// App es el servicio conversations.
type App struct {
	DB     *pgxpool.Pool
	Deps   Deps
	Engine *svc.Client
	// ConnectorToken es el token que piden los conectores (Authorization: Bearer).
	ConnectorToken string
	// locks deja atender una conversación a la vez, en orden.
	locks keyLocks
	// polling son los bots que se están consultando.
	polling sync.Map
}

// Conversation es una conversación tal como la ve el frontend.
type Conversation struct {
	ID            string         `json:"id"`
	BotID         string         `json:"botId"`
	ContactName   string         `json:"contactName"`
	Contact       string         `json:"contact"`
	CurrentNode   *string        `json:"currentNode"`
	Variables     map[string]any `json:"variables"`
	HandledBy     string         `json:"handledBy"`
	AssignedTo    *string        `json:"assignedTo"`
	LastInboundAt *int64         `json:"lastInboundAt"`
}

// Author es quién escribió un mensaje.
type Author struct {
	Kind   string `json:"kind"`
	UserID string `json:"userId,omitempty"`
	Name   string `json:"name,omitempty"`
}

// Message es un mensaje tal como lo ve el frontend.
type Message struct {
	ID             string  `json:"id"`
	ConversationID string  `json:"conversationId"`
	Direction      string  `json:"direction"`
	Author         Author  `json:"author"`
	Body           string  `json:"body"`
	Status         *string `json:"status"`
	Error          *string `json:"error"`
	CreatedAt      int64   `json:"createdAt"`
}

// Routes arma las rutas del servicio. /webhooks/ no exige el token interno: lo valida el conector.
func (a *App) Routes(internalToken string) http.Handler {
	api := http.NewServeMux()
	svc.Health(api)
	api.HandleFunc("GET /v1/conversations", svc.Authed(a.list))
	api.HandleFunc("POST /v1/conversations/{id}/take-over", svc.Authed(a.takeOver))
	api.HandleFunc("POST /v1/conversations/{id}/hand-back", svc.Authed(a.handBack))
	api.HandleFunc("PUT /v1/conversations/{id}/assignee", svc.Authed(a.assign))
	api.HandleFunc("POST /v1/conversations/{id}/messages", svc.Authed(a.reply))
	api.HandleFunc("DELETE /v1/conversations/{id}", svc.Authed(a.delete))
	api.HandleFunc("DELETE /internal/bots/{botId}", a.deleteBot)
	api.HandleFunc("POST /internal/orgs/{org}/assignments/release", a.releaseAssignments)
	protected := svc.RequireInternalToken(internalToken, api)

	root := http.NewServeMux()
	root.HandleFunc("POST /webhooks/{botId}", a.webhook)
	root.HandleFunc("GET /webhooks/{botId}", a.webhook)
	root.Handle("/", protected)
	return root
}

const convColumns = `id, bot_id, contact_name, contact_handle, contact_id, current_node, variables, handled_by, assigned_to, last_inbound_at`

func scanConversation(row pgx.Row) (Conversation, error) {
	var c Conversation
	var handle, contactID string
	var last *time.Time
	err := row.Scan(&c.ID, &c.BotID, &c.ContactName, &handle, &contactID, &c.CurrentNode, &c.Variables, &c.HandledBy, &c.AssignedTo, &last)
	c.Contact = handle
	if c.Contact == "" {
		c.Contact = contactID
	}
	if c.ContactName == "" {
		c.ContactName = c.Contact
	}
	if c.Variables == nil {
		c.Variables = map[string]any{}
	}
	if last != nil {
		ms := last.UnixMilli()
		c.LastInboundAt = &ms
	}
	return c, err
}

const msgColumns = `id, conversation_id, direction, author_kind, author_user_id, author_name, body, status, error, created_at`

func scanMessage(row pgx.Row) (Message, error) {
	var m Message
	var userID, name *string
	var created time.Time
	err := row.Scan(&m.ID, &m.ConversationID, &m.Direction, &m.Author.Kind, &userID, &name, &m.Body, &m.Status, &m.Error, &created)
	if userID != nil {
		m.Author.UserID = *userID
	}
	if name != nil {
		m.Author.Name = *name
	}
	m.CreatedAt = created.UnixMilli()
	if m.Status != nil && *m.Status == "sending" {
		m.Status = nil
	}
	return m, err
}

func dbError(w http.ResponseWriter, err error) bool {
	if errors.Is(err, pgx.ErrNoRows) {
		svc.Error(w, http.StatusNotFound, svc.CodeNotFound, "That conversation doesn't exist.")
		return true
	}
	if err != nil {
		slog.Error("conversations: base de datos", "error", err)
		svc.Error(w, http.StatusInternalServerError, svc.CodeUnavailable, "Could not read the conversations.")
		return true
	}
	return false
}

// maxListed es cuántas conversaciones recientes, y cuántas que atiende una persona, van en la bandeja.
const maxListed = 200

// list devuelve las conversaciones de la organización y sus mensajes, de las más recientes. hidden dice
// cuántas más hay.
func (a *App) list(w http.ResponseWriter, r *http.Request, id svc.Identity) {
	ctx := r.Context()
	// Solo las de los bots donde puede ver conversaciones: si las ve por defecto, menos los
	// bots donde no; si no, solo los bots donde sí.
	byDefault, bots := id.BotsWith("conversations.view")
	// Las 200 más recientes y, aunque sean viejas, hasta 200 que esperan o atiende una persona.
	rows, err := a.DB.Query(ctx, `WITH visible AS (
			SELECT * FROM conversations WHERE org_id = $1 AND (($2 AND bot_id <> ALL($3)) OR (NOT $2 AND bot_id = ANY($3)))),
		shown AS (
			(SELECT id FROM visible ORDER BY updated_at DESC, id LIMIT $4)
			UNION
			(SELECT id FROM visible WHERE handled_by <> 'bot' ORDER BY handled_by = 'waiting' DESC, updated_at DESC, id LIMIT $4))
		SELECT `+convColumns+` FROM visible WHERE id IN (SELECT id FROM shown) ORDER BY updated_at DESC, id`, id.OrgID, byDefault, bots, maxListed)
	if dbError(w, err) {
		return
	}
	convs := []Conversation{}
	ids := []string{}
	for rows.Next() {
		c, err := scanConversation(rows)
		if err != nil {
			rows.Close()
			dbError(w, err)
			return
		}
		convs = append(convs, c)
		ids = append(ids, c.ID)
	}
	rows.Close()
	var total int
	if err := a.DB.QueryRow(ctx, `SELECT count(*) FROM conversations WHERE org_id = $1
		AND (($2 AND bot_id <> ALL($3)) OR (NOT $2 AND bot_id = ANY($3)))`, id.OrgID, byDefault, bots).Scan(&total); dbError(w, err) {
		return
	}
	// Los últimos 200 mensajes de cada conversación.
	rows, err = a.DB.Query(ctx, `SELECT `+msgColumns+` FROM (
		SELECT *, row_number() OVER (PARTITION BY conversation_id ORDER BY created_at DESC) AS n
		FROM messages WHERE conversation_id = ANY($1)) m WHERE n <= 200 ORDER BY created_at, id`, ids)
	if dbError(w, err) {
		return
	}
	defer rows.Close()
	msgs := []Message{}
	for rows.Next() {
		m, err := scanMessage(rows)
		if dbError(w, err) {
			return
		}
		msgs = append(msgs, m)
	}
	if dbError(w, rows.Err()) {
		return
	}
	svc.JSON(w, http.StatusOK, map[string]any{"conversations": convs, "messages": msgs, "hidden": max(0, total-len(convs))})
}

// allowedOn busca el bot de la conversación y responde 403 si no tiene el permiso en ese bot.
func (a *App) allowedOn(w http.ResponseWriter, r *http.Request, id svc.Identity, permission string) (string, bool) {
	var botID string
	err := a.DB.QueryRow(r.Context(), `SELECT bot_id FROM conversations WHERE id = $1 AND org_id = $2`, r.PathValue("id"), id.OrgID).Scan(&botID)
	if dbError(w, err) {
		return "", false
	}
	// Quien no puede verla tampoco se entera de que existe.
	if !id.CanOnBot("conversations.view", botID) {
		dbError(w, pgx.ErrNoRows)
		return "", false
	}
	return botID, svc.AllowedOnBot(w, id, permission, botID)
}

// takeOver: el bot deja de responder. Si quien la toma puede responder y nadie la tiene, queda
// asignada a él. Si no puede responder y nadie la tiene, queda esperando a alguien que pueda.
func (a *App) takeOver(w http.ResponseWriter, r *http.Request, id svc.Identity) {
	botID, ok := a.allowedOn(w, r, id, "conversations.edit")
	if !ok {
		return
	}
	c, err := scanConversation(a.DB.QueryRow(r.Context(), `UPDATE conversations
		SET handled_by = CASE WHEN $4 OR assigned_to IS NOT NULL THEN 'agent' ELSE 'waiting' END,
			assigned_to = CASE WHEN $4 THEN COALESCE(assigned_to, $3) ELSE assigned_to END, updated_at = now()
		WHERE id = $1 AND org_id = $2 RETURNING `+convColumns, r.PathValue("id"), id.OrgID, id.UserID, id.CanOnBot("conversations.create", botID)))
	if dbError(w, err) {
		return
	}
	svc.JSON(w, http.StatusOK, c)
}

// handBack: el bot sigue desde el próximo mensaje del contacto.
func (a *App) handBack(w http.ResponseWriter, r *http.Request, id svc.Identity) {
	if _, ok := a.allowedOn(w, r, id, "conversations.edit"); !ok {
		return
	}
	c, err := scanConversation(a.DB.QueryRow(r.Context(), `UPDATE conversations
		SET handled_by = 'bot', updated_at = now()
		WHERE id = $1 AND org_id = $2 RETURNING `+convColumns, r.PathValue("id"), id.OrgID))
	if dbError(w, err) {
		return
	}
	svc.JSON(w, http.StatusOK, c)
}

// assign asigna la conversación a un miembro que pueda responder en ese bot, o la deja sin
// asignar con null. Con el bot sigue con el bot; si esperaba a alguien, ahora la atiende quien
// la tiene; si la atendía una persona y queda sin nadie, vuelve a esperar a alguien.
func (a *App) assign(w http.ResponseWriter, r *http.Request, id svc.Identity) {
	var req struct {
		Assignee json.RawMessage `json:"assignee"`
	}
	if !svc.Decode(w, r, &req) {
		return
	}
	var assignee *string
	if req.Assignee == nil || json.Unmarshal(req.Assignee, &assignee) != nil || (assignee != nil && *assignee == "") {
		svc.Error(w, http.StatusBadRequest, svc.CodeInvalid, "Choose a member, or null to leave it unassigned.")
		return
	}
	botID, ok := a.allowedOn(w, r, id, "conversations.edit")
	if !ok {
		return
	}
	ctx := r.Context()
	if assignee != nil {
		if canReply, failed := a.canReply(ctx, w, id.OrgID, *assignee, botID); !canReply {
			if !failed {
				svc.Error(w, http.StatusBadRequest, svc.CodeInvalid, "That member can't answer conversations on this bot.")
			}
			return
		}
	}
	c, err := scanConversation(a.DB.QueryRow(ctx, `UPDATE conversations SET assigned_to = $3,
			handled_by = CASE
				WHEN $3::text IS NULL AND handled_by = 'agent' THEN 'waiting'
				WHEN $3::text IS NOT NULL AND handled_by = 'waiting' THEN 'agent'
				ELSE handled_by END,
			updated_at = now()
		WHERE id = $1 AND org_id = $2 RETURNING `+convColumns, r.PathValue("id"), id.OrgID, assignee))
	if dbError(w, err) {
		return
	}
	// Si su rol cambió mientras tanto, users pudo soltar las asignaciones antes de esta: se mira de
	// nuevo y, si ya no puede responder, se deshace. Si users no contesta, queda como está.
	if assignee != nil {
		if canReply, failed := a.canReply(ctx, nil, id.OrgID, *assignee, botID); !canReply && !failed {
			if c, err = scanConversation(a.DB.QueryRow(ctx, `UPDATE conversations
				SET assigned_to = NULL, handled_by = CASE WHEN handled_by = 'agent' THEN 'waiting' ELSE handled_by END, updated_at = now()
				WHERE id = $1 AND org_id = $2 AND assigned_to = $3 RETURNING `+convColumns, r.PathValue("id"), id.OrgID, *assignee)); err != nil && !errors.Is(err, pgx.ErrNoRows) {
				dbError(w, err)
				return
			}
			svc.Error(w, http.StatusConflict, svc.CodeConflict, "That member's permissions just changed. Try again.")
			return
		}
	}
	svc.JSON(w, http.StatusOK, c)
}

// canReply pregunta a users si ese miembro puede responder en ese bot. Si users falla, responde
// 502 (con w) y failed: no es un problema de la sesión de quien pidió.
func (a *App) canReply(ctx context.Context, w http.ResponseWriter, orgID, userID, botID string) (ok, failed bool) {
	member, err := a.Deps.Member(ctx, orgID, userID)
	var call *svc.CallError
	if errors.As(err, &call) && call.Status == http.StatusNotFound {
		return false, false
	}
	if err != nil {
		if w != nil {
			svc.Error(w, http.StatusBadGateway, svc.CodeUnavailable, "A Botear service is not available.")
		}
		return false, true
	}
	return member.OrgID == orgID && member.CanOnBot("conversations.create", botID), false
}

func (a *App) reply(w http.ResponseWriter, r *http.Request, id svc.Identity) {
	var req struct {
		Body string `json:"body"`
	}
	if !svc.Decode(w, r, &req) {
		return
	}
	body := strings.TrimSpace(svc.CleanText(req.Body))
	if body == "" || utf8.RuneCountInString(body) > MaxReplyLength {
		svc.Error(w, http.StatusBadRequest, svc.CodeInvalid, "Write a message of up to 4000 characters.")
		return
	}
	ctx := r.Context()
	if _, ok := a.allowedOn(w, r, id, "conversations.create"); !ok {
		return
	}
	var convID, botID, contactID string
	err := a.DB.QueryRow(ctx, `SELECT id, bot_id, contact_id FROM conversations WHERE id = $1 AND org_id = $2`,
		r.PathValue("id"), id.OrgID).Scan(&convID, &botID, &contactID)
	if dbError(w, err) {
		return
	}
	bot, err := a.Deps.Bot(ctx, botID)
	if err != nil {
		svc.Pass(w, err)
		return
	}
	// Desde acá termina aunque quien respondió cierre la página: lo que se envía queda guardado.
	ctx = context.WithoutCancel(ctx)
	status, sendErr := a.send(ctx, bot, contactID, body, nil)
	// Quien responde toma la conversación. Un mensaje rechazado nunca llegó, así que no cambia quién atiende.
	if sendErr == nil {
		if _, err := a.DB.Exec(ctx, `UPDATE conversations SET handled_by = 'agent', assigned_to = COALESCE(assigned_to, $2), updated_at = now() WHERE id = $1`, convID, id.UserID); err != nil {
			dbError(w, err)
			return
		}
	}
	m, err := scanMessage(a.DB.QueryRow(ctx, `INSERT INTO messages (id, conversation_id, bot_id, direction, author_kind, author_user_id, body, status, error)
		VALUES ($1, $2, $3, 'out', 'human', $4, $5, $6, $7) RETURNING `+msgColumns,
		svc.NewID("m"), convID, botID, id.UserID, body, status, sendErr))
	if dbError(w, err) {
		return
	}
	svc.JSON(w, http.StatusCreated, m)
}

func (a *App) delete(w http.ResponseWriter, r *http.Request, id svc.Identity) {
	if _, ok := a.allowedOn(w, r, id, "conversations.delete"); !ok {
		return
	}
	tag, err := a.DB.Exec(r.Context(), `DELETE FROM conversations WHERE id = $1 AND org_id = $2`, r.PathValue("id"), id.OrgID)
	if dbError(w, err) {
		return
	}
	if tag.RowsAffected() == 0 {
		dbError(w, pgx.ErrNoRows)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// deleteBot lo llama bots al borrar un bot.
func (a *App) deleteBot(w http.ResponseWriter, r *http.Request) {
	botID := r.PathValue("botId")
	if _, err := a.DB.Exec(r.Context(), `DELETE FROM conversations WHERE bot_id = $1`, botID); dbError(w, err) {
		return
	}
	if _, err := a.DB.Exec(r.Context(), `DELETE FROM poll_cursors WHERE bot_id = $1`, botID); dbError(w, err) {
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// releaseAssignments lo llama users cuando cambian roles o miembros. Una conversación asignada a
// quien ya no puede responder en ese bot vuelve a esperar a alguien: si no, el contacto queda
// sin respuesta, porque el bot no contesta y esa persona no puede.
func (a *App) releaseAssignments(w http.ResponseWriter, r *http.Request) {
	var in svc.ReplyAccess
	if !svc.Decode(w, r, &in) {
		return
	}
	if in.Members == nil {
		svc.Error(w, http.StatusBadRequest, svc.CodeInvalid, "Send the members.")
		return
	}
	org := r.PathValue("org")
	ctx := r.Context()
	rows, err := a.DB.Query(ctx, `SELECT id, bot_id, assigned_to FROM conversations WHERE org_id = $1 AND assigned_to IS NOT NULL`, org)
	if dbError(w, err) {
		return
	}
	var ids, who []string
	for rows.Next() {
		var convID, botID, assignee string
		if err := rows.Scan(&convID, &botID, &assignee); err != nil {
			rows.Close()
			dbError(w, err)
			return
		}
		if !in.CanReply(assignee, botID) {
			ids, who = append(ids, convID), append(who, assignee)
		}
	}
	rows.Close()
	if dbError(w, rows.Err()) {
		return
	}
	// Solo si sigue asignada a la misma persona: si alguien la reasignó mientras tanto, queda.
	tag, err := a.DB.Exec(ctx, `UPDATE conversations c
		SET assigned_to = NULL, handled_by = CASE WHEN c.handled_by = 'agent' THEN 'waiting' ELSE c.handled_by END, updated_at = now()
		FROM unnest($1::text[], $2::text[]) AS x(id, who)
		WHERE c.id = x.id AND c.assigned_to = x.who AND c.org_id = $3`, ids, who, org)
	if dbError(w, err) {
		return
	}
	svc.JSON(w, http.StatusOK, map[string]int64{"released": tag.RowsAffected()})
}

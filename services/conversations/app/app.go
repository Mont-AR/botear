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
}

// App es el servicio conversations.
type App struct {
	DB     *pgxpool.Pool
	Deps   Deps
	Engine *svc.Client
	// ConnectorToken es el token que piden los conectores (Authorization: Bearer).
	ConnectorToken string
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
	api.HandleFunc("POST /v1/conversations/{id}/messages", svc.Authed(a.reply))
	api.HandleFunc("DELETE /v1/conversations/{id}", svc.Authed(a.delete))
	api.HandleFunc("DELETE /internal/bots/{botId}", a.deleteBot)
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

// list devuelve las conversaciones de la organización y sus mensajes, de las más recientes.
func (a *App) list(w http.ResponseWriter, r *http.Request, id svc.Identity) {
	ctx := r.Context()
	rows, err := a.DB.Query(ctx, `SELECT `+convColumns+` FROM conversations WHERE org_id = $1
		ORDER BY updated_at DESC, id LIMIT 200`, id.OrgID)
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
	svc.JSON(w, http.StatusOK, map[string]any{"conversations": convs, "messages": msgs})
}

// Por ahora cualquier miembro atiende conversaciones; solo el dueño las borra.

func (a *App) takeOver(w http.ResponseWriter, r *http.Request, id svc.Identity) {
	c, err := scanConversation(a.DB.QueryRow(r.Context(), `UPDATE conversations
		SET handled_by = 'agent', assigned_to = COALESCE(assigned_to, $3), updated_at = now()
		WHERE id = $1 AND org_id = $2 RETURNING `+convColumns, r.PathValue("id"), id.OrgID, id.UserID))
	if dbError(w, err) {
		return
	}
	svc.JSON(w, http.StatusOK, c)
}

// handBack: el bot sigue desde el próximo mensaje del contacto.
func (a *App) handBack(w http.ResponseWriter, r *http.Request, id svc.Identity) {
	c, err := scanConversation(a.DB.QueryRow(r.Context(), `UPDATE conversations
		SET handled_by = 'bot', updated_at = now()
		WHERE id = $1 AND org_id = $2 RETURNING `+convColumns, r.PathValue("id"), id.OrgID))
	if dbError(w, err) {
		return
	}
	svc.JSON(w, http.StatusOK, c)
}

func (a *App) reply(w http.ResponseWriter, r *http.Request, id svc.Identity) {
	var req struct {
		Body string `json:"body"`
	}
	if !svc.Decode(w, r, &req) {
		return
	}
	body := strings.TrimSpace(req.Body)
	if body == "" || utf8.RuneCountInString(body) > MaxReplyLength {
		svc.Error(w, http.StatusBadRequest, svc.CodeInvalid, "Write a message of up to 4000 characters.")
		return
	}
	ctx := r.Context()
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
	status, sendErr := a.send(ctx, bot, contactID, body, nil)
	// Quien responde toma la conversación.
	if _, err := a.DB.Exec(ctx, `UPDATE conversations SET handled_by = 'agent', assigned_to = COALESCE(assigned_to, $2), updated_at = now() WHERE id = $1`, convID, id.UserID); err != nil {
		dbError(w, err)
		return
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
	if !id.IsOwner() {
		svc.Error(w, http.StatusForbidden, svc.CodeForbidden, "Only the owner can delete conversations.")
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

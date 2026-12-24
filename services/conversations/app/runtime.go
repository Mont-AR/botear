package app

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/Mont-AR/botear/pkg/svc"
	"github.com/jackc/pgx/v5"
)

// Event es un evento normalizado de un conector (contracts/channel/v1.md).
type Event struct {
	Type       string `json:"type"`
	ExternalID string `json:"externalId"`
	Contact    struct {
		ID     string `json:"id"`
		Name   string `json:"name"`
		Handle string `json:"handle"`
	} `json:"contact"`
	Text string `json:"text"`
}

type stepResult struct {
	State struct {
		NodeID    *string        `json:"nodeId"`
		Variables map[string]any `json:"variables"`
	} `json:"state"`
	Replies []string `json:"replies"`
	Options []string `json:"options"`
	Handoff bool     `json:"handoff"`
}

// permanent indica un error que no se arregla reintentando (por ejemplo, el flujo ya no existe).
func permanent(err error) bool {
	var call *svc.CallError
	return errors.As(err, &call) && call.Status >= 400 && call.Status < 500
}

// MaxWebhookBytes es lo más que puede pesar un webhook: Meta manda hasta 3 MB.
const MaxWebhookBytes = 3 << 20

// eventTimeout es lo máximo que se atiende un evento. El motor tiene su propio límite, más corto.
const eventTimeout = 2 * time.Minute

// errBusy: otro pedido está atendiendo ese mismo mensaje.
var errBusy = errors.New("ese mensaje ya se está atendiendo")

// clean quita de un evento los caracteres que la base no guarda.
func (ev *Event) clean() {
	for _, s := range []*string{&ev.ExternalID, &ev.Contact.ID, &ev.Contact.Name, &ev.Contact.Handle, &ev.Text} {
		*s = svc.CleanText(*s)
	}
}

// clean hace lo mismo con lo que devuelve el motor: una API puede dejar cualquier cosa en una variable.
func (s *stepResult) clean() {
	if s.State.NodeID != nil {
		*s.State.NodeID = svc.CleanText(*s.State.NodeID)
	}
	for i := range s.Replies {
		s.Replies[i] = svc.CleanText(s.Replies[i])
	}
	for i := range s.Options {
		s.Options[i] = svc.CleanText(s.Options[i])
	}
	if vars, ok := cleanValue(s.State.Variables).(map[string]any); ok {
		s.State.Variables = vars
	}
}

func cleanValue(v any) any {
	switch v := v.(type) {
	case string:
		return svc.CleanText(v)
	case []any:
		for i := range v {
			v[i] = cleanValue(v[i])
		}
	case map[string]any:
		out := make(map[string]any, len(v))
		for k, item := range v {
			out[svc.CleanText(k)] = cleanValue(item)
		}
		return out
	}
	return v
}

func (a *App) connector(bot RuntimeBot) *svc.Client {
	c := svc.NewClient(bot.ConnectorURL, a.ConnectorToken)
	c.Bearer = true
	return c
}

// send envía un mensaje y devuelve el estado y el error que se guardan con él.
// El error del servicio se guarda; la configuración nunca.
func (a *App) send(ctx context.Context, bot RuntimeBot, to, text string, options []string) (string, *string) {
	if options == nil {
		options = []string{}
	}
	err := a.connector(bot).Do(ctx, http.MethodPost, "/v1/send", nil,
		map[string]any{"config": bot.Config, "to": to, "message": map[string]any{"text": text, "options": options}}, nil)
	if err != nil {
		msg := "The message could not be sent."
		var call *svc.CallError
		if errors.As(err, &call) && call.Message != "" {
			msg = call.Message
		}
		slog.Warn("conversations: no se pudo enviar", "bot", bot.ID, "error", msg)
		return "failed", &msg
	}
	return "delivered", nil
}

// Process atiende un evento: guarda el mensaje, calcula la respuesta y la envía.
// Un evento repetido se descarta. Si devuelve un error, no se guardó nada y se puede reintentar.
// Termina aunque se cancele ctx: cortar a la mitad dejaría respuestas enviadas y sin guardar, que
// el reintento volvería a mandar.
func (a *App) Process(ctx context.Context, bot RuntimeBot, ev Event) error {
	ev.clean()
	if (ev.Type != "message" && ev.Type != "unsupported") || ev.Contact.ID == "" || ev.ExternalID == "" {
		return nil
	}
	// Un reintento que llega antes de terminar no espera ocupando una conexión a la base.
	key := bot.ID + "\x00" + ev.ExternalID
	if _, busy := a.busy.LoadOrStore(key, true); busy {
		return errBusy
	}
	defer a.busy.Delete(key)
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), eventTimeout)
	defer cancel()
	tx, err := a.DB.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	// El upsert bloquea la fila: los mensajes de un mismo contacto se atienden de a uno.
	var convID, handledBy string
	var node *string
	var variables map[string]any
	err = tx.QueryRow(ctx, `INSERT INTO conversations (id, org_id, bot_id, contact_id, contact_name, contact_handle)
		VALUES ($1, $2, $3, $4, $5, $6)
		ON CONFLICT (bot_id, contact_id) DO UPDATE SET
			contact_name = COALESCE(NULLIF(EXCLUDED.contact_name, ''), conversations.contact_name),
			contact_handle = COALESCE(NULLIF(EXCLUDED.contact_handle, ''), conversations.contact_handle)
		RETURNING id, current_node, variables, handled_by`,
		svc.NewID("c"), bot.OrgID, bot.ID, ev.Contact.ID, ev.Contact.Name, ev.Contact.Handle).Scan(&convID, &node, &variables, &handledBy)
	if err != nil {
		return err
	}
	body := ev.Text
	if ev.Type == "unsupported" || body == "" {
		body = "(unsupported message)"
	}
	tag, err := tx.Exec(ctx, `INSERT INTO messages (id, conversation_id, bot_id, direction, author_kind, body, external_id)
		VALUES ($1, $2, $3, 'in', 'contact', $4, $5)
		ON CONFLICT (bot_id, external_id) WHERE external_id IS NOT NULL DO NOTHING`,
		svc.NewID("m"), convID, bot.ID, body, ev.ExternalID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return nil // repetido
	}
	if _, err := tx.Exec(ctx, `UPDATE conversations SET last_inbound_at = now(), updated_at = now() WHERE id = $1`, convID); err != nil {
		return err
	}
	if ev.Type != "message" || handledBy != "bot" || !bot.Active {
		return tx.Commit(ctx)
	}

	def, err := a.Deps.Flow(ctx, bot.OrgID, bot.FlowID)
	var res stepResult
	if err == nil {
		// Los pasos de API y de IA usan de verdad las conexiones de la organización del bot.
		err = a.Engine.Do(ctx, http.MethodPost, "/v1/flows/step", nil, map[string]any{
			"flow": def, "state": map[string]any{"nodeId": node, "variables": variables}, "input": ev.Text,
			"apiMode": "live", "aiMode": "live", "orgId": bot.OrgID,
		}, &res)
	}
	if err != nil {
		if permanent(err) {
			slog.Error("conversations: no se pudo responder", "bot", bot.ID, "error", err)
			return tx.Commit(ctx)
		}
		return err
	}
	res.clean()
	// El motor puede tardar: si mientras tanto pausaron el bot, el mensaje queda guardado sin responder.
	if now, err := a.Deps.Bot(ctx, bot.ID); permanent(err) || err == nil && !now.Active {
		return tx.Commit(ctx)
	}
	for i, text := range res.Replies {
		var options []string
		if i == len(res.Replies)-1 {
			options = res.Options
		}
		status, sendErr := a.send(ctx, bot, ev.Contact.ID, text, options)
		if _, err := tx.Exec(ctx, `INSERT INTO messages (id, conversation_id, bot_id, direction, author_kind, body, status, error)
			VALUES ($1, $2, $3, 'out', 'bot', $4, $5, $6)`, svc.NewID("m"), convID, bot.ID, text, status, sendErr); err != nil {
			return err
		}
	}
	handled := "bot"
	if res.Handoff {
		handled = "waiting"
	}
	if res.State.Variables == nil {
		res.State.Variables = map[string]any{}
	}
	if _, err := tx.Exec(ctx, `UPDATE conversations SET current_node = $2, variables = $3, handled_by = $4, updated_at = now() WHERE id = $1`,
		convID, res.State.NodeID, res.State.Variables, handled); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// webhook recibe lo que manda el servicio de mensajería. El conector valida la firma.
// Con GET, el servicio verifica la URL: pasa mientras se prueba la conexión, así que el bot todavía
// puede no figurar como conectado, y nunca se atienden mensajes.
func (a *App) webhook(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	bot, err := a.Deps.Bot(ctx, r.PathValue("botId"))
	if err != nil {
		var call *svc.CallError
		if errors.As(err, &call) && call.Status == http.StatusNotFound {
			svc.Error(w, http.StatusNotFound, svc.CodeNotFound, "Unknown bot.")
			return
		}
		svc.Error(w, http.StatusServiceUnavailable, svc.CodeUnavailable, "Try again later.")
		return
	}
	verifying := r.Method == http.MethodGet
	if !verifying && (bot.Mode != "webhook" || !bot.Connected) {
		svc.Error(w, http.StatusNotFound, svc.CodeNotFound, "Unknown bot.")
		return
	}
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, MaxWebhookBytes))
	if err != nil {
		svc.Error(w, http.StatusRequestEntityTooLarge, svc.CodeInvalid, "Too large.")
		return
	}
	headers := map[string]string{}
	for k, v := range r.Header {
		// Los internos los pone el gateway y no son para el conector.
		if len(v) > 0 && !strings.HasPrefix(k, svc.HeaderPrefix) {
			headers[k] = v[0]
		}
	}
	query := map[string]string{}
	for k, v := range r.URL.Query() {
		if len(v) > 0 {
			query[k] = v[0]
		}
	}
	var res struct {
		Events  []Event `json:"events"`
		Respond *struct {
			Status      int    `json:"status"`
			ContentType string `json:"contentType"`
			Body        string `json:"body"`
		} `json:"respond"`
	}
	err = a.connector(bot).Do(ctx, http.MethodPost, "/v1/inbound", nil, map[string]any{
		"config":  bot.Config,
		"request": map[string]any{"method": r.Method, "query": query, "headers": headers, "body": base64.StdEncoding.EncodeToString(raw)},
	}, &res)
	if err != nil {
		var call *svc.CallError
		if errors.As(err, &call) && (call.Status == http.StatusUnauthorized || call.Status == http.StatusBadRequest) {
			svc.Error(w, call.Status, svc.CodeForbidden, "Rejected.")
			return
		}
		svc.Error(w, http.StatusServiceUnavailable, svc.CodeUnavailable, "Try again later.")
		return
	}
	if verifying {
		res.Events = nil
	}
	for _, ev := range res.Events {
		if err := a.Process(ctx, bot, ev); err != nil {
			if errors.Is(err, errBusy) {
				svc.Error(w, http.StatusServiceUnavailable, svc.CodeUnavailable, "Try again later.")
				return
			}
			slog.Error("conversations: webhook", "bot", bot.ID, "error", err)
			// El servicio vuelve a mandar el webhook; los mensajes ya atendidos se descartan.
			svc.Error(w, http.StatusServiceUnavailable, svc.CodeUnavailable, "Try again later.")
			return
		}
	}
	if res.Respond != nil && res.Respond.Status >= 200 && res.Respond.Status <= 599 {
		w.Header().Set("Content-Type", res.Respond.ContentType)
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.WriteHeader(res.Respond.Status)
		_, _ = io.WriteString(w, res.Respond.Body)
		return
	}
	svc.JSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// PollOnce consulta una vez a cada bot en modo consulta.
func (a *App) PollOnce(ctx context.Context) {
	bots, err := a.Deps.PollingBots(ctx)
	if err != nil {
		slog.Warn("conversations: no se pudo leer los bots", "error", err)
		return
	}
	for _, bot := range bots {
		if err := a.pollBot(ctx, bot); err != nil {
			slog.Warn("conversations: consulta", "bot", bot.ID, "error", err)
		}
	}
}

func (a *App) pollBot(ctx context.Context, bot RuntimeBot) error {
	var cursor string
	err := a.DB.QueryRow(ctx, `SELECT cursor FROM poll_cursors WHERE bot_id = $1`, bot.ID).Scan(&cursor)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	var res struct {
		Events []Event `json:"events"`
		Cursor string  `json:"cursor"`
	}
	if err := a.connector(bot).Do(ctx, http.MethodPost, "/v1/poll", nil, map[string]any{"config": bot.Config, "cursor": cursor}, &res); err != nil {
		return err
	}
	for _, ev := range res.Events {
		// Si falla, el cursor no avanza y la próxima consulta lo reintenta.
		if err := a.Process(ctx, bot, ev); err != nil {
			return err
		}
	}
	if res.Cursor != "" && res.Cursor != cursor {
		_, err = a.DB.Exec(ctx, `INSERT INTO poll_cursors (bot_id, cursor) VALUES ($1, $2)
			ON CONFLICT (bot_id) DO UPDATE SET cursor = $2, updated_at = now()`, bot.ID, res.Cursor)
	}
	return err
}

// RunPoller consulta cada intervalo hasta que se cancele ctx.
func (a *App) RunPoller(ctx context.Context, every time.Duration) {
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		a.PollOnce(ctx)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// ServiceDeps llama a bots, flows y users por HTTP.
type ServiceDeps struct {
	Bots  *svc.Client
	Flows *svc.Client
	Users *svc.Client
}

// Member implementa Deps.
func (d ServiceDeps) Member(ctx context.Context, orgID, userID string) (svc.Identity, error) {
	var id svc.Identity
	err := d.Users.Do(ctx, http.MethodGet, "/internal/orgs/"+url.PathEscape(orgID)+"/members/"+url.PathEscape(userID), nil, nil, &id)
	return id, err
}

// Bot implementa Deps.
func (d ServiceDeps) Bot(ctx context.Context, botID string) (RuntimeBot, error) {
	var b RuntimeBot
	err := d.Bots.Do(ctx, http.MethodGet, "/internal/bots/"+url.PathEscape(botID), nil, nil, &b)
	return b, err
}

// PollingBots implementa Deps.
func (d ServiceDeps) PollingBots(ctx context.Context) ([]RuntimeBot, error) {
	var res struct {
		Bots []RuntimeBot `json:"bots"`
	}
	err := d.Bots.Do(ctx, http.MethodGet, "/internal/bots?mode=polling", nil, nil, &res)
	return res.Bots, err
}

// Flow implementa Deps.
func (d ServiceDeps) Flow(ctx context.Context, orgID, flowID string) (json.RawMessage, error) {
	var f struct {
		Definition json.RawMessage `json:"definition"`
	}
	err := d.Flows.Do(ctx, http.MethodGet, "/internal/orgs/"+url.PathEscape(orgID)+"/flows/"+url.PathEscape(flowID), nil, nil, &f)
	return f.Definition, err
}

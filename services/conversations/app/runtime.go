package app

import (
	"bytes"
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
		NodeID *string `json:"nodeId"`
		// Tal cual llegan: leerlas como números de Go cambiaría los ids largos.
		Variables json.RawMessage `json:"variables"`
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
	s.State.Variables = cleanVariables(s.State.Variables)
}

func cleanVariables(raw json.RawMessage) json.RawMessage {
	var vars map[string]any
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	if dec.Decode(&vars) != nil || vars == nil {
		return json.RawMessage(`{}`)
	}
	out, err := json.Marshal(cleanValue(vars))
	if err != nil {
		return json.RawMessage(`{}`)
	}
	return out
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
	err := a.trySend(ctx, bot, to, text, options)
	if err == nil {
		return "delivered", nil
	}
	msg := "The message could not be sent."
	var call *svc.CallError
	if errors.As(err, &call) && call.Message != "" {
		msg = call.Message
	}
	slog.Warn("conversations: no se pudo enviar", "bot", bot.ID, "error", msg)
	return "failed", &msg
}

func (a *App) trySend(ctx context.Context, bot RuntimeBot, to, text string, options []string) error {
	if options == nil {
		options = []string{}
	}
	body := map[string]any{"config": bot.Config, "to": to, "message": map[string]any{"text": text, "options": options}}
	for _, wait := range append(sendRetries, 0) {
		err := a.connector(bot).Do(ctx, http.MethodPost, "/v1/send", nil, body, nil)
		if err == nil || wait == 0 || !notDelivered(err) {
			return err
		}
		select {
		case <-ctx.Done():
			return err
		case <-time.After(wait):
		}
	}
	return nil
}

// sendRetries son las esperas entre un envío que falló por algo pasajero y el siguiente.
var sendRetries = []time.Duration{time.Second, 3 * time.Second}

// notDelivered dice si conviene reintentar un envío: el conector avisa que la falla es pasajera, o no se
// llegó a él. Si el conector no contestó a tiempo, el mensaje pudo salir y no se repite.
func notDelivered(err error) bool {
	var call *svc.CallError
	return errors.As(err, &call) && call.Retryable && (call.NotSent || call.Code != svc.CodeUnavailable)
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
	if err := a.Process(ctx, bot, res.Events...); err != nil {
		slog.Error("conversations: webhook", "bot", bot.ID, "error", err)
		// El servicio vuelve a mandar el webhook; los mensajes ya guardados se descartan.
		svc.Error(w, http.StatusServiceUnavailable, svc.CodeUnavailable, "Try again later.")
		return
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

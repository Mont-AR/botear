// Package app tiene la lógica del servicio bots: bots, su flujo y su conexión a un canal.
package app

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Mont-AR/botear/pkg/svc"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Límites de lo que carga el usuario.
const (
	MaxNameLength  = 100
	MaxValueLength = 4096
)

// App es el servicio bots.
type App struct {
	DB         *pgxpool.Pool
	Sealer     *Sealer
	Connectors *Registry
	// FlowExists dice si el flujo es de la organización (no de ejemplo).
	FlowExists func(ctx context.Context, orgID, flowID string) (bool, error)
	// PublicURL es la URL pública con HTTPS de Botear. Vacía en local: los bots usan consulta.
	PublicURL string
	// OnDelete avisa que se borró un bot, para borrar sus conversaciones. Puede ser nil.
	OnDelete func(ctx context.Context, botID string) error
}

// Connection es la conexión de un bot tal como la ve el frontend.
type Connection struct {
	Values       map[string]string `json:"values"`
	Address      *string           `json:"address"`
	WebhookToken string            `json:"webhookToken"`
	// WebhookURL es la URL pública para el servicio. Vacía si esta instalación no tiene una.
	WebhookURL string   `json:"webhookUrl"`
	SecretsSet []string `json:"secretsSet"`
	Status     string   `json:"status"`
	// Mode es webhook o polling después de probar la conexión.
	Mode *string `json:"mode"`
}

// Bot es un bot tal como lo ve el frontend.
type Bot struct {
	ID         string     `json:"id"`
	Name       string     `json:"name"`
	Service    string     `json:"service"`
	FlowID     string     `json:"flowId"`
	Status     string     `json:"status"`
	Connection Connection `json:"connection"`

	orgID   string
	secrets []byte
}

// Routes arma las rutas del servicio.
func (a *App) Routes() *http.ServeMux {
	mux := http.NewServeMux()
	svc.Health(mux)
	mux.HandleFunc("GET /v1/services", svc.Authed(a.services))
	mux.HandleFunc("GET /v1/bots", svc.Authed(a.list))
	mux.HandleFunc("POST /v1/bots", svc.Authed(a.create))
	mux.HandleFunc("GET /v1/bots/{id}", svc.Authed(a.get))
	mux.HandleFunc("PUT /v1/bots/{id}", svc.Authed(a.update))
	mux.HandleFunc("PUT /v1/bots/{id}/connection", svc.Authed(a.saveConnection))
	mux.HandleFunc("POST /v1/bots/{id}/connection/test", svc.Authed(a.testConnection))
	mux.HandleFunc("PUT /v1/bots/{id}/status", svc.Authed(a.setStatus))
	mux.HandleFunc("DELETE /v1/bots/{id}", svc.Authed(a.delete))
	mux.HandleFunc("GET /internal/orgs/{org}/flows/{id}/usage", a.flowUsage)
	mux.HandleFunc("GET /internal/bots", a.internalList)
	mux.HandleFunc("GET /internal/bots/{id}", a.internalGet)
	return mux
}

const columns = `id, org_id, name, service, flow_id, status, conn_values, conn_secrets, secrets_set,
	webhook_token, conn_status, conn_mode, address`

func scanBot(row pgx.Row) (Bot, error) {
	var b Bot
	err := row.Scan(&b.ID, &b.orgID, &b.Name, &b.Service, &b.FlowID, &b.Status, &b.Connection.Values,
		&b.secrets, &b.Connection.SecretsSet, &b.Connection.WebhookToken, &b.Connection.Status,
		&b.Connection.Mode, &b.Connection.Address)
	if b.Connection.Values == nil {
		b.Connection.Values = map[string]string{}
	}
	if b.Connection.SecretsSet == nil {
		b.Connection.SecretsSet = []string{}
	}
	return b, err
}

// view arma el bot como lo puede ver esa persona. Quien ve bots lo ve entero, salvo la URL y el
// token del webhook, que son solo para quien puede editarlo. Quien solo ve las conversaciones de
// ese bot lo ve sin los datos de la conexión. Si no puede ninguna de las dos, false.
func (a *App) view(b Bot, id svc.Identity) (Bot, bool) {
	switch {
	case id.Can("bots.view"):
		b.Connection.WebhookURL = a.webhookURL(b.ID)
		if !id.Can("bots.edit") {
			b.Connection.WebhookToken, b.Connection.WebhookURL = "", ""
		}
		return b, true
	case id.CanOnBot("conversations.view", b.ID):
		b.Connection = Connection{Values: map[string]string{}, SecretsSet: []string{}, Status: b.Connection.Status}
		return b, true
	}
	return Bot{}, false
}

// respond contesta con el bot como lo puede ver esa persona, o 404 si no lo puede ver.
func (a *App) respond(w http.ResponseWriter, status int, b Bot, id svc.Identity) {
	b, ok := a.view(b, id)
	if !ok {
		dbError(w, pgx.ErrNoRows)
		return
	}
	svc.JSON(w, status, b)
}

func (a *App) find(ctx context.Context, orgID, botID string) (Bot, error) {
	return scanBot(a.DB.QueryRow(ctx, `SELECT `+columns+` FROM bots WHERE id = $1 AND org_id = $2`, botID, orgID))
}

func dbError(w http.ResponseWriter, err error) bool {
	if errors.Is(err, pgx.ErrNoRows) {
		svc.Error(w, http.StatusNotFound, svc.CodeNotFound, "That bot doesn't exist.")
		return true
	}
	if err != nil {
		slog.Error("bots: base de datos", "error", err)
		svc.Error(w, http.StatusInternalServerError, svc.CodeUnavailable, "Could not read the bot.")
		return true
	}
	return false
}

func cleanName(w http.ResponseWriter, name string) (string, bool) {
	name = strings.TrimSpace(name)
	if name == "" {
		svc.Error(w, http.StatusBadRequest, svc.CodeInvalid, "The bot needs a name.")
		return "", false
	}
	if utf8.RuneCountInString(name) > MaxNameLength {
		svc.Error(w, http.StatusBadRequest, svc.CodeInvalid, fmt.Sprintf("The name can have up to %d characters.", MaxNameLength))
		return "", false
	}
	return name, true
}

func (a *App) checkFlow(w http.ResponseWriter, ctx context.Context, orgID, flowID string) bool {
	ok, err := a.FlowExists(ctx, orgID, flowID)
	if err != nil {
		svc.Pass(w, err)
		return false
	}
	if !ok {
		svc.Error(w, http.StatusBadRequest, svc.CodeInvalid, "Choose one of your flows.")
		return false
	}
	return true
}

func newToken() string {
	b := make([]byte, 24)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func (a *App) services(w http.ResponseWriter, r *http.Request, _ svc.Identity) {
	svc.JSON(w, http.StatusOK, map[string]any{"services": a.Connectors.All(r.Context())})
}

func (a *App) list(w http.ResponseWriter, r *http.Request, id svc.Identity) {
	rows, err := a.DB.Query(r.Context(), `SELECT `+columns+` FROM bots WHERE org_id = $1 ORDER BY created_at, id`, id.OrgID)
	if dbError(w, err) {
		return
	}
	defer rows.Close()
	bots := []Bot{}
	for rows.Next() {
		b, err := scanBot(rows)
		if dbError(w, err) {
			return
		}
		if b, ok := a.view(b, id); ok {
			bots = append(bots, b)
		}
	}
	if dbError(w, rows.Err()) {
		return
	}
	svc.JSON(w, http.StatusOK, map[string]any{"bots": bots})
}

func (a *App) get(w http.ResponseWriter, r *http.Request, id svc.Identity) {
	b, err := a.find(r.Context(), id.OrgID, r.PathValue("id"))
	if dbError(w, err) {
		return
	}
	a.respond(w, http.StatusOK, b, id)
}

func (a *App) create(w http.ResponseWriter, r *http.Request, id svc.Identity) {
	if !svc.Allowed(w, id, "bots.create") {
		return
	}
	var req struct {
		Name    string `json:"name"`
		FlowID  string `json:"flowId"`
		Service string `json:"service"`
	}
	if !svc.Decode(w, r, &req) {
		return
	}
	name, ok := cleanName(w, req.Name)
	if !ok {
		return
	}
	if a.Connectors.Client(req.Service) == nil {
		svc.Error(w, http.StatusBadRequest, svc.CodeInvalid, "Choose a service.")
		return
	}
	if !a.checkFlow(w, r.Context(), id.OrgID, req.FlowID) {
		return
	}
	b, err := scanBot(a.DB.QueryRow(r.Context(), `INSERT INTO bots (id, org_id, name, service, flow_id, webhook_token)
		VALUES ($1, $2, $3, $4, $5, $6) RETURNING `+columns,
		svc.NewID("b"), id.OrgID, name, req.Service, req.FlowID, newToken()))
	if dbError(w, err) {
		return
	}
	a.respond(w, http.StatusCreated, b, id)
}

func (a *App) update(w http.ResponseWriter, r *http.Request, id svc.Identity) {
	if !svc.Allowed(w, id, "bots.edit") {
		return
	}
	current, err := a.find(r.Context(), id.OrgID, r.PathValue("id"))
	if dbError(w, err) {
		return
	}
	var req struct {
		Name   string `json:"name"`
		FlowID string `json:"flowId"`
	}
	if !svc.Decode(w, r, &req) {
		return
	}
	name, ok := cleanName(w, req.Name)
	if !ok || !a.checkFlow(w, r.Context(), id.OrgID, req.FlowID) {
		return
	}
	b, err := scanBot(a.DB.QueryRow(r.Context(), `UPDATE bots SET name = $3, flow_id = $4, updated_at = now()
		WHERE id = $1 AND org_id = $2 RETURNING `+columns, current.ID, id.OrgID, name, req.FlowID))
	if dbError(w, err) {
		return
	}
	a.respond(w, http.StatusOK, b, id)
}

// saveConnection guarda lo que carga el usuario. Un secreto vacío conserva el anterior.
func (a *App) saveConnection(w http.ResponseWriter, r *http.Request, id svc.Identity) {
	if !svc.Allowed(w, id, "bots.edit") {
		return
	}
	current, err := a.find(r.Context(), id.OrgID, r.PathValue("id"))
	if dbError(w, err) {
		return
	}
	var req struct {
		Values  map[string]string `json:"values"`
		Secrets map[string]string `json:"secrets"`
	}
	if !svc.Decode(w, r, &req) {
		return
	}
	manifest, err := a.Connectors.Manifest(r.Context(), current.Service)
	if err != nil {
		svc.Pass(w, err)
		return
	}
	secrets, err := a.Sealer.Open(current.ID, current.secrets)
	if err != nil {
		slog.Error("bots: secretos", "bot", current.ID, "error", err)
		secrets = map[string]string{}
	}
	values := map[string]string{}
	complete := true
	for _, f := range manifest.Config {
		if f.Generated {
			continue
		}
		var v string
		if f.Secret {
			v = strings.TrimSpace(req.Secrets[f.Key])
			if v == "" {
				v = secrets[f.Key]
			}
		} else {
			v = strings.TrimSpace(req.Values[f.Key])
		}
		if utf8.RuneCountInString(v) > MaxValueLength {
			svc.Error(w, http.StatusBadRequest, svc.CodeInvalid, f.Label+" is too long.")
			return
		}
		switch {
		case v == "":
			delete(secrets, f.Key)
		case f.Secret:
			secrets[f.Key] = v
		default:
			values[f.Key] = v
		}
		if f.Required && v == "" {
			complete = false
		}
	}
	set := []string{}
	for _, f := range manifest.Config {
		if secrets[f.Key] != "" {
			set = append(set, f.Key)
		}
	}
	sealed, err := a.Sealer.Seal(current.ID, secrets)
	if err != nil {
		svc.Error(w, http.StatusInternalServerError, svc.CodeUnavailable, "Could not save the connection.")
		return
	}
	status := "untested"
	if !complete {
		status = "not_configured"
	}
	// Otras credenciales: hay que volver a probar, y la dirección anterior ya no vale.
	b, err := scanBot(a.DB.QueryRow(r.Context(), `UPDATE bots SET conn_values = $3, conn_secrets = $4, secrets_set = $5,
		conn_status = $6, conn_mode = NULL, address = NULL, updated_at = now()
		WHERE id = $1 AND org_id = $2 RETURNING `+columns, current.ID, id.OrgID, values, sealed, set, status))
	if dbError(w, err) {
		return
	}
	a.respond(w, http.StatusOK, b, id)
}

// config arma lo que se le manda al conector: valores, secretos y campos generados.
func (a *App) config(ctx context.Context, b Bot) (map[string]string, error) {
	manifest, err := a.Connectors.Manifest(ctx, b.Service)
	if err != nil {
		return nil, err
	}
	secrets, err := a.Sealer.Open(b.ID, b.secrets)
	if err != nil {
		return nil, err
	}
	cfg := map[string]string{}
	for k, v := range b.Connection.Values {
		cfg[k] = v
	}
	for k, v := range secrets {
		cfg[k] = v
	}
	for _, f := range manifest.Config {
		if f.Generated {
			cfg[f.Key] = b.Connection.WebhookToken
		}
	}
	return cfg, nil
}

// webhookURL es la URL donde el servicio manda los mensajes, o vacía para usar consulta.
func (a *App) webhookURL(botID string) string {
	u, err := url.Parse(a.PublicURL)
	if a.PublicURL == "" || err != nil || u.Scheme != "https" || u.Host == "" {
		return ""
	}
	return strings.TrimRight(a.PublicURL, "/") + "/webhooks/" + url.PathEscape(botID)
}

func (a *App) testConnection(w http.ResponseWriter, r *http.Request, id svc.Identity) {
	if !svc.Allowed(w, id, "bots.edit") {
		return
	}
	b, err := a.find(r.Context(), id.OrgID, r.PathValue("id"))
	if dbError(w, err) {
		return
	}
	if b.Connection.Status == "not_configured" {
		svc.Error(w, http.StatusBadRequest, svc.CodeInvalid, "Complete the required connection details first.")
		return
	}
	cfg, err := a.config(r.Context(), b)
	if err != nil {
		var call *svc.CallError
		if errors.As(err, &call) {
			svc.Pass(w, err)
		} else {
			svc.Error(w, http.StatusInternalServerError, svc.CodeUnavailable, "Could not read the saved credentials. Save them again.")
		}
		return
	}
	var res struct {
		Address string `json:"address"`
		Mode    string `json:"mode"`
	}
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	err = a.Connectors.Client(b.Service).Do(ctx, http.MethodPost, "/v1/connect", nil,
		map[string]any{"config": cfg, "webhookUrl": a.webhookURL(b.ID)}, &res)
	if err != nil {
		var call *svc.CallError
		// Una falla pasajera no dice nada de las credenciales: un bot conectado sigue atendiendo.
		if !errors.As(err, &call) || !call.Retryable {
			_, _ = a.DB.Exec(r.Context(), `UPDATE bots SET conn_status = 'untested', conn_mode = NULL, updated_at = now() WHERE id = $1`, b.ID)
		}
		if call != nil && call.Code != svc.CodeUnavailable && call.Message != "" {
			svc.Error(w, http.StatusBadRequest, svc.CodeInvalid, "The connection failed: "+call.Message)
			return
		}
		svc.Error(w, http.StatusBadGateway, svc.CodeUnavailable, "The "+b.Service+" connector is not available.")
		return
	}
	if res.Mode != "webhook" && res.Mode != "polling" {
		res.Mode = "polling"
	}
	var address *string
	if res.Address != "" {
		address = &res.Address
	}
	b, err = scanBot(a.DB.QueryRow(r.Context(), `UPDATE bots SET conn_status = 'connected', conn_mode = $3, address = $4, updated_at = now()
		WHERE id = $1 AND org_id = $2 RETURNING `+columns, b.ID, id.OrgID, res.Mode, address))
	if dbError(w, err) {
		return
	}
	a.respond(w, http.StatusOK, b, id)
}

// setStatus pausa o activa un bot entero: solo el dueño, como en la demo.
func (a *App) setStatus(w http.ResponseWriter, r *http.Request, id svc.Identity) {
	if !svc.OwnerOnly(w, id) {
		return
	}
	var req struct {
		Status string `json:"status"`
	}
	if !svc.Decode(w, r, &req) {
		return
	}
	if req.Status != "active" && req.Status != "paused" {
		svc.Error(w, http.StatusBadRequest, svc.CodeInvalid, "The status must be active or paused.")
		return
	}
	b, err := scanBot(a.DB.QueryRow(r.Context(), `UPDATE bots SET status = $3, updated_at = now()
		WHERE id = $1 AND org_id = $2 RETURNING `+columns, r.PathValue("id"), id.OrgID, req.Status))
	if dbError(w, err) {
		return
	}
	a.respond(w, http.StatusOK, b, id)
}

func (a *App) delete(w http.ResponseWriter, r *http.Request, id svc.Identity) {
	if !svc.Allowed(w, id, "bots.delete") {
		return
	}
	b, err := a.find(r.Context(), id.OrgID, r.PathValue("id"))
	if dbError(w, err) {
		return
	}
	if a.OnDelete != nil {
		if err := a.OnDelete(r.Context(), b.ID); err != nil {
			svc.Pass(w, err)
			return
		}
	}
	if _, err := a.DB.Exec(r.Context(), `DELETE FROM bots WHERE id = $1 AND org_id = $2`, b.ID, id.OrgID); dbError(w, err) {
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *App) flowUsage(w http.ResponseWriter, r *http.Request) {
	var n int
	err := a.DB.QueryRow(r.Context(), `SELECT count(*) FROM bots WHERE org_id = $1 AND flow_id = $2`,
		r.PathValue("org"), r.PathValue("id")).Scan(&n)
	if dbError(w, err) {
		return
	}
	svc.JSON(w, http.StatusOK, map[string]int{"bots": n})
}

// RuntimeBot es lo que necesita conversations para atender un bot. Incluye la configuración
// descifrada, así que solo sale por la red interna y nunca se registra en logs.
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

func (a *App) runtime(ctx context.Context, b Bot) (RuntimeBot, error) {
	cfg, err := a.config(ctx, b)
	if err != nil {
		return RuntimeBot{}, err
	}
	mode := ""
	if b.Connection.Mode != nil {
		mode = *b.Connection.Mode
	}
	return RuntimeBot{
		ID: b.ID, OrgID: b.orgID, Service: b.Service, FlowID: b.FlowID,
		Active: b.Status == "active", Connected: b.Connection.Status == "connected", Mode: mode,
		ConnectorURL: a.Connectors.URL(b.Service), Config: cfg,
	}, nil
}

func (a *App) internalGet(w http.ResponseWriter, r *http.Request) {
	b, err := scanBot(a.DB.QueryRow(r.Context(), `SELECT `+columns+` FROM bots WHERE id = $1`, r.PathValue("id")))
	if dbError(w, err) {
		return
	}
	rt, err := a.runtime(r.Context(), b)
	if err != nil {
		svc.Pass(w, err)
		return
	}
	svc.JSON(w, http.StatusOK, rt)
}

// internalList devuelve los bots conectados. Con ?mode=polling, solo los que se consultan.
// Incluye los pausados (active = false): sus mensajes se guardan aunque no se respondan.
func (a *App) internalList(w http.ResponseWriter, r *http.Request) {
	mode := r.URL.Query().Get("mode")
	rows, err := a.DB.Query(r.Context(), `SELECT `+columns+` FROM bots
		WHERE conn_status = 'connected' AND ($1 = '' OR conn_mode = $1) ORDER BY id`, mode)
	if dbError(w, err) {
		return
	}
	var list []Bot
	for rows.Next() {
		b, err := scanBot(rows)
		if err != nil {
			rows.Close()
			dbError(w, err)
			return
		}
		list = append(list, b)
	}
	rows.Close()
	out := []RuntimeBot{}
	for _, b := range list {
		rt, err := a.runtime(r.Context(), b)
		if err != nil {
			slog.Warn("bots: no se pudo armar la configuración", "bot", b.ID, "error", err)
			continue
		}
		out = append(out, rt)
	}
	svc.JSON(w, http.StatusOK, map[string]any{"bots": out})
}

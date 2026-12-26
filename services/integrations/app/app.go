// Package app tiene la lógica del servicio integrations: conexiones a APIs externas y las llamadas a ellas.
package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Mont-AR/botear/pkg/svc"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Límites de lo que carga el usuario.
const (
	MaxNameLength      = 100
	MaxURLLength       = 500
	MaxSecretLength    = 4096
	MaxEndpoints       = 200
	MaxEndpointsBytes  = 256 << 10
	MaxDescription     = 500
	MaxAddedBy         = 300
	MaxRequestBodySize = 64 << 10
)

// App es el servicio integrations.
type App struct {
	DB       *pgxpool.Pool
	Sealer   *svc.Sealer
	Outbound svc.Outbound
	// InUse devuelve el nombre de un flujo que usa la conexión, o "" si ninguno la usa.
	InUse func(ctx context.Context, orgID, connectionID string) (string, error)
}

// Endpoint es un endpoint del catálogo. El frontend infiere la forma de la respuesta.
type Endpoint struct {
	ID          string `json:"id"`
	Method      string `json:"method"`
	Path        string `json:"path"`
	Description string `json:"description"`
	Source      string `json:"source"`
	// AddedBy es la conexión de IA y el modelo que lo agregaron. Vacío: una persona.
	AddedBy  string          `json:"addedBy,omitempty"`
	Response json.RawMessage `json:"response"`
}

// Connection es una conexión tal como la ve el frontend. El secreto nunca sale.
type Connection struct {
	ID         string     `json:"id"`
	Name       string     `json:"name"`
	BaseURL    string     `json:"baseUrl"`
	AuthHeader string     `json:"authHeader"`
	SecretSet  bool       `json:"secretSet"`
	Endpoints  []Endpoint `json:"endpoints"`
	// EndpointsVersion cambia con la lista. Quien la guarda la manda, para no pisar lo que agregó otro.
	EndpointsVersion string `json:"endpointsVersion"`

	orgID  string
	secret []byte
}

// Routes arma las rutas del servicio.
func (a *App) Routes() *http.ServeMux {
	mux := http.NewServeMux()
	svc.Health(mux)
	mux.HandleFunc("GET /v1/api-connections", svc.Authed(a.list))
	mux.HandleFunc("POST /v1/api-connections", svc.Authed(a.create))
	mux.HandleFunc("PUT /v1/api-connections/{id}", svc.Authed(a.update))
	mux.HandleFunc("DELETE /v1/api-connections/{id}", svc.Authed(a.delete))
	mux.HandleFunc("PUT /v1/api-connections/{id}/endpoints", svc.Authed(a.saveEndpoints))
	mux.HandleFunc("POST /v1/api-connections/{id}/openapi", svc.Authed(a.findOpenAPI))
	mux.HandleFunc("GET /internal/orgs/{org}/api-connections", a.internalList)
	mux.HandleFunc("POST /internal/orgs/{org}/api-connections/{id}/call", a.call)
	return mux
}

const columns = `id, org_id, name, base_url, auth_header, secret, endpoints, md5(endpoints::text)`

func scan(row pgx.Row) (Connection, error) {
	var c Connection
	var endpoints []byte
	err := row.Scan(&c.ID, &c.orgID, &c.Name, &c.BaseURL, &c.AuthHeader, &c.secret, &endpoints, &c.EndpointsVersion)
	if err != nil {
		return c, err
	}
	c.SecretSet = len(c.secret) > 0
	c.Endpoints = []Endpoint{}
	_ = json.Unmarshal(endpoints, &c.Endpoints)
	return c, nil
}

func (a *App) get(ctx context.Context, orgID, id string) (Connection, error) {
	return scan(a.DB.QueryRow(ctx, `SELECT `+columns+` FROM api_connections WHERE org_id = $1 AND id = $2`, orgID, id))
}

func (a *App) find(w http.ResponseWriter, r *http.Request, orgID string) (Connection, bool) {
	c, err := a.get(r.Context(), orgID, r.PathValue("id"))
	if errors.Is(err, pgx.ErrNoRows) {
		svc.Error(w, http.StatusNotFound, svc.CodeNotFound, "This API connection doesn't exist.")
		return c, false
	}
	if err != nil {
		svc.Error(w, http.StatusInternalServerError, svc.CodeUnavailable, "Could not read the API connection.")
		return c, false
	}
	return c, true
}

func requireOwner(w http.ResponseWriter, id svc.Identity) bool {
	if !id.IsOwner() {
		svc.Error(w, http.StatusForbidden, svc.CodeForbidden, "Only the owner can change API connections.")
		return false
	}
	return true
}

// list: las conexiones se usan en los flujos, así que las ve quien ve flujos. Los demás
// reciben la lista vacía, para que la pantalla cargue igual.
func (a *App) list(w http.ResponseWriter, r *http.Request, id svc.Identity) {
	if !id.Can("flows.view") {
		svc.JSON(w, http.StatusOK, map[string]any{"connections": []any{}})
		return
	}
	rows, err := a.DB.Query(r.Context(), `SELECT `+columns+` FROM api_connections WHERE org_id = $1 ORDER BY created_at`, id.OrgID)
	if err != nil {
		svc.Error(w, http.StatusInternalServerError, svc.CodeUnavailable, "Could not list the API connections.")
		return
	}
	out, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (Connection, error) { return scan(row) })
	if err != nil {
		svc.Error(w, http.StatusInternalServerError, svc.CodeUnavailable, "Could not list the API connections.")
		return
	}
	svc.JSON(w, http.StatusOK, map[string]any{"connections": out})
}

type connectionInput struct {
	Name       string `json:"name"`
	BaseURL    string `json:"baseUrl"`
	AuthHeader string `json:"authHeader"`
	Secret     string `json:"secret"`
}

var headerPattern = regexp.MustCompile(`^[A-Za-z0-9-]{1,64}$`)

// clean valida lo que cargó el usuario. Devuelve un mensaje para la interfaz, o "".
func (a *App) clean(in *connectionInput) string {
	in.Name = strings.TrimSpace(in.Name)
	in.BaseURL = strings.TrimRight(strings.TrimSpace(in.BaseURL), "/")
	in.AuthHeader = strings.TrimSpace(in.AuthHeader)
	in.Secret = strings.TrimSpace(in.Secret)
	switch {
	case in.Name == "":
		return "The connection needs a name."
	case utf8.RuneCountInString(in.Name) > MaxNameLength:
		return fmt.Sprintf("The name can have up to %d characters.", MaxNameLength)
	case len(in.BaseURL) > MaxURLLength:
		return "The URL is too long."
	case in.AuthHeader != "" && !headerPattern.MatchString(in.AuthHeader):
		return "The header name can only have letters, numbers and dashes."
	case len(in.Secret) > MaxSecretLength:
		return "The secret is too long."
	case strings.ContainsAny(in.Secret, "\r\n"):
		return "The secret can't have line breaks."
	}
	if u, err := url.Parse(in.BaseURL); err == nil && looksLikeDocumentPath(u.Path) {
		return "That URL is a file, like the OpenAPI document. Use the API's base URL here, and detect endpoints from the document after saving."
	}
	return a.Outbound.CheckURL(in.BaseURL)
}

func (a *App) create(w http.ResponseWriter, r *http.Request, id svc.Identity) {
	if !requireOwner(w, id) {
		return
	}
	var in connectionInput
	if !svc.Decode(w, r, &in) {
		return
	}
	if msg := a.clean(&in); msg != "" {
		svc.Error(w, http.StatusBadRequest, svc.CodeInvalid, msg)
		return
	}
	connID := svc.NewID("api")
	secret, err := a.seal(connID, in.Secret)
	if err != nil {
		svc.Error(w, http.StatusInternalServerError, svc.CodeUnavailable, "Could not save the secret.")
		return
	}
	c, err := scan(a.DB.QueryRow(r.Context(), `INSERT INTO api_connections (id, org_id, name, base_url, auth_header, secret)
		VALUES ($1, $2, $3, $4, $5, $6) RETURNING `+columns, connID, id.OrgID, in.Name, in.BaseURL, in.AuthHeader, secret))
	if err != nil {
		svc.Error(w, http.StatusInternalServerError, svc.CodeUnavailable, "Could not save the API connection.")
		return
	}
	svc.JSON(w, http.StatusCreated, c)
}

func (a *App) seal(connID, secret string) ([]byte, error) {
	if secret == "" {
		return nil, nil
	}
	return a.Sealer.Seal(connID, map[string]string{"secret": secret})
}

func (a *App) update(w http.ResponseWriter, r *http.Request, id svc.Identity) {
	if !requireOwner(w, id) {
		return
	}
	current, ok := a.find(w, r, id.OrgID)
	if !ok {
		return
	}
	var in connectionInput
	if !svc.Decode(w, r, &in) {
		return
	}
	if msg := a.clean(&in); msg != "" {
		svc.Error(w, http.StatusBadRequest, svc.CodeInvalid, msg)
		return
	}
	secret := current.secret
	switch {
	case in.Secret != "":
		var err error
		if secret, err = a.seal(current.ID, in.Secret); err != nil {
			svc.Error(w, http.StatusInternalServerError, svc.CodeUnavailable, "Could not save the secret.")
			return
		}
	case in.AuthHeader == "":
		secret = nil
	case current.SecretSet && current.BaseURL != in.BaseURL:
		// Otro servidor no recibe el secreto del anterior: hay que cargarlo de nuevo.
		svc.Error(w, http.StatusBadRequest, svc.CodeInvalid, "Enter the secret again to use it with the new URL.")
		return
	}
	c, err := scan(a.DB.QueryRow(r.Context(), `UPDATE api_connections SET name = $3, base_url = $4, auth_header = $5, secret = $6, updated_at = now()
		WHERE org_id = $1 AND id = $2 RETURNING `+columns, id.OrgID, current.ID, in.Name, in.BaseURL, in.AuthHeader, secret))
	if err != nil {
		svc.Error(w, http.StatusInternalServerError, svc.CodeUnavailable, "Could not save the API connection.")
		return
	}
	svc.JSON(w, http.StatusOK, c)
}

func (a *App) delete(w http.ResponseWriter, r *http.Request, id svc.Identity) {
	if !requireOwner(w, id) {
		return
	}
	current, ok := a.find(w, r, id.OrgID)
	if !ok {
		return
	}
	if a.InUse != nil {
		name, err := a.InUse(r.Context(), id.OrgID, current.ID)
		if err != nil {
			svc.Error(w, http.StatusBadGateway, svc.CodeUnavailable, "Could not check which flows use this connection. Try again.")
			return
		}
		if name != "" {
			svc.Error(w, http.StatusConflict, svc.CodeConflict, fmt.Sprintf("“%s” uses this connection.", name))
			return
		}
	}
	if _, err := a.DB.Exec(r.Context(), `DELETE FROM api_connections WHERE org_id = $1 AND id = $2`, id.OrgID, current.ID); err != nil {
		svc.Error(w, http.StatusInternalServerError, svc.CodeUnavailable, "Could not delete the API connection.")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ValidPath sigue las reglas de los pasos de API: relativa a la conexión, sin salir de ella,
// tampoco con los puntos o las barras codificados.
func ValidPath(path string) bool {
	if !strings.HasPrefix(path, "/") || strings.HasPrefix(path, "//") || strings.ContainsAny(path, " \t\r\n\\#") {
		return false
	}
	path, _, _ = strings.Cut(path, "?")
	decoded, err := url.PathUnescape(path)
	return err == nil && !slices.Contains(strings.FieldsFunc(decoded, func(r rune) bool { return r == '/' || r == '\\' }), "..")
}

func (a *App) saveEndpoints(w http.ResponseWriter, r *http.Request, id svc.Identity) {
	if !requireOwner(w, id) {
		return
	}
	current, ok := a.find(w, r, id.OrgID)
	if !ok {
		return
	}
	var in struct {
		Endpoints []Endpoint `json:"endpoints"`
		// Version es la endpointsVersion que se leyó. Vacía: se guarda sin comparar.
		Version string `json:"version"`
	}
	if !svc.Decode(w, r, &in) {
		return
	}
	if len(in.Endpoints) > MaxEndpoints {
		svc.Error(w, http.StatusBadRequest, svc.CodeInvalid, fmt.Sprintf("A connection can have up to %d endpoints.", MaxEndpoints))
		return
	}
	seen := map[string]bool{}
	for i := range in.Endpoints {
		e := &in.Endpoints[i]
		e.Path = strings.TrimSpace(e.Path)
		e.Description = strings.TrimSpace(e.Description)
		key := e.Method + " " + e.Path
		switch {
		case e.Method != http.MethodGet && e.Method != http.MethodPost:
			svc.Error(w, http.StatusBadRequest, svc.CodeInvalid, "Flows can only call GET and POST endpoints.")
			return
		case !ValidPath(e.Path):
			svc.Error(w, http.StatusBadRequest, svc.CodeInvalid, "Use a path under the connection URL, without spaces or \"..\".")
			return
		case e.Source != "detected" && e.Source != "manual":
			svc.Error(w, http.StatusBadRequest, svc.CodeInvalid, "Unknown endpoint source.")
			return
		case utf8.RuneCountInString(e.Description) > MaxDescription:
			svc.Error(w, http.StatusBadRequest, svc.CodeInvalid, fmt.Sprintf("A description can have up to %d characters.", MaxDescription))
			return
		case utf8.RuneCountInString(e.AddedBy) > MaxAddedBy:
			svc.Error(w, http.StatusBadRequest, svc.CodeInvalid, "The name of who added the endpoint is too long.")
			return
		case seen[key]:
			svc.Error(w, http.StatusConflict, svc.CodeConflict, "This connection already has that endpoint.")
			return
		}
		seen[key] = true
		if e.ID == "" {
			e.ID = svc.NewID("ep")
		}
		if len(e.Response) == 0 {
			e.Response = json.RawMessage("null")
		}
	}
	raw, _ := json.Marshal(in.Endpoints)
	if len(raw) > MaxEndpointsBytes {
		svc.Error(w, http.StatusBadRequest, svc.CodeInvalid, "The endpoint list is too large.")
		return
	}
	c, err := scan(a.DB.QueryRow(r.Context(), `UPDATE api_connections SET endpoints = $3, updated_at = now()
		WHERE org_id = $1 AND id = $2 AND ($4 = '' OR md5(endpoints::text) = $4) RETURNING `+columns, id.OrgID, current.ID, raw, in.Version))
	if errors.Is(err, pgx.ErrNoRows) {
		svc.Error(w, http.StatusConflict, svc.CodeConflict, "This connection's endpoints changed in the meantime. Try again.")
		return
	}
	if err != nil {
		svc.Error(w, http.StatusInternalServerError, svc.CodeUnavailable, "Could not save the endpoints.")
		return
	}
	svc.JSON(w, http.StatusOK, c)
}

// internalList da los ids de las conexiones de una organización, para validar flujos.
func (a *App) internalList(w http.ResponseWriter, r *http.Request) {
	rows, err := a.DB.Query(r.Context(), `SELECT id FROM api_connections WHERE org_id = $1`, r.PathValue("org"))
	if err != nil {
		svc.Error(w, http.StatusInternalServerError, svc.CodeUnavailable, "Could not list the API connections.")
		return
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		svc.Error(w, http.StatusInternalServerError, svc.CodeUnavailable, "Could not list the API connections.")
		return
	}
	svc.JSON(w, http.StatusOK, map[string]any{"ids": ids})
}

// CallRequest es lo que pide el motor para un paso de API, con las variables ya reemplazadas.
type CallRequest struct {
	Method string `json:"method"`
	Path   string `json:"path"`
	Body   string `json:"body"`
}

// call hace la llamada de un paso de API. Responde 200 con la respuesta, o un error que el motor
// trata como la salida de error del paso. El detalle queda en el registro, nunca con el secreto.
func (a *App) call(w http.ResponseWriter, r *http.Request) {
	c, ok := a.find(w, r, r.PathValue("org"))
	if !ok {
		return
	}
	var in CallRequest
	if !svc.Decode(w, r, &in) {
		return
	}
	if (in.Method != http.MethodGet && in.Method != http.MethodPost) || !ValidPath(in.Path) || len(in.Body) > MaxRequestBodySize {
		svc.Error(w, http.StatusBadRequest, svc.CodeInvalid, "The API step has an invalid method, path or body.")
		return
	}
	target, err := url.Parse(c.BaseURL + in.Path)
	if err != nil {
		svc.Error(w, http.StatusBadRequest, svc.CodeInvalid, "The API step builds an invalid URL.")
		return
	}
	var body *bytes.Reader
	if in.Method == http.MethodPost {
		if in.Body == "" {
			in.Body = "{}"
		}
		if !json.Valid([]byte(in.Body)) {
			svc.Error(w, http.StatusBadRequest, svc.CodeInvalid, "The API step body isn't valid JSON.")
			return
		}
		body = bytes.NewReader([]byte(in.Body))
	} else {
		body = bytes.NewReader(nil)
	}
	req, err := http.NewRequest(in.Method, target.String(), body)
	if err != nil {
		svc.Error(w, http.StatusBadRequest, svc.CodeInvalid, "The API step builds an invalid request.")
		return
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "Botear")
	if in.Method == http.MethodPost {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.AuthHeader != "" && c.SecretSet {
		secrets, err := a.Sealer.Open(c.ID, c.secret)
		if err != nil {
			slog.Error("integrations: no se pudo descifrar el secreto", "connection", c.ID)
			svc.Error(w, http.StatusBadGateway, "upstream", "The connection's secret can't be read. Enter it again.")
			return
		}
		req.Header.Set(c.AuthHeader, secrets["secret"])
	}
	start := time.Now()
	status, raw, err := a.Outbound.Do(r.Context(), req)
	if err != nil {
		// El error de net/http trae la URL, que puede tener datos del contacto: se registra sin ella.
		var urlErr *url.Error
		if errors.As(err, &urlErr) {
			err = urlErr.Err
		}
		slog.Warn("integrations: la llamada falló", "connection", c.ID, "error", err)
		svc.Error(w, http.StatusBadGateway, "upstream", "The API didn't answer.")
		return
	}
	if status < 200 || status > 299 {
		slog.Warn("integrations: la API respondió con error", "connection", c.ID, "status", status)
		svc.Error(w, http.StatusBadGateway, "upstream", fmt.Sprintf("The API answered with status %d.", status))
		return
	}
	// Tal cual llega: leerla como números de Go cambiaría los ids largos.
	response := json.RawMessage(raw)
	if len(bytes.TrimSpace(raw)) == 0 {
		response = json.RawMessage("{}")
	} else if !json.Valid(raw) {
		svc.Error(w, http.StatusBadGateway, "upstream", "The API didn't answer with JSON.")
		return
	}
	slog.Info("integrations: llamada", "connection", c.ID, "method", in.Method, "status", status, "ms", time.Since(start).Milliseconds())
	svc.JSON(w, http.StatusOK, map[string]any{"status": status, "response": response})
}

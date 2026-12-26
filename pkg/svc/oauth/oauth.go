// Package oauth es el OAuth del MCP (OAuth 2.1 con PKCE, registro dinámico de clientes públicos e
// indicador de recurso). Una app (OpenCode, Claude Code, ChatGPT y otras) se registra sola, manda a
// la persona a Botear para que entre y apruebe, y después usa un token de acceso corto que el
// gateway acepta en /mcp igual que un token personal.
//
// Lo usa el servicio de cuentas, que pone las tablas oauth_clients, oauth_grants y oauth_codes en su
// schema (services/users/migrations/003_oauth.sql) y dice quién pertenece a cada organización.
package oauth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Mont-AR/botear/pkg/svc"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

const (
	// Scope es el único permiso que se da: usar el MCP con el rol que la persona tiene.
	Scope = "mcp"
	// AccessTokenPrefix y RefreshTokenPrefix marcan los tokens de OAuth, para reconocerlos si se filtran.
	AccessTokenPrefix  = "boa_"
	RefreshTokenPrefix = "bor_"
	AccessTokenTTL     = time.Hour
	RefreshTokenTTL    = 30 * 24 * time.Hour
	AuthCodeTTL        = 5 * time.Minute
	// RefreshGrace es cuánto se acepta todavía el token de renovación anterior después de rotarlo:
	// una app cuya respuesta se perdió, o que renueva desde dos lugares a la vez, no pierde la
	// conexión. Pasado ese rato, que vuelva a llegar quiere decir que alguien más lo tiene.
	RefreshGrace = time.Minute
	// MaxRedirectURIs y los largos de abajo acotan el registro, que es público.
	MaxRedirectURIs      = 10
	MaxRedirectURILength = 2000
	MaxClientNameLength  = 100
	MaxStateLength       = 1000
	// MaxGrantsPerUser es cuántas apps puede tener conectadas una persona entre todas sus organizaciones.
	MaxGrantsPerUser = 50
)

var pkcePattern = regexp.MustCompile(`^[A-Za-z0-9._~-]{43,128}$`)

// Server atiende las rutas de OAuth del servicio de cuentas.
type Server struct {
	DB *pgxpool.Pool
	// BaseURL es la dirección con la que la app ve a esta instalación, sin barra al final. Vacía:
	// no se ofrece OAuth.
	BaseURL func(*http.Request) string
	// MemberQuery devuelve una fila con un 1 si la persona $1 está en la organización $2. Tiene que admitir
	// FOR KEY SHARE al final.
	MemberQuery string
}

// Routes suma las rutas de OAuth y las de las apps conectadas.
func (s *Server) Routes(mux *http.ServeMux) {
	mux.HandleFunc("POST /v1/oauth/register", s.registerClient)
	mux.HandleFunc("POST /v1/oauth/token", s.token)
	mux.HandleFunc("POST /v1/oauth/check", svc.Authed(s.checkAuthorization))
	mux.HandleFunc("POST /v1/oauth/approve", svc.Authed(s.approveAuthorization))
	mux.HandleFunc("POST /v1/oauth/deny", svc.Authed(s.denyAuthorization))
	mux.HandleFunc("GET /v1/me/apps", svc.Authed(s.listConnectedApps))
	mux.HandleFunc("DELETE /v1/me/apps/{id}", svc.Authed(s.disconnectApp))
}

// isMember dice si la persona está en la organización. Dentro de una transacción, además evita que
// la saquen hasta que termine.
func (s *Server) isMember(ctx context.Context, tx pgx.Tx, userID, orgID string) (bool, error) {
	var found int
	var err error
	if tx != nil {
		err = tx.QueryRow(ctx, s.MemberQuery+` FOR KEY SHARE`, userID, orgID).Scan(&found)
	} else {
		err = s.DB.QueryRow(ctx, s.MemberQuery, userID, orgID).Scan(&found)
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	return err == nil, err
}

// sameResource compara el recurso pedido con el MCP de esta instalación. Vacío vale: no todas las
// apps mandan el indicador de recurso.
func sameResource(base, resource string) bool {
	return resource == "" || normalURL(resource) == normalURL(base+"/mcp")
}

func hashToken(token string) []byte {
	sum := sha256.Sum256([]byte(token))
	return sum[:]
}

// normalURL deja una dirección en una forma comparable: esquema y host en minúsculas, sin el
// puerto por defecto ni la barra final.
func normalURL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return raw
	}
	scheme, host, port := strings.ToLower(u.Scheme), strings.ToLower(u.Hostname()), u.Port()
	if (scheme == "https" && port == "443") || (scheme == "http" && port == "80") {
		port = ""
	}
	if port != "" {
		host = net.JoinHostPort(host, port)
	}
	return scheme + "://" + host + strings.TrimRight(u.EscapedPath(), "/")
}

// oauthError responde un error con la forma de OAuth (RFC 6749 §5.2).
func oauthError(w http.ResponseWriter, status int, code, description string) {
	w.Header().Set("Cache-Control", "no-store")
	svc.JSON(w, status, map[string]string{"error": code, "error_description": description})
}

var customScheme = regexp.MustCompile(`^[a-z][a-z0-9+.-]*$`)

// blockedSchemes no sirven para volver a una app: ejecutan código, abren archivos o son de la web
// sin cifrar.
var blockedSchemes = map[string]bool{"javascript": true, "data": true, "file": true, "vbscript": true, "about": true,
	"blob": true, "ftp": true, "ws": true, "wss": true, "filesystem": true, "view-source": true, "chrome": true}

// validRedirect acepta https; http solo hacia esta misma computadora; y el esquema propio de una
// app instalada (por ejemplo cursor://… o com.example.app:/cb, RFC 8252 §7.1). Nada de
// fragmentos ni usuario y contraseña en la dirección.
func validRedirect(raw string) bool {
	if raw == "" || len(raw) > MaxRedirectURILength || strings.Contains(raw, "#") {
		return false
	}
	u, err := url.Parse(raw)
	if err != nil || u.User != nil || u.Opaque != "" {
		return false
	}
	switch u.Scheme {
	case "https":
		return u.Host != ""
	case "http":
		return isLoopback(u)
	}
	return customScheme.MatchString(u.Scheme) && !blockedSchemes[u.Scheme] && (u.Host != "" || u.Path != "")
}

func isLoopback(u *url.URL) bool {
	if u.Scheme != "http" {
		return false
	}
	host := u.Hostname()
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// redirectMatches compara la vuelta pedida con una registrada. Es exacta, salvo el puerto de http
// a esta misma computadora: una app de escritorio elige uno libre en cada conexión (RFC 8252 §7.3).
func redirectMatches(registered, requested string) bool {
	if registered == requested {
		return true
	}
	r, err1 := url.Parse(registered)
	q, err2 := url.Parse(requested)
	if err1 != nil || err2 != nil || !isLoopback(r) || !isLoopback(q) {
		return false
	}
	return r.Hostname() == q.Hostname() && r.EscapedPath() == q.EscapedPath() && r.RawQuery == q.RawQuery
}

// redirectTarget es cómo se nombra la vuelta en la pantalla de aprobar: el host de una web, o el
// esquema de una app instalada.
func redirectTarget(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return raw
	}
	if u.Scheme == "https" || u.Scheme == "http" {
		return u.Host
	}
	if u.Host != "" {
		return u.Scheme + "://" + u.Host
	}
	return "the app " + u.Scheme
}

// registerClient es el registro dinámico de clientes (RFC 7591). Los clientes son públicos: no
// tienen secreto y siempre usan PKCE.
func (s *Server) registerClient(w http.ResponseWriter, r *http.Request) {
	if s.BaseURL(r) == "" {
		svc.Error(w, http.StatusNotFound, svc.CodeNotFound, "Not found.")
		return
	}
	var in struct {
		RedirectURIs []string `json:"redirect_uris"`
		ClientName   string   `json:"client_name"`
		GrantTypes   []string `json:"grant_types"`
	}
	r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		oauthError(w, http.StatusBadRequest, "invalid_client_metadata", "Send the client metadata as JSON.")
		return
	}
	if len(in.RedirectURIs) == 0 || len(in.RedirectURIs) > MaxRedirectURIs {
		oauthError(w, http.StatusBadRequest, "invalid_redirect_uri", fmt.Sprintf("Send between 1 and %d redirect URIs.", MaxRedirectURIs))
		return
	}
	for _, u := range in.RedirectURIs {
		if !validRedirect(u) {
			oauthError(w, http.StatusBadRequest, "invalid_redirect_uri", "Redirect URIs must use https, http to localhost or an app's own scheme, and have no fragment.")
			return
		}
	}
	for _, g := range in.GrantTypes {
		if g != "authorization_code" && g != "refresh_token" {
			oauthError(w, http.StatusBadRequest, "invalid_client_metadata", "Only the authorization_code and refresh_token grants are supported.")
			return
		}
	}
	name := strings.TrimSpace(in.ClientName)
	if name == "" {
		name = "MCP client"
	}
	if utf8.RuneCountInString(name) > MaxClientNameLength {
		name = string([]rune(name)[:MaxClientNameLength])
	}
	ctx := r.Context()
	// El registro es público: Cleanup borra al día los clientes que nunca se usaron.
	id := svc.NewID("cli")
	var created time.Time
	if err := s.DB.QueryRow(ctx, `INSERT INTO oauth_clients (id, name, redirect_uris) VALUES ($1, $2, $3) RETURNING created_at`,
		id, name, in.RedirectURIs).Scan(&created); err != nil {
		oauthError(w, http.StatusInternalServerError, "server_error", "Could not register the client.")
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	svc.JSON(w, http.StatusCreated, map[string]any{
		"client_id":                  id,
		"client_id_issued_at":        created.Unix(),
		"client_name":                name,
		"redirect_uris":              in.RedirectURIs,
		"grant_types":                []string{"authorization_code", "refresh_token"},
		"response_types":             []string{"code"},
		"token_endpoint_auth_method": "none",
		"scope":                      Scope,
	})
}

// authRequest son los datos del pedido de autorización que el navegador trae del cliente.
type authRequest struct {
	ResponseType        string `json:"responseType"`
	ClientID            string `json:"clientId"`
	RedirectURI         string `json:"redirectUri"`
	CodeChallenge       string `json:"codeChallenge"`
	CodeChallengeMethod string `json:"codeChallengeMethod"`
	State               string `json:"state"`
	Scope               string `json:"scope"`
	Resource            string `json:"resource"`
	OrgID               string `json:"orgId"`
}

type oauthClient struct {
	ID   string
	Name string
}

var errBadAuthRequest = errors.New("bad authorization request")

// checkAuthRequest valida el pedido. Si el cliente o la dirección de vuelta no son válidos, no se
// vuelve a ningún lado: se muestra el error en Botear (OAuth 2.1 §4.1.2.1).
func (s *Server) checkAuthRequest(ctx context.Context, base string, in authRequest) (oauthClient, string, error) {
	var c oauthClient
	var uris []string
	err := s.DB.QueryRow(ctx, `SELECT id, name, redirect_uris FROM oauth_clients WHERE id = $1`, in.ClientID).Scan(&c.ID, &c.Name, &uris)
	if errors.Is(err, pgx.ErrNoRows) {
		return c, "This app isn't registered with Botear, or its registration expired. Remove Botear from the app's connectors and add it again.", errBadAuthRequest
	}
	if err != nil {
		return c, "", err
	}
	registered := false
	for _, u := range uris {
		if redirectMatches(u, in.RedirectURI) {
			registered = true
		}
	}
	if !registered {
		return c, "The app sent a return address it didn't register. Start the connection again from the app.", errBadAuthRequest
	}
	switch {
	case in.ResponseType != "code":
		return c, "The app asked for an unsupported kind of authorization.", errBadAuthRequest
	case in.CodeChallengeMethod != "S256" || !pkcePattern.MatchString(in.CodeChallenge):
		return c, "The app didn't send a valid PKCE challenge (S256), which Botear requires.", errBadAuthRequest
	case !sameResource(base, in.Resource):
		return c, "The app asked for access to a resource that isn't this Botear's MCP.", errBadAuthRequest
	case len(in.State) > MaxStateLength:
		return c, "The app sent a state value that is too long.", errBadAuthRequest
	}
	return c, "", nil
}

// redirectWith arma la vuelta al cliente con los parámetros dados, el state y el emisor (RFC 9207).
// La parte registrada de la dirección queda tal cual: los parámetros se agregan al final.
func redirectWith(base, redirectURI, state string, params map[string]string) string {
	u, _ := url.Parse(redirectURI)
	q := url.Values{}
	for k, v := range params {
		q.Set(k, v)
	}
	if state != "" {
		q.Set("state", state)
	}
	q.Set("iss", base)
	if u.RawQuery != "" {
		u.RawQuery += "&" + q.Encode()
	} else {
		u.RawQuery = q.Encode()
	}
	return u.String()
}

func (s *Server) decodeAuthRequest(w http.ResponseWriter, r *http.Request) (authRequest, oauthClient, bool) {
	var in authRequest
	base := s.BaseURL(r)
	if base == "" {
		svc.Error(w, http.StatusNotFound, svc.CodeNotFound, "Not found.")
		return in, oauthClient{}, false
	}
	if !svc.Decode(w, r, &in) {
		return in, oauthClient{}, false
	}
	c, msg, err := s.checkAuthRequest(r.Context(), base, in)
	if errors.Is(err, errBadAuthRequest) {
		svc.Error(w, http.StatusBadRequest, svc.CodeInvalid, msg)
		return in, c, false
	}
	if err != nil {
		svc.Error(w, http.StatusInternalServerError, svc.CodeUnavailable, "Could not check the connection request.")
		return in, c, false
	}
	return in, c, true
}

// checkAuthorization le dice a la pantalla de aprobar qué app pide entrar y a dónde se vuelve.
func (s *Server) checkAuthorization(w http.ResponseWriter, r *http.Request, id svc.Identity) {
	in, c, ok := s.decodeAuthRequest(w, r)
	if !ok {
		return
	}
	svc.JSON(w, http.StatusOK, map[string]string{"clientName": c.Name, "redirectHost": redirectTarget(in.RedirectURI)})
}

// denyAuthorization vuelve al cliente diciendo que la persona no aprobó.
func (s *Server) denyAuthorization(w http.ResponseWriter, r *http.Request, id svc.Identity) {
	in, _, ok := s.decodeAuthRequest(w, r)
	if !ok {
		return
	}
	svc.JSON(w, http.StatusOK, map[string]string{"redirectTo": redirectWith(s.BaseURL(r), in.RedirectURI, in.State,
		map[string]string{"error": "access_denied", "error_description": "The person didn't approve the connection."})})
}

// approveAuthorization da un código de un solo uso para la organización elegida, que tiene que
// ser una de las de la persona.
func (s *Server) approveAuthorization(w http.ResponseWriter, r *http.Request, id svc.Identity) {
	in, c, ok := s.decodeAuthRequest(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	orgID := in.OrgID
	if orgID == "" {
		orgID = id.OrgID
	}
	member, err := s.isMember(ctx, nil, id.UserID, orgID)
	if err != nil {
		svc.Error(w, http.StatusInternalServerError, svc.CodeUnavailable, "Could not approve the connection.")
		return
	}
	if !member {
		svc.Error(w, http.StatusNotFound, svc.CodeNotFound, "That organization isn't one of yours.")
		return
	}
	var grants int
	if err := s.DB.QueryRow(ctx, `SELECT count(*) FROM oauth_grants WHERE user_id = $1 AND refresh_expires_at > now() AND NOT (client_id = $2 AND org_id = $3)`,
		id.UserID, c.ID, orgID).Scan(&grants); err != nil {
		svc.Error(w, http.StatusInternalServerError, svc.CodeUnavailable, "Could not approve the connection.")
		return
	}
	if grants >= MaxGrantsPerUser {
		svc.Error(w, http.StatusConflict, svc.CodeConflict, fmt.Sprintf("You can have up to %d connected apps. Disconnect one in MCP access.", MaxGrantsPerUser))
		return
	}
	code, err := randomSecret("")
	if err != nil {
		svc.Error(w, http.StatusInternalServerError, svc.CodeUnavailable, "Could not approve the connection.")
		return
	}
	if _, err := s.DB.Exec(ctx, `INSERT INTO oauth_codes (code_hash, client_id, user_id, org_id, redirect_uri, code_challenge, scope, resource, expires_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)`, hashToken(code), c.ID, id.UserID, orgID, in.RedirectURI, in.CodeChallenge,
		Scope, in.Resource, time.Now().Add(AuthCodeTTL)); err != nil {
		svc.Error(w, http.StatusInternalServerError, svc.CodeUnavailable, "Could not approve the connection.")
		return
	}
	svc.JSON(w, http.StatusOK, map[string]string{"redirectTo": redirectWith(s.BaseURL(r), in.RedirectURI, in.State, map[string]string{"code": code})})
}

func randomSecret(prefix string) (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return prefix + base64.RawURLEncoding.EncodeToString(b), nil
}

type tokenPair struct {
	access, refresh string
	accessHash      []byte
	refreshHash     []byte
	accessExpires   time.Time
	refreshExpires  time.Time
}

func newTokenPair() (tokenPair, error) {
	var p tokenPair
	var err error
	if p.access, err = randomSecret(AccessTokenPrefix); err != nil {
		return p, err
	}
	if p.refresh, err = randomSecret(RefreshTokenPrefix); err != nil {
		return p, err
	}
	now := time.Now()
	p.accessHash, p.refreshHash = hashToken(p.access), hashToken(p.refresh)
	p.accessExpires, p.refreshExpires = now.Add(AccessTokenTTL), now.Add(RefreshTokenTTL)
	return p, nil
}

func writeTokens(w http.ResponseWriter, p tokenPair) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Pragma", "no-cache")
	svc.JSON(w, http.StatusOK, map[string]any{
		"access_token":  p.access,
		"token_type":    "Bearer",
		"expires_in":    int(AccessTokenTTL.Seconds()),
		"refresh_token": p.refresh,
		"scope":         Scope,
	})
}

// errInvalidGrant es un código o token de renovación que no vale (vencido, usado, de otro cliente).
var errInvalidGrant = errors.New("invalid grant")

// token es el endpoint de tokens: cambia un código por tokens, o renueva con el token de renovación.
func (s *Server) token(w http.ResponseWriter, r *http.Request) {
	if s.BaseURL(r) == "" {
		svc.Error(w, http.StatusNotFound, svc.CodeNotFound, "Not found.")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
	if err := r.ParseForm(); err != nil {
		oauthError(w, http.StatusBadRequest, "invalid_request", "Send the request as a form.")
		return
	}
	f := r.PostForm
	clientID := f.Get("client_id")
	if clientID == "" {
		// Algunos clientes mandan el id como usuario de Basic aunque no tengan secreto.
		if user, _, ok := r.BasicAuth(); ok {
			clientID = user
		}
	}
	if clientID == "" {
		oauthError(w, http.StatusUnauthorized, "invalid_client", "Send the client_id.")
		return
	}
	if !sameResource(s.BaseURL(r), f.Get("resource")) {
		oauthError(w, http.StatusBadRequest, "invalid_target", "The resource isn't this Botear's MCP.")
		return
	}
	var p tokenPair
	var err error
	switch f.Get("grant_type") {
	case "authorization_code":
		p, err = s.exchangeCode(r.Context(), clientID, f.Get("code"), f.Get("redirect_uri"), f.Get("code_verifier"), f.Get("resource"))
	case "refresh_token":
		p, err = s.refresh(r.Context(), clientID, f.Get("refresh_token"))
	default:
		oauthError(w, http.StatusBadRequest, "unsupported_grant_type", "Use authorization_code or refresh_token.")
		return
	}
	if errors.Is(err, errInvalidGrant) {
		oauthError(w, http.StatusBadRequest, "invalid_grant", "The code or refresh token is not valid, has expired or was already used. Connect again.")
		return
	}
	if err != nil {
		oauthError(w, http.StatusInternalServerError, "server_error", "Could not issue the token.")
		return
	}
	writeTokens(w, p)
}

func pkceMatches(verifier, challenge string) bool {
	if !pkcePattern.MatchString(verifier) {
		return false
	}
	sum := sha256.Sum256([]byte(verifier))
	return subtle.ConstantTimeCompare([]byte(base64.RawURLEncoding.EncodeToString(sum[:])), []byte(challenge)) == 1
}

func (s *Server) exchangeCode(ctx context.Context, clientID, code, redirectURI, verifier, resource string) (tokenPair, error) {
	p, err := newTokenPair()
	if err != nil {
		return p, err
	}
	err = pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		var c struct {
			clientID, userID, orgID, redirectURI, challenge, scope, resource string
			expires                                                          time.Time
			usedAt                                                           *time.Time
		}
		err := tx.QueryRow(ctx, `SELECT client_id, user_id, org_id, redirect_uri, code_challenge, scope, resource, expires_at, used_at
			FROM oauth_codes WHERE code_hash = $1 FOR UPDATE`, hashToken(code)).
			Scan(&c.clientID, &c.userID, &c.orgID, &c.redirectURI, &c.challenge, &c.scope, &c.resource, &c.expires, &c.usedAt)
		if errors.Is(err, pgx.ErrNoRows) {
			return errInvalidGrant
		}
		if err != nil {
			return err
		}
		if c.usedAt != nil {
			// Un código usado dos veces quiere decir que alguien más lo tiene: se corta lo que salió
			// de él (abajo, fuera de esta transacción, que se deshace con el error).
			return errUsedCode
		}
		if time.Now().After(c.expires) || c.clientID != clientID || c.redirectURI != redirectURI || !pkceMatches(verifier, c.challenge) ||
			(resource != "" && c.resource != "" && normalURL(resource) != normalURL(c.resource)) {
			return errInvalidGrant
		}
		// La persona tiene que seguir en la organización.
		if member, err := s.isMember(ctx, tx, c.userID, c.orgID); err != nil {
			return err
		} else if !member {
			return errInvalidGrant
		}
		// El límite de apps conectadas se cuenta con la fila de la persona bloqueada, así dos
		// cambios a la vez no lo pasan.
		if _, err := tx.Exec(ctx, `SELECT 1 FROM users WHERE id = $1 FOR NO KEY UPDATE`, c.userID); err != nil {
			return err
		}
		var grants int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM oauth_grants WHERE user_id = $1 AND refresh_expires_at > now()
			AND NOT (client_id = $2 AND org_id = $3)`, c.userID, c.clientID, c.orgID).Scan(&grants); err != nil {
			return err
		}
		if grants >= MaxGrantsPerUser {
			return errInvalidGrant
		}
		grantID := svc.NewID("grt")
		if c.resource == "" {
			c.resource = resource
		}
		// Una conexión por app, persona y organización: volver a conectar reemplaza la anterior.
		if _, err := tx.Exec(ctx, `DELETE FROM oauth_grants WHERE client_id = $1 AND user_id = $2 AND org_id = $3`, c.clientID, c.userID, c.orgID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO oauth_grants (id, client_id, user_id, org_id, scope, resource, access_hash, access_expires_at, refresh_hash, refresh_expires_at, last_used_at)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, now())`, grantID, c.clientID, c.userID, c.orgID, c.scope, c.resource,
			p.accessHash, p.accessExpires, p.refreshHash, p.refreshExpires); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE oauth_codes SET used_at = now(), grant_id = $2 WHERE code_hash = $1`, hashToken(code), grantID); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `UPDATE oauth_clients SET last_used_at = now() WHERE id = $1`, c.clientID)
		return err
	})
	if errors.Is(err, errUsedCode) {
		if _, derr := s.DB.Exec(ctx, `DELETE FROM oauth_grants WHERE id = (SELECT grant_id FROM oauth_codes WHERE code_hash = $1)`, hashToken(code)); derr != nil {
			return p, derr
		}
		return p, errInvalidGrant
	}
	return p, err
}

var errUsedCode = errors.New("code already used")

func (s *Server) refresh(ctx context.Context, clientID, refreshToken string) (tokenPair, error) {
	p, err := newTokenPair()
	if err != nil {
		return p, err
	}
	if !strings.HasPrefix(refreshToken, RefreshTokenPrefix) {
		return p, errInvalidGrant
	}
	h := hashToken(refreshToken)
	var reused bool
	err = pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		var grantID, grantClient, userID, orgID string
		var current bool
		var expires time.Time
		var rotated *time.Time
		// El token vigente o el anterior: si dos pedidos renuevan a la vez, el segundo espera al
		// primero y lo encuentra como anterior.
		err := tx.QueryRow(ctx, `SELECT id, client_id, user_id, org_id, refresh_expires_at, refresh_hash = $1, rotated_at
			FROM oauth_grants WHERE refresh_hash = $1 OR previous_refresh_hash = $1 FOR UPDATE`, h).
			Scan(&grantID, &grantClient, &userID, &orgID, &expires, &current, &rotated)
		if errors.Is(err, pgx.ErrNoRows) {
			return errInvalidGrant
		}
		if err != nil {
			return err
		}
		if grantClient != clientID || time.Now().After(expires) {
			return errInvalidGrant
		}
		if !current && (rotated == nil || time.Since(*rotated) > RefreshGrace) {
			// El anterior, pasado el rato de gracia: alguien más lo tiene. Se corta la conexión.
			reused = true
			return errInvalidGrant
		}
		if member, err := s.isMember(ctx, tx, userID, orgID); err != nil {
			return err
		} else if !member {
			return errInvalidGrant
		}
		if current {
			_, err = tx.Exec(ctx, `UPDATE oauth_grants SET access_hash = $2, access_expires_at = $3, previous_refresh_hash = refresh_hash,
				refresh_hash = $4, refresh_expires_at = $5, rotated_at = now(), last_used_at = now() WHERE id = $1`,
				grantID, p.accessHash, p.accessExpires, p.refreshHash, p.refreshExpires)
			return err
		}
		// Reintento con el anterior dentro del rato de gracia: tokens nuevos, y el anterior sigue
		// siendo el mismo, así que su gracia no se estira.
		_, err = tx.Exec(ctx, `UPDATE oauth_grants SET access_hash = $2, access_expires_at = $3, refresh_hash = $4,
			refresh_expires_at = $5, last_used_at = now() WHERE id = $1`,
			grantID, p.accessHash, p.accessExpires, p.refreshHash, p.refreshExpires)
		return err
	})
	if reused {
		if _, derr := s.DB.Exec(ctx, `DELETE FROM oauth_grants WHERE previous_refresh_hash = $1`, h); derr != nil {
			return p, derr
		}
	}
	return p, err
}

// Resolve da el usuario y la organización de un token de acceso vigente, o pgx.ErrNoRows.
func (s *Server) Resolve(ctx context.Context, token string) (string, string, error) {
	var userID, orgID string
	err := s.DB.QueryRow(ctx, `UPDATE oauth_grants SET last_used_at = now()
		WHERE access_hash = $1 AND access_expires_at > now() RETURNING user_id, org_id`, hashToken(token)).Scan(&userID, &orgID)
	return userID, orgID, err
}

// ConnectedApp es una app conectada por OAuth, sin sus tokens.
type ConnectedApp struct {
	ID         string     `json:"id"`
	Name       string     `json:"name"`
	CreatedAt  time.Time  `json:"createdAt"`
	LastUsedAt *time.Time `json:"lastUsedAt"`
}

func (s *Server) listConnectedApps(w http.ResponseWriter, r *http.Request, id svc.Identity) {
	rows, err := s.DB.Query(r.Context(), `SELECT g.id, c.name, g.created_at, g.last_used_at FROM oauth_grants g
		JOIN oauth_clients c ON c.id = g.client_id WHERE g.user_id = $1 AND g.org_id = $2 AND g.refresh_expires_at > now()
		ORDER BY g.created_at, g.id`, id.UserID, id.OrgID)
	if err != nil {
		svc.Error(w, http.StatusInternalServerError, svc.CodeUnavailable, "Could not list the connected apps.")
		return
	}
	apps, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (ConnectedApp, error) {
		var c ConnectedApp
		err := row.Scan(&c.ID, &c.Name, &c.CreatedAt, &c.LastUsedAt)
		return c, err
	})
	if err != nil {
		svc.Error(w, http.StatusInternalServerError, svc.CodeUnavailable, "Could not list the connected apps.")
		return
	}
	svc.JSON(w, http.StatusOK, map[string]any{"apps": apps, "available": s.BaseURL(r) != ""})
}

func (s *Server) disconnectApp(w http.ResponseWriter, r *http.Request, id svc.Identity) {
	tag, err := s.DB.Exec(r.Context(), `DELETE FROM oauth_grants WHERE id = $1 AND user_id = $2 AND org_id = $3`, r.PathValue("id"), id.UserID, id.OrgID)
	if err != nil {
		svc.Error(w, http.StatusInternalServerError, svc.CodeUnavailable, "Could not disconnect the app.")
		return
	}
	if tag.RowsAffected() == 0 {
		svc.Error(w, http.StatusNotFound, svc.CodeNotFound, "App not found.")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// Cleanup borra lo vencido. Los códigos usados quedan un día, para notar si alguien vuelve a usar
// uno. El registro de apps es público: las que nunca se usaron se borran al mes, y las que ya no
// tienen conexiones, a los seis meses de su último uso. Las apps guardan su registro, así que no se
// borra enseguida: volver a conectar la misma app sigue andando.
func (s *Server) Cleanup(ctx context.Context) error {
	for _, q := range []string{
		`DELETE FROM oauth_codes WHERE expires_at < now() - interval '1 day'`,
		`DELETE FROM oauth_grants WHERE refresh_expires_at < now()`,
		`DELETE FROM oauth_clients c WHERE COALESCE(c.last_used_at, c.created_at) < now() - (CASE WHEN c.last_used_at IS NULL
			THEN interval '30 days' ELSE interval '180 days' END) AND NOT EXISTS (SELECT 1 FROM oauth_grants g WHERE g.client_id = c.id)`,
	} {
		if _, err := s.DB.Exec(ctx, q); err != nil {
			return err
		}
	}
	return nil
}

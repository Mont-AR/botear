// Package app tiene la lógica del servicio users: organización, usuarios y sesiones.
package app

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"net/http"
	"net/mail"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Mont-AR/botear/pkg/svc"
	"github.com/Mont-AR/botear/pkg/svc/oauth"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// SessionTTL es cuánto dura una sesión.
const SessionTTL = 30 * 24 * time.Hour

// App es el servicio users.
type App struct {
	DB *pgxpool.Pool
	// Mode es local o cloud. En local, la primera cuenta se crea desde la pantalla de inicio.
	Mode string
}

// User es la persona que usa la instalación, sin su contraseña. En la versión local siempre es la dueña.
type User struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Email string `json:"email"`
	Role  string `json:"role"`
}

// Organization son los datos del negocio. Se guardan en la tabla organizations,
// que en la versión local es un único espacio de trabajo interno.
type Organization struct {
	Name     string `json:"name"`
	TimeZone string `json:"timeZone"`
}

type session struct {
	Token        string       `json:"token"`
	ExpiresAt    time.Time    `json:"expiresAt"`
	User         User         `json:"user"`
	Organization Organization `json:"organization"`
}

// OAuth deja que una app use el MCP después de que la persona entra y la aprueba en el navegador. La
// dirección la pone el gateway en cada pedido.
func (a *App) OAuth() *oauth.Server {
	return &oauth.Server{
		DB:          a.DB,
		BaseURL:     func(r *http.Request) string { return r.Header.Get(svc.HeaderBaseURL) },
		MemberQuery: `SELECT 1 FROM users WHERE id = $1 AND org_id = $2`,
	}
}

// Routes arma las rutas del servicio.
func (a *App) Routes() *http.ServeMux {
	mux := http.NewServeMux()
	svc.Health(mux)
	mux.HandleFunc("GET /v1/setup", a.getSetup)
	mux.HandleFunc("POST /v1/setup", a.setup)
	mux.HandleFunc("POST /v1/login", a.login)
	mux.HandleFunc("GET /v1/me", svc.Authed(a.me))
	mux.HandleFunc("PUT /v1/organization", svc.Authed(a.updateOrganization))
	mux.HandleFunc("GET /v1/members", svc.Authed(a.members))
	mux.HandleFunc("GET /v1/roles", svc.Authed(a.roles))
	mux.HandleFunc("POST /internal/sessions/resolve", a.resolve)
	mux.HandleFunc("POST /internal/sessions/revoke", a.revoke)
	mux.HandleFunc("GET /v1/me/tokens", svc.Authed(a.listTokens))
	mux.HandleFunc("POST /v1/me/tokens", svc.Authed(a.createToken))
	mux.HandleFunc("DELETE /v1/me/tokens/{id}", svc.Authed(a.deleteToken))
	mux.HandleFunc("POST /internal/tokens/resolve", a.resolveToken)
	mux.HandleFunc("GET /internal/orgs/{org}/members/{id}", a.memberIdentity)
	a.OAuth().Routes(mux)
	// El gateway también pasa las rutas de equipos y registro, que solo tiene la nube.
	mux.HandleFunc("/", func(w http.ResponseWriter, _ *http.Request) {
		svc.Error(w, http.StatusNotFound, svc.CodeNotFound, "Not available in this installation.")
	})
	return mux
}

func (a *App) needsSetup(ctx context.Context) (bool, error) {
	var exists bool
	err := a.DB.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM users)`).Scan(&exists)
	return !exists, err
}

func (a *App) getSetup(w http.ResponseWriter, r *http.Request) {
	needs, err := a.needsSetup(r.Context())
	if err != nil {
		svc.Error(w, http.StatusInternalServerError, svc.CodeUnavailable, "Could not read the setup state.")
		return
	}
	svc.JSON(w, http.StatusOK, map[string]any{"needsSetup": needs && a.Mode == "local", "mode": a.Mode})
}

type setupInput struct {
	Name         string `json:"name"`
	Email        string `json:"email"`
	Password     string `json:"password"`
	Organization string `json:"organization"`
	TimeZone     string `json:"timeZone"`
}

// Largos máximos, en caracteres. Son los mismos que en la nube.
const (
	MaxNameLength     = 100
	MaxPasswordLength = 256
)

func validName(s string) bool {
	return s != "" && s == svc.CleanText(s) && utf8.RuneCountInString(s) <= MaxNameLength
}

// validTimeZone acepta nombres como America/Argentina/Buenos_Aires. "Local" es la del servidor, y los
// navegadores no la conocen.
func validTimeZone(s string) bool {
	_, err := time.LoadLocation(s)
	return err == nil && s != "" && s != "Local"
}

func validEmail(s string) bool {
	addr, err := mail.ParseAddress(s)
	return err == nil && addr.Address == s
}

// setup crea la organización y su dueño. Solo funciona en modo local y una vez.
func (a *App) setup(w http.ResponseWriter, r *http.Request) {
	if a.Mode != "local" {
		svc.Error(w, http.StatusForbidden, svc.CodeForbidden, "Sign-up isn't part of this service. Botear's cloud has its own accounts service.")
		return
	}
	var in setupInput
	if !svc.Decode(w, r, &in) {
		return
	}
	in.Name, in.Organization = strings.TrimSpace(in.Name), strings.TrimSpace(in.Organization)
	in.Email = strings.ToLower(strings.TrimSpace(in.Email))
	if in.TimeZone == "" {
		in.TimeZone = "UTC"
	}
	if !validTimeZone(in.TimeZone) {
		svc.Error(w, http.StatusBadRequest, svc.CodeInvalid, "Choose a valid time zone.")
		return
	}
	switch {
	case !validName(in.Name):
		svc.Error(w, http.StatusBadRequest, svc.CodeInvalid, "Enter your name, up to 100 characters.")
		return
	case !validName(in.Organization):
		svc.Error(w, http.StatusBadRequest, svc.CodeInvalid, "Enter your business name, up to 100 characters.")
		return
	case !validEmail(in.Email):
		svc.Error(w, http.StatusBadRequest, svc.CodeInvalid, "Enter a valid email.")
		return
	case utf8.RuneCountInString(in.Password) < 8:
		svc.Error(w, http.StatusBadRequest, svc.CodeInvalid, "The password needs at least 8 characters.")
		return
	case utf8.RuneCountInString(in.Password) > MaxPasswordLength:
		svc.Error(w, http.StatusBadRequest, svc.CodeInvalid, "The password is too long. Use up to 256 characters.")
		return
	}
	hash, err := HashPassword(in.Password)
	if err != nil {
		svc.Error(w, http.StatusInternalServerError, svc.CodeUnavailable, "Could not create the account.")
		return
	}
	ctx := r.Context()
	tx, err := a.DB.Begin(ctx)
	if err != nil {
		svc.Error(w, http.StatusInternalServerError, svc.CodeUnavailable, "Could not create the account.")
		return
	}
	defer tx.Rollback(ctx)
	// El bloqueo evita que dos pedidos simultáneos creen dos dueños.
	if _, err := tx.Exec(ctx, `LOCK TABLE users IN EXCLUSIVE MODE`); err != nil {
		svc.Error(w, http.StatusInternalServerError, svc.CodeUnavailable, "Could not create the account.")
		return
	}
	var exists bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM users)`).Scan(&exists); err != nil || exists {
		svc.Error(w, http.StatusConflict, svc.CodeConflict, "This installation already has an owner. Sign in instead.")
		return
	}
	orgID, userID := svc.NewID("org"), svc.NewID("u")
	if _, err := tx.Exec(ctx, `INSERT INTO organizations (id, name, time_zone) VALUES ($1, $2, $3)`, orgID, in.Organization, in.TimeZone); err != nil {
		svc.Error(w, http.StatusInternalServerError, svc.CodeUnavailable, "Could not create the account.")
		return
	}
	if _, err := tx.Exec(ctx, `INSERT INTO users (id, org_id, name, email, password_hash, role) VALUES ($1, $2, $3, $4, $5, 'owner')`,
		userID, orgID, in.Name, in.Email, hash); err != nil {
		svc.Error(w, http.StatusInternalServerError, svc.CodeUnavailable, "Could not create the account.")
		return
	}
	s, err := newSession(ctx, tx, userID)
	if err != nil {
		svc.Error(w, http.StatusInternalServerError, svc.CodeUnavailable, "Could not create the account.")
		return
	}
	if err := tx.Commit(ctx); err != nil {
		svc.Error(w, http.StatusInternalServerError, svc.CodeUnavailable, "Could not create the account.")
		return
	}
	s.User = User{ID: userID, Name: in.Name, Email: in.Email, Role: "owner"}
	s.Organization = Organization{Name: in.Organization, TimeZone: in.TimeZone}
	svc.JSON(w, http.StatusCreated, s)
}

func hashToken(token string) []byte {
	sum := sha256.Sum256([]byte(token))
	return sum[:]
}

func newSession(ctx context.Context, tx pgx.Tx, userID string) (session, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return session{}, err
	}
	token := base64.RawURLEncoding.EncodeToString(b)
	expires := time.Now().Add(SessionTTL).UTC().Truncate(time.Second)
	_, err := tx.Exec(ctx, `INSERT INTO sessions (token_hash, user_id, expires_at) VALUES ($1, $2, $3)`, hashToken(token), userID, expires)
	return session{Token: token, ExpiresAt: expires}, err
}

func (a *App) login(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Email    string `json:"email"`
		Password string `json:"password"`
	}
	if !svc.Decode(w, r, &in) {
		return
	}
	ctx := r.Context()
	email := strings.ToLower(strings.TrimSpace(in.Email))
	var u User
	var hash, orgID string
	var org Organization
	err := a.DB.QueryRow(ctx, `SELECT u.id, u.name, u.email, u.role, u.password_hash, o.id, o.name, o.time_zone
		FROM users u JOIN organizations o ON o.id = u.org_id WHERE u.email = $1`, email).
		Scan(&u.ID, &u.Name, &u.Email, &u.Role, &hash, &orgID, &org.Name, &org.TimeZone)
	if errors.Is(err, pgx.ErrNoRows) {
		CheckPassword(in.Password, dummyHash)
		svc.Error(w, http.StatusUnauthorized, svc.CodeUnauthorized, "The email or password is wrong.")
		return
	}
	if err != nil {
		svc.Error(w, http.StatusInternalServerError, svc.CodeUnavailable, "Could not sign in.")
		return
	}
	if !CheckPassword(in.Password, hash) {
		svc.Error(w, http.StatusUnauthorized, svc.CodeUnauthorized, "The email or password is wrong.")
		return
	}
	tx, err := a.DB.Begin(ctx)
	if err != nil {
		svc.Error(w, http.StatusInternalServerError, svc.CodeUnavailable, "Could not sign in.")
		return
	}
	defer tx.Rollback(ctx)
	_, _ = tx.Exec(ctx, `DELETE FROM sessions WHERE user_id = $1 AND expires_at < now()`, u.ID)
	s, err := newSession(ctx, tx, u.ID)
	if err != nil || tx.Commit(ctx) != nil {
		svc.Error(w, http.StatusInternalServerError, svc.CodeUnavailable, "Could not sign in.")
		return
	}
	s.User, s.Organization = u, org
	svc.JSON(w, http.StatusOK, s)
}

type tokenInput struct {
	Token string `json:"token"`
}

// resolve devuelve la identidad de una sesión vigente. Lo usa el gateway en cada pedido.
func (a *App) resolve(w http.ResponseWriter, r *http.Request) {
	var in tokenInput
	if !svc.Decode(w, r, &in) {
		return
	}
	var id svc.Identity
	err := a.DB.QueryRow(r.Context(), `SELECT u.id, u.org_id, u.role FROM sessions s JOIN users u ON u.id = s.user_id
		WHERE s.token_hash = $1 AND s.expires_at > now()`, hashToken(in.Token)).Scan(&id.UserID, &id.OrgID, &id.Role)
	if errors.Is(err, pgx.ErrNoRows) {
		svc.Error(w, http.StatusUnauthorized, svc.CodeUnauthorized, "Your session expired. Sign in again.")
		return
	}
	if err != nil {
		svc.Error(w, http.StatusInternalServerError, svc.CodeUnavailable, "Could not check the session.")
		return
	}
	svc.JSON(w, http.StatusOK, id)
}

// memberIdentity dice qué puede hacer una persona de la organización. Lo usa conversations antes de
// asignarle una conversación. Alguien de otra organización no existe.
func (a *App) memberIdentity(w http.ResponseWriter, r *http.Request) {
	var id svc.Identity
	err := a.DB.QueryRow(r.Context(), `SELECT id, org_id, role FROM users WHERE id = $1 AND org_id = $2`,
		r.PathValue("id"), r.PathValue("org")).Scan(&id.UserID, &id.OrgID, &id.Role)
	if errors.Is(err, pgx.ErrNoRows) {
		svc.Error(w, http.StatusNotFound, svc.CodeNotFound, "That member doesn't exist.")
		return
	}
	if err != nil {
		svc.Error(w, http.StatusInternalServerError, svc.CodeUnavailable, "Could not read the member.")
		return
	}
	svc.JSON(w, http.StatusOK, id)
}

func (a *App) revoke(w http.ResponseWriter, r *http.Request) {
	var in tokenInput
	if !svc.Decode(w, r, &in) {
		return
	}
	if _, err := a.DB.Exec(r.Context(), `DELETE FROM sessions WHERE token_hash = $1`, hashToken(in.Token)); err != nil {
		svc.Error(w, http.StatusInternalServerError, svc.CodeUnavailable, "Could not sign out.")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *App) me(w http.ResponseWriter, r *http.Request, id svc.Identity) {
	var u User
	var org Organization
	err := a.DB.QueryRow(r.Context(), `SELECT u.id, u.name, u.email, u.role, o.name, o.time_zone
		FROM users u JOIN organizations o ON o.id = u.org_id WHERE u.id = $1 AND u.org_id = $2`, id.UserID, id.OrgID).
		Scan(&u.ID, &u.Name, &u.Email, &u.Role, &org.Name, &org.TimeZone)
	if errors.Is(err, pgx.ErrNoRows) {
		svc.Error(w, http.StatusUnauthorized, svc.CodeUnauthorized, "Sign in to continue.")
		return
	}
	if err != nil {
		svc.Error(w, http.StatusInternalServerError, svc.CodeUnavailable, "Could not read your account.")
		return
	}
	svc.JSON(w, http.StatusOK, map[string]any{"user": u, "organization": org})
}

// members son las personas de la organización: en local, solo quien instaló Botear.
func (a *App) members(w http.ResponseWriter, r *http.Request, id svc.Identity) {
	rows, err := a.DB.Query(r.Context(), `SELECT id, name, email, role FROM users WHERE org_id = $1 ORDER BY id`, id.OrgID)
	if err != nil {
		svc.Error(w, http.StatusInternalServerError, svc.CodeUnavailable, "Could not read the members.")
		return
	}
	members, err := pgx.CollectRows(rows, pgx.RowToStructByPos[User])
	if err != nil {
		svc.Error(w, http.StatusInternalServerError, svc.CodeUnavailable, "Could not read the members.")
		return
	}
	svc.JSON(w, http.StatusOK, map[string]any{"members": members})
}

// roles está vacío en local: el rol de dueño es fijo y no hay otros.
func (a *App) roles(w http.ResponseWriter, _ *http.Request, _ svc.Identity) {
	svc.JSON(w, http.StatusOK, map[string]any{"roles": []any{}})
}

func (a *App) updateOrganization(w http.ResponseWriter, r *http.Request, id svc.Identity) {
	if !id.IsOwner() {
		svc.Error(w, http.StatusForbidden, svc.CodeForbidden, "Only the owner can change the settings.")
		return
	}
	var in Organization
	if !svc.Decode(w, r, &in) {
		return
	}
	in.Name = strings.TrimSpace(in.Name)
	if !validName(in.Name) {
		svc.Error(w, http.StatusBadRequest, svc.CodeInvalid, "The organization needs a name of up to 100 characters.")
		return
	}
	if !validTimeZone(in.TimeZone) {
		svc.Error(w, http.StatusBadRequest, svc.CodeInvalid, "Choose a valid time zone.")
		return
	}
	if _, err := a.DB.Exec(r.Context(), `UPDATE organizations SET name = $1, time_zone = $2 WHERE id = $3`, in.Name, in.TimeZone, id.OrgID); err != nil {
		svc.Error(w, http.StatusInternalServerError, svc.CodeUnavailable, "Could not save the settings.")
		return
	}
	svc.JSON(w, http.StatusOK, in)
}

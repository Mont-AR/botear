package app

import (
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Mont-AR/botear/pkg/svc"
	"github.com/Mont-AR/botear/pkg/svc/oauth"
	"github.com/jackc/pgx/v5"
)

const (
	// TokenPrefix marca los tokens personales, para reconocerlos si se filtran.
	TokenPrefix = "btr_"
	// MaxTokensPerUser es cuántos tokens personales puede tener una persona.
	MaxTokensPerUser = 20
	// MaxTokenNameLength es el largo máximo del nombre de un token.
	MaxTokenNameLength = 60
	// MaxTokenDays es el vencimiento más largo que se puede elegir. 0 es sin vencimiento.
	MaxTokenDays = 365
)

// Token es un token personal, sin el valor: solo se muestra una vez, al crearlo.
type Token struct {
	ID         string     `json:"id"`
	Name       string     `json:"name"`
	Prefix     string     `json:"prefix"`
	CreatedAt  time.Time  `json:"createdAt"`
	LastUsedAt *time.Time `json:"lastUsedAt"`
	ExpiresAt  *time.Time `json:"expiresAt"`
}

const tokenColumns = `id, name, prefix, created_at, last_used_at, expires_at`

func scanToken(row pgx.Row) (Token, error) {
	var t Token
	err := row.Scan(&t.ID, &t.Name, &t.Prefix, &t.CreatedAt, &t.LastUsedAt, &t.ExpiresAt)
	return t, err
}

func (a *App) listTokens(w http.ResponseWriter, r *http.Request, id svc.Identity) {
	rows, err := a.DB.Query(r.Context(), `SELECT `+tokenColumns+` FROM api_tokens WHERE user_id = $1 ORDER BY created_at, id`, id.UserID)
	if err != nil {
		svc.Error(w, http.StatusInternalServerError, svc.CodeUnavailable, "Could not list the tokens.")
		return
	}
	tokens, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (Token, error) { return scanToken(row) })
	if err != nil {
		svc.Error(w, http.StatusInternalServerError, svc.CodeUnavailable, "Could not list the tokens.")
		return
	}
	svc.JSON(w, http.StatusOK, map[string]any{"tokens": tokens})
}

func (a *App) createToken(w http.ResponseWriter, r *http.Request, id svc.Identity) {
	var in struct {
		Name          string `json:"name"`
		ExpiresInDays int    `json:"expiresInDays"`
	}
	if !svc.Decode(w, r, &in) {
		return
	}
	name := strings.TrimSpace(in.Name)
	if name == "" || utf8.RuneCountInString(name) > MaxTokenNameLength {
		svc.Error(w, http.StatusBadRequest, svc.CodeInvalid, fmt.Sprintf("Give the token a name of up to %d characters.", MaxTokenNameLength))
		return
	}
	if in.ExpiresInDays < 0 || in.ExpiresInDays > MaxTokenDays {
		svc.Error(w, http.StatusBadRequest, svc.CodeInvalid, fmt.Sprintf("The token can last up to %d days, or never expire.", MaxTokenDays))
		return
	}
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		svc.Error(w, http.StatusInternalServerError, svc.CodeUnavailable, "Could not create the token.")
		return
	}
	value := TokenPrefix + base64.RawURLEncoding.EncodeToString(b)
	var expires *time.Time
	if in.ExpiresInDays > 0 {
		t := time.Now().Add(time.Duration(in.ExpiresInDays) * 24 * time.Hour).UTC().Truncate(time.Second)
		expires = &t
	}
	// La fila de la persona queda bloqueada hasta el final, así dos pedidos a la vez no pasan el
	// límite: el segundo cuenta después de que el primero guardó su token.
	var t Token
	errNoUser := errors.New("user not found")
	err := pgx.BeginFunc(r.Context(), a.DB, func(tx pgx.Tx) error {
		// Bloquea al usuario para que dos pedidos a la vez no pasen juntos del límite.
		var owner string
		if err := tx.QueryRow(r.Context(), `SELECT id FROM users WHERE id = $1 FOR NO KEY UPDATE`, id.UserID).Scan(&owner); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return errNoUser
			}
			return err
		}
		var err error
		t, err = scanToken(tx.QueryRow(r.Context(), `INSERT INTO api_tokens (id, user_id, name, prefix, token_hash, expires_at)
			SELECT $1, $2, $3, $4, $5, $6 WHERE (SELECT count(*) FROM api_tokens WHERE user_id = $2) < $7
			RETURNING `+tokenColumns, svc.NewID("tok"), owner, name, value[:len(TokenPrefix)+4], hashToken(value), expires, MaxTokensPerUser))
		return err
	})
	if errors.Is(err, errNoUser) {
		svc.Error(w, http.StatusUnauthorized, svc.CodeUnauthorized, "Your session is no longer valid. Sign in again.")
		return
	}
	if errors.Is(err, pgx.ErrNoRows) {
		svc.Error(w, http.StatusConflict, svc.CodeConflict, fmt.Sprintf("You can have up to %d tokens. Delete one you don't use.", MaxTokensPerUser))
		return
	}
	if err != nil {
		svc.Error(w, http.StatusInternalServerError, svc.CodeUnavailable, "Could not create the token.")
		return
	}
	svc.JSON(w, http.StatusCreated, map[string]any{"token": t, "value": value})
}

func (a *App) deleteToken(w http.ResponseWriter, r *http.Request, id svc.Identity) {
	tag, err := a.DB.Exec(r.Context(), `DELETE FROM api_tokens WHERE id = $1 AND user_id = $2`, r.PathValue("id"), id.UserID)
	if err != nil {
		svc.Error(w, http.StatusInternalServerError, svc.CodeUnavailable, "Could not delete the token.")
		return
	}
	if tag.RowsAffected() == 0 {
		svc.Error(w, http.StatusNotFound, svc.CodeNotFound, "Token not found.")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// resolveToken da la identidad de un token personal o de una app conectada, si está vigente. El rol es el que la persona tiene hoy.
func (a *App) resolveToken(w http.ResponseWriter, r *http.Request) {
	var in tokenInput
	if !svc.Decode(w, r, &in) {
		return
	}
	var id svc.Identity
	err := errors.New("not a token")
	known := true
	switch {
	case strings.HasPrefix(in.Token, TokenPrefix):
		err = a.DB.QueryRow(r.Context(), `UPDATE api_tokens t SET last_used_at = now() FROM users u
			WHERE t.token_hash = $1 AND u.id = t.user_id AND (t.expires_at IS NULL OR t.expires_at > now())
			RETURNING u.id, u.org_id, u.role`, hashToken(in.Token)).Scan(&id.UserID, &id.OrgID, &id.Role)
	case strings.HasPrefix(in.Token, oauth.AccessTokenPrefix):
		var userID, orgID string
		if userID, orgID, err = a.OAuth().Resolve(r.Context(), in.Token); err == nil {
			err = a.DB.QueryRow(r.Context(), `SELECT id, org_id, role FROM users WHERE id = $1 AND org_id = $2`, userID, orgID).
				Scan(&id.UserID, &id.OrgID, &id.Role)
		}
	default:
		known = false
	}
	if err != nil && !errors.Is(err, pgx.ErrNoRows) && known {
		svc.Error(w, http.StatusInternalServerError, svc.CodeUnavailable, "Could not check the token.")
		return
	}
	if err != nil {
		svc.Error(w, http.StatusUnauthorized, svc.CodeUnauthorized, "The token is not valid or has expired. Connect again, or create a new token in Botear's settings.")
		return
	}
	svc.JSON(w, http.StatusOK, id)
}

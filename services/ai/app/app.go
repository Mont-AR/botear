// Package app es el servicio ai: conexiones de cada organización a un proveedor de IA
// (Claude, ChatGPT, DeepSeek, Gemini, Groq, OpenRouter, OpenCode o LM Studio) y las respuestas que piden los flujos.
package app

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Mont-AR/botear/pkg/svc"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Límites de lo que se guarda y de lo que se le manda al modelo.
const (
	MaxNameLength    = 80
	MaxModelLength   = 200
	MaxURLLength     = 2048
	MaxSecretLength  = 1000
	MaxMessages      = 60
	MaxPromptBytes   = 256 << 10
	DefaultMaxTokens = 2048
	MaxTokens        = 16000
	TestMaxTokens    = 1024
	ProviderTimeout  = 45 * time.Second
	// MaxProviderTimeout es lo más que puede pedir esperar quien llama, como flows al crear un flujo.
	MaxProviderTimeout = 110 * time.Second
	MaxResponseBytes   = 2 << 20
	MaxRequestBodyLen  = MaxPromptBytes + 64<<10
)

// App es el servicio ai.
type App struct {
	DB       *pgxpool.Pool
	Sealer   *svc.Sealer
	Outbound svc.Outbound
	// InUse devuelve el nombre de un flujo que usa la conexión, o "" si ninguno la usa.
	InUse func(ctx context.Context, orgID, connectionID string) (string, error)
}

// Connection es una conexión tal como la ve el frontend. La clave nunca sale.
type Connection struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Provider  string `json:"provider"`
	Model     string `json:"model"`
	BaseURL   string `json:"baseUrl"`
	SecretSet bool   `json:"secretSet"`
	// MaxTokens es el máximo por respuesta, pensamiento incluido. 0: Botear elige según el uso.
	MaxTokens int `json:"maxTokens"`
	// Thinking es adaptive, enabled u off (solo Claude). Vacío: lo que haga el modelo.
	Thinking string `json:"thinking"`
	// Effort es el nivel de esfuerzo. Vacío: el del modelo.
	Effort string `json:"effort"`

	secret []byte
}

// Routes arma las rutas del servicio.
func (a *App) Routes() *http.ServeMux {
	mux := http.NewServeMux()
	svc.Health(mux)
	mux.HandleFunc("GET /v1/ai-connections", svc.Authed(a.list))
	mux.HandleFunc("POST /v1/ai-connections", svc.Authed(a.create))
	mux.HandleFunc("PUT /v1/ai-connections/{id}", svc.Authed(a.update))
	mux.HandleFunc("DELETE /v1/ai-connections/{id}", svc.Authed(a.delete))
	mux.HandleFunc("POST /v1/ai-connections/{id}/test", svc.Authed(a.test))
	mux.HandleFunc("POST /v1/ai-connections/test", svc.Authed(a.testDraft))
	mux.HandleFunc("PUT /v1/ai-connections/tasks", svc.Authed(a.saveTasks))
	mux.HandleFunc("POST /v1/ai-connections/models", svc.Authed(a.models))
	mux.HandleFunc("POST /v1/ai-connections/{id}/chat", svc.Authed(a.chat))
	mux.HandleFunc("GET /internal/orgs/{org}/ai-connections", a.internalList)
	mux.HandleFunc("POST /internal/orgs/{org}/ai-connections/{id}/complete", a.complete)
	return mux
}

const columns = `id, name, provider, model, base_url, secret, max_tokens, thinking, effort`

func scan(row pgx.Row) (Connection, error) {
	var c Connection
	err := row.Scan(&c.ID, &c.Name, &c.Provider, &c.Model, &c.BaseURL, &c.secret, &c.MaxTokens, &c.Thinking, &c.Effort)
	c.SecretSet = len(c.secret) > 0
	return c, err
}

func (a *App) find(w http.ResponseWriter, r *http.Request, orgID string) (Connection, bool) {
	c, err := scan(a.DB.QueryRow(r.Context(), `SELECT `+columns+` FROM ai_connections WHERE org_id = $1 AND id = $2`, orgID, r.PathValue("id")))
	if errors.Is(err, pgx.ErrNoRows) {
		svc.Error(w, http.StatusNotFound, svc.CodeNotFound, "This AI connection doesn't exist.")
		return c, false
	}
	if err != nil {
		svc.Error(w, http.StatusInternalServerError, svc.CodeUnavailable, "Could not read the AI connection.")
		return c, false
	}
	return c, true
}

func requireOwner(w http.ResponseWriter, id svc.Identity) bool {
	if !id.IsOwner() {
		svc.Error(w, http.StatusForbidden, svc.CodeForbidden, "Only the owner can change AI connections.")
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
	rows, err := a.DB.Query(r.Context(), `SELECT `+columns+` FROM ai_connections WHERE org_id = $1 ORDER BY created_at`, id.OrgID)
	if err != nil {
		svc.Error(w, http.StatusInternalServerError, svc.CodeUnavailable, "Could not list the AI connections.")
		return
	}
	out, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (Connection, error) { return scan(row) })
	if err != nil {
		svc.Error(w, http.StatusInternalServerError, svc.CodeUnavailable, "Could not list the AI connections.")
		return
	}
	tasks, err := a.tasks(r.Context(), id.OrgID)
	if err != nil {
		svc.Error(w, http.StatusInternalServerError, svc.CodeUnavailable, "Could not list the AI connections.")
		return
	}
	svc.JSON(w, http.StatusOK, map[string]any{"connections": out, "tasks": tasks})
}

type connectionInput struct {
	Name     string `json:"name"`
	Provider string `json:"provider"`
	Model    string `json:"model"`
	BaseURL  string `json:"baseUrl"`
	Secret   string `json:"secret"`
	// Opciones avanzadas: vacías o 0 si no se tocan.
	MaxTokens int    `json:"maxTokens"`
	Thinking  string `json:"thinking"`
	Effort    string `json:"effort"`
}

var modelPattern = regexp.MustCompile(`^[\x21-\x7E]+$`)

// clean valida lo que cargó el usuario y completa la URL del proveedor. Devuelve un mensaje para la interfaz, o "".
func (a *App) clean(in *connectionInput, hadSecret bool) string {
	in.Name = strings.TrimSpace(in.Name)
	in.Model = strings.TrimSpace(in.Model)
	in.BaseURL = strings.TrimRight(strings.TrimSpace(in.BaseURL), "/")
	in.Secret = strings.TrimSpace(in.Secret)
	in.Thinking = strings.TrimSpace(in.Thinking)
	in.Effort = strings.TrimSpace(in.Effort)
	p, ok := FindProvider(in.Provider)
	switch {
	case in.Name == "":
		return "The connection needs a name."
	case utf8.RuneCountInString(in.Name) > MaxNameLength:
		return fmt.Sprintf("The name can have up to %d characters.", MaxNameLength)
	case !ok:
		return "Choose a provider."
	case in.Model == "":
		return "Enter the model name."
	case len(in.Model) > MaxModelLength || !modelPattern.MatchString(in.Model):
		return "Enter the model name exactly as your provider shows it, without spaces."
	case len(in.Secret) > MaxSecretLength:
		return "The API key is too long."
	case strings.ContainsAny(in.Secret, "\r\n"):
		return "The API key can't have line breaks."
	case p.KeyRequired && in.Secret == "" && !hadSecret:
		return "Enter the API key."
	}
	if msg := cleanOptions(in.Provider, in.Model, in.MaxTokens, in.Thinking, in.Effort); msg != "" {
		return msg
	}
	if in.BaseURL == "" {
		in.BaseURL = p.DefaultURL
	}
	if in.BaseURL == "" {
		return "Enter the URL of the LM Studio server, for example http://host.docker.internal:1234/v1."
	}
	if len(in.BaseURL) > MaxURLLength {
		return "The URL is too long."
	}
	return a.Outbound.CheckURL(in.BaseURL)
}

func (a *App) seal(connID, secret string) ([]byte, error) {
	if secret == "" {
		return nil, nil
	}
	return a.Sealer.Seal(connID, map[string]string{"secret": secret})
}

func (a *App) create(w http.ResponseWriter, r *http.Request, id svc.Identity) {
	if !requireOwner(w, id) {
		return
	}
	var in connectionInput
	if !svc.Decode(w, r, &in) {
		return
	}
	if msg := a.clean(&in, false); msg != "" {
		svc.Error(w, http.StatusBadRequest, svc.CodeInvalid, msg)
		return
	}
	connID := svc.NewID("ai")
	secret, err := a.seal(connID, in.Secret)
	if err != nil {
		svc.Error(w, http.StatusInternalServerError, svc.CodeUnavailable, "Could not save the API key.")
		return
	}
	c, err := scan(a.DB.QueryRow(r.Context(), `INSERT INTO ai_connections (id, org_id, name, provider, model, base_url, secret, max_tokens, thinking, effort)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10) RETURNING `+columns,
		connID, id.OrgID, in.Name, in.Provider, in.Model, in.BaseURL, secret, in.MaxTokens, in.Thinking, in.Effort))
	if err != nil {
		svc.Error(w, http.StatusInternalServerError, svc.CodeUnavailable, "Could not save the AI connection.")
		return
	}
	svc.JSON(w, http.StatusCreated, c)
}

const keyAgain = "Enter the API key again to use it with the new provider or URL."

// sameServer dice si la clave guardada, si hay, puede usarse con lo que cargó la persona: otro
// proveedor u otra URL no recibe la clave del anterior, hay que cargarla de nuevo.
func sameServer(current Connection, in connectionInput) bool {
	return !current.SecretSet || (current.BaseURL == in.BaseURL && current.Provider == in.Provider)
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
	if msg := a.clean(&in, current.SecretSet); msg != "" {
		svc.Error(w, http.StatusBadRequest, svc.CodeInvalid, msg)
		return
	}
	secret := current.secret
	switch {
	case in.Secret != "":
		var err error
		if secret, err = a.seal(current.ID, in.Secret); err != nil {
			svc.Error(w, http.StatusInternalServerError, svc.CodeUnavailable, "Could not save the API key.")
			return
		}
	case !sameServer(current, in):
		svc.Error(w, http.StatusBadRequest, svc.CodeInvalid, keyAgain)
		return
	}
	c, err := scan(a.DB.QueryRow(r.Context(), `UPDATE ai_connections SET name = $3, provider = $4, model = $5, base_url = $6, secret = $7,
		max_tokens = $8, thinking = $9, effort = $10, updated_at = now()
		WHERE org_id = $1 AND id = $2 RETURNING `+columns,
		id.OrgID, current.ID, in.Name, in.Provider, in.Model, in.BaseURL, secret, in.MaxTokens, in.Thinking, in.Effort))
	if err != nil {
		svc.Error(w, http.StatusInternalServerError, svc.CodeUnavailable, "Could not save the AI connection.")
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
	if _, err := a.DB.Exec(r.Context(), `DELETE FROM ai_connections WHERE org_id = $1 AND id = $2`, id.OrgID, current.ID); err != nil {
		svc.Error(w, http.StatusInternalServerError, svc.CodeUnavailable, "Could not delete the AI connection.")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// key descifra la clave de la conexión, si tiene.
func (a *App) key(c Connection) (string, error) {
	if !c.SecretSet {
		return "", nil
	}
	secrets, err := a.Sealer.Open(c.ID, c.secret)
	if err != nil {
		slog.Error("ai: no se pudo descifrar la clave", "connection", c.ID)
		return "", &ProviderError{Message: "The connection's API key can't be read. Enter it again."}
	}
	return secrets["secret"], nil
}

// tokens es el máximo de la respuesta: el de la conexión si lo fijó; si no, el que pide quien llama,
// con un mínimo cuando el modelo puede pensar, para que no gaste todo pensando. Es un tope: no se
// cobra lo que no se usa. El máximo que fija la persona se respeta siempre, también en la prueba:
// puede ser el límite del modelo, y la prueba tiene que mostrar si anda.
func tokens(c Connection, requested int) int {
	if c.MaxTokens > 0 {
		return min(c.MaxTokens, MaxConnectionTokens)
	}
	if mayThink(c) {
		return max(requested, ThinkingMinTokens)
	}
	return requested
}

// mayThink dice si la conexión piensa antes de responder: porque lo pide, o porque el modelo
// piensa por defecto. Los que no piensan conservan el largo que pide quien llama.
func mayThink(c Connection) bool {
	switch c.Provider {
	case "anthropic":
		return c.Thinking == "adaptive" || c.Thinking == "enabled" || (c.Thinking == "" && thinksByDefault(c.Model))
	case "openai":
		// El esfuerzo solo se acepta en modelos que razonan; uno viejo guardado en otro no cuenta.
		return reasons(c.Model)
	case "deepseek":
		return strings.Contains(c.Model, "reasoner")
	case "lmstudio", "gemini", "groq", "openrouter", "opencode":
		// Tienen modelos que piensan y otros que no, y el pedido no dice cuál es: no se sabe.
		return true
	}
	return false
}

// run llama al proveedor de la conexión. El detalle del fallo queda en el registro, sin la clave ni el texto.
func (a *App) run(ctx context.Context, c Connection, in CompleteRequest) (Answer, error) {
	key, err := a.key(c)
	if err != nil {
		return Answer{}, err
	}
	return a.runWith(ctx, c, key, in)
}

func (a *App) runWith(ctx context.Context, c Connection, key string, in CompleteRequest) (Answer, error) {
	p, ok := FindProvider(c.Provider)
	if !ok {
		return Answer{}, &ProviderError{Message: "This connection's provider isn't available."}
	}
	in.MaxTokens = tokens(c, in.MaxTokens)
	start := time.Now()
	opts := Options{Thinking: c.Thinking, Effort: c.Effort}
	if c.Provider == "openai" && !reasons(c.Model) {
		// Una conexión guardada antes de esta regla puede tener esfuerzo en un modelo que no razona.
		opts.Effort = ""
	}
	text, err := Complete(ctx, a.Outbound, p, c.BaseURL, c.Model, key, opts, in)
	var pe *ProviderError
	if errors.As(err, &pe) {
		logProviderError(c, pe)
	} else if err == nil {
		logAnswer(c, start, "respuesta")
	}
	return text, err
}

func logProviderError(c Connection, pe *ProviderError) {
	slog.Warn("ai: el proveedor falló", "connection", c.ID, "provider", c.Provider, "status", pe.Status, "error", pe.Message)
}

func logAnswer(c Connection, start time.Time, what string) {
	slog.Info("ai: "+what, "connection", c.ID, "provider", c.Provider, "ms", time.Since(start).Milliseconds())
}

// test pide una respuesta corta para saber si la clave, el modelo y la URL andan. Gasta pocos tokens.
func (a *App) test(w http.ResponseWriter, r *http.Request, id svc.Identity) {
	if !requireOwner(w, id) {
		return
	}
	c, ok := a.find(w, r, id.OrgID)
	if !ok {
		return
	}
	key, err := a.key(c)
	if err != nil {
		svc.Upstream(w, err.Error())
		return
	}
	a.tryOut(w, r, c, key)
}

type testInput struct {
	// ID es la conexión que se está editando, para usar su clave guardada. Vacío al crear una.
	ID string `json:"id"`
	connectionInput
}

// testDraft prueba lo cargado en el formulario sin guardarlo, con los mismos controles que al guardar.
func (a *App) testDraft(w http.ResponseWriter, r *http.Request, id svc.Identity) {
	if !requireOwner(w, id) {
		return
	}
	var in testInput
	if !svc.Decode(w, r, &in) {
		return
	}
	var current Connection
	if in.ID != "" {
		r.SetPathValue("id", in.ID)
		var ok bool
		if current, ok = a.find(w, r, id.OrgID); !ok {
			return
		}
	}
	if msg := a.clean(&in.connectionInput, current.SecretSet); msg != "" {
		svc.Error(w, http.StatusBadRequest, svc.CodeInvalid, msg)
		return
	}
	key := in.Secret
	if key == "" {
		if !sameServer(current, in.connectionInput) {
			svc.Error(w, http.StatusBadRequest, svc.CodeInvalid, keyAgain)
			return
		}
		var err error
		if key, err = a.key(current); err != nil {
			svc.Upstream(w, err.Error())
			return
		}
	}
	a.tryOut(w, r, Connection{
		ID: in.ID, Provider: in.Provider, Model: in.Model, BaseURL: in.BaseURL,
		MaxTokens: in.MaxTokens, Thinking: in.Thinking, Effort: in.Effort,
	}, key)
}

func (a *App) tryOut(w http.ResponseWriter, r *http.Request, c Connection, key string) {
	ctx, cancel := context.WithTimeout(r.Context(), ProviderTimeout)
	defer cancel()
	text, err := a.runWith(ctx, c, key, CompleteRequest{
		System:    "You check that a connection works. Answer with one short sentence.",
		Messages:  []Message{{Role: "user", Content: "Reply with: Connection OK."}},
		MaxTokens: TestMaxTokens,
	})
	if err != nil {
		svc.Upstream(w, err.Error())
		return
	}
	svc.JSON(w, http.StatusOK, map[string]string{"reply": text.Text})
}

// internalList da los ids de las conexiones de una organización, para validar flujos.
func (a *App) internalList(w http.ResponseWriter, r *http.Request) {
	rows, err := a.DB.Query(r.Context(), `SELECT id FROM ai_connections WHERE org_id = $1`, r.PathValue("org"))
	if err != nil {
		svc.Error(w, http.StatusInternalServerError, svc.CodeUnavailable, "Could not list the AI connections.")
		return
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		svc.Error(w, http.StatusInternalServerError, svc.CodeUnavailable, "Could not list the AI connections.")
		return
	}
	svc.JSON(w, http.StatusOK, map[string]any{"ids": ids})
}

// complete es la respuesta que piden engine (nodo de IA) y flows (crear un flujo conversando).
// Responde 200 {text}, o el error del proveedor (svc.Upstream) con un mensaje para la interfaz.
func (a *App) complete(w http.ResponseWriter, r *http.Request) {
	c, ok := a.find(w, r, r.PathValue("org"))
	if !ok {
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, MaxRequestBodyLen)
	var in CompleteRequest
	if !svc.Decode(w, r, &in) {
		return
	}
	size := len(in.System)
	for _, m := range in.Messages {
		if m.Role != "user" && m.Role != "assistant" {
			svc.Error(w, http.StatusBadRequest, svc.CodeInvalid, "Each message is from the user or the assistant.")
			return
		}
		size += len(m.Content)
	}
	if len(in.Messages) == 0 || len(in.Messages) > MaxMessages || size > MaxPromptBytes {
		svc.Error(w, http.StatusBadRequest, svc.CodeInvalid, "The conversation for the AI is empty or too long.")
		return
	}
	if in.MaxTokens <= 0 {
		in.MaxTokens = DefaultMaxTokens
	}
	in.MaxTokens = min(in.MaxTokens, MaxTokens)
	timeout := ProviderTimeout
	if in.TimeoutSeconds > 0 {
		timeout = min(time.Duration(in.TimeoutSeconds)*time.Second, MaxProviderTimeout)
	}
	ctx, cancel := context.WithTimeout(r.Context(), timeout)
	defer cancel()
	answer, err := a.run(ctx, c, in)
	if err != nil {
		svc.Upstream(w, err.Error())
		return
	}
	svc.JSON(w, http.StatusOK, answer)
}

type modelsInput struct {
	// ID es la conexión que se está editando, para usar su clave guardada. Vacío al crear una.
	ID       string `json:"id"`
	Provider string `json:"provider"`
	BaseURL  string `json:"baseUrl"`
	Secret   string `json:"secret"`
}

// models lista los modelos que ofrece el proveedor con la URL y la clave del formulario. Si no se
// escribe una clave, usa la guardada en la conexión, solo si la URL es la misma: la clave no se
// manda a otro servidor.
func (a *App) models(w http.ResponseWriter, r *http.Request, id svc.Identity) {
	if !requireOwner(w, id) {
		return
	}
	var in modelsInput
	if !svc.Decode(w, r, &in) {
		return
	}
	p, ok := FindProvider(in.Provider)
	if !ok {
		svc.Error(w, http.StatusBadRequest, svc.CodeInvalid, "Choose a provider.")
		return
	}
	baseURL := strings.TrimRight(strings.TrimSpace(in.BaseURL), "/")
	if baseURL == "" {
		baseURL = p.DefaultURL
	}
	key := strings.TrimSpace(in.Secret)
	switch {
	case baseURL == "":
		svc.Error(w, http.StatusBadRequest, svc.CodeInvalid, "Enter the URL to see the models.")
		return
	case len(baseURL) > MaxURLLength:
		svc.Error(w, http.StatusBadRequest, svc.CodeInvalid, "The URL is too long.")
		return
	case len(key) > MaxSecretLength || strings.ContainsAny(key, "\r\n"):
		svc.Error(w, http.StatusBadRequest, svc.CodeInvalid, "The API key isn't valid.")
		return
	}
	if msg := a.Outbound.CheckURL(baseURL); msg != "" {
		svc.Error(w, http.StatusBadRequest, svc.CodeInvalid, msg)
		return
	}
	if key == "" && in.ID != "" {
		r.SetPathValue("id", in.ID)
		c, ok := a.find(w, r, id.OrgID)
		if !ok {
			return
		}
		if c.BaseURL == baseURL && c.Provider == in.Provider {
			var err error
			if key, err = a.key(c); err != nil {
				svc.Upstream(w, err.Error())
				return
			}
		}
	}
	if key == "" && p.KeyRequired {
		svc.Error(w, http.StatusBadRequest, svc.CodeInvalid, "Enter the API key to see the models.")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), ModelsTimeout)
	defer cancel()
	list, err := ListModels(ctx, a.Outbound, p, baseURL, key)
	if err != nil {
		slog.Warn("ai: no se pudieron listar los modelos", "provider", p.ID, "error", err.Error())
		svc.Upstream(w, err.Error())
		return
	}
	svc.JSON(w, http.StatusOK, map[string]any{"models": list})
}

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
	"strings"
	"time"

	"github.com/Mont-AR/botear/pkg/svc"
)

// openAPIPaths son las rutas donde suelen publicar el documento los frameworks más comunes
// (FastAPI, Swagger, Springdoc, NestJS, ASP.NET).
var openAPIPaths = []string{
	"/openapi.json",
	"/swagger.json",
	"/v3/api-docs",
	"/swagger/v1/swagger.json",
	"/api-docs",
	"/api-docs.json",
	"/docs/openapi.json",
	"/api/openapi.json",
	"/api/swagger.json",
}

// Tiempo para cada dirección y para toda la búsqueda.
const (
	openAPIAttemptTimeout = 6 * time.Second
	openAPISearchTimeout  = 25 * time.Second
)

// looksLikeDocumentPath dice si la URL ya apunta a un archivo, como .../openapi.json.
func looksLikeDocumentPath(path string) bool {
	last := strings.ToLower(path[strings.LastIndex(path, "/")+1:])
	return strings.HasSuffix(last, ".json") || strings.HasSuffix(last, ".yaml") || strings.HasSuffix(last, ".yml")
}

// OpenAPICandidates arma las direcciones donde buscar el documento a partir de una URL:
// la URL misma y, si no apunta a un archivo, las rutas habituales bajo ella y en la raíz del servidor.
func OpenAPICandidates(raw string) []string {
	u, err := url.Parse(strings.TrimRight(raw, "/"))
	if err != nil {
		return nil
	}
	start := u.String()
	if looksLikeDocumentPath(u.Path) {
		return []string{start}
	}
	out := []string{start}
	seen := map[string]bool{start: true}
	add := func(s string) {
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	for _, p := range openAPIPaths {
		add(start + p)
	}
	if u.Path != "" {
		origin := u.Scheme + "://" + u.Host
		for _, p := range openAPIPaths {
			add(origin + p)
		}
	}
	return out
}

// isOpenAPI dice si el cuerpo es un documento OpenAPI o Swagger en JSON.
func isOpenAPI(body []byte) bool {
	var doc struct {
		OpenAPI any             `json:"openapi"`
		Swagger any             `json:"swagger"`
		Paths   json.RawMessage `json:"paths"`
	}
	if json.Unmarshal(body, &doc) != nil {
		return false
	}
	return (doc.OpenAPI != nil || doc.Swagger != nil) && bytes.HasPrefix(bytes.TrimSpace(doc.Paths), []byte("{"))
}

// isYAMLOpenAPI reconoce un documento en YAML, que todavía no se lee.
func isYAMLOpenAPI(body []byte) bool {
	for _, line := range strings.Split(string(body), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") || line == "---" {
			continue
		}
		return strings.HasPrefix(line, "openapi:") || strings.HasPrefix(line, "swagger:")
	}
	return false
}

// findOpenAPI busca el documento OpenAPI de una conexión. Con url vacía usa la URL base.
// Devuelve el documento tal cual, para que el frontend detecte los endpoints con las mismas reglas
// que cuando se pega a mano.
func (a *App) findOpenAPI(w http.ResponseWriter, r *http.Request, id svc.Identity) {
	if !requireOwner(w, id) {
		return
	}
	c, ok := a.find(w, r, id.OrgID)
	if !ok {
		return
	}
	var in struct {
		URL string `json:"url"`
	}
	if !svc.Decode(w, r, &in) {
		return
	}
	start := strings.TrimRight(strings.TrimSpace(in.URL), "/")
	if start == "" {
		start = c.BaseURL
	}
	if len(start) > MaxURLLength {
		svc.Error(w, http.StatusBadRequest, svc.CodeInvalid, "The URL is too long.")
		return
	}
	if msg := a.Outbound.CheckURL(start); msg != "" {
		svc.Error(w, http.StatusBadRequest, svc.CodeInvalid, msg)
		return
	}
	base, _ := url.Parse(c.BaseURL)

	// La clave de la conexión solo viaja a su propio servidor.
	var secret string
	if c.AuthHeader != "" && c.SecretSet {
		if secrets, err := a.Sealer.Open(c.ID, c.secret); err == nil {
			secret = secrets["secret"]
		}
	}

	ctx, cancel := context.WithTimeout(r.Context(), openAPISearchTimeout)
	defer cancel()
	candidates := OpenAPICandidates(start)
	var yamlAt string
	answered := false
	for _, candidate := range candidates {
		if ctx.Err() != nil {
			break
		}
		target, err := url.Parse(candidate)
		if err != nil {
			continue
		}
		req, err := http.NewRequest(http.MethodGet, candidate, nil)
		if err != nil {
			continue
		}
		req.Header.Set("Accept", "application/json, application/yaml;q=0.5, */*;q=0.1")
		req.Header.Set("User-Agent", "Botear")
		if secret != "" && base != nil && strings.EqualFold(target.Host, base.Host) && target.Scheme == base.Scheme {
			req.Header.Set(c.AuthHeader, secret)
		}
		attempt, done := context.WithTimeout(ctx, openAPIAttemptTimeout)
		status, body, err := a.Outbound.Do(attempt, req)
		done()
		if errors.Is(err, svc.ErrBlockedAddress) {
			svc.Error(w, http.StatusBadRequest, svc.CodeInvalid, "This address isn't allowed.")
			return
		}
		if err != nil {
			var urlErr *url.Error
			if errors.As(err, &urlErr) {
				err = urlErr.Err
			}
			slog.Info("integrations: openapi sin respuesta", "connection", c.ID, "error", err)
			continue
		}
		answered = true
		if status < 200 || status > 299 {
			continue
		}
		if isOpenAPI(body) {
			slog.Info("integrations: openapi encontrado", "connection", c.ID, "tries", len(candidates))
			svc.JSON(w, http.StatusOK, map[string]any{"url": candidate, "document": string(body)})
			return
		}
		if yamlAt == "" && isYAMLOpenAPI(body) {
			yamlAt = candidate
		}
	}
	switch {
	case yamlAt != "":
		svc.Error(w, http.StatusUnprocessableEntity, svc.CodeInvalid,
			fmt.Sprintf("Found an OpenAPI document at %s, but it's in YAML. Botear reads JSON for now: paste it converted to JSON.", yamlAt))
	case !answered:
		svc.Error(w, http.StatusBadGateway, "upstream", fmt.Sprintf("Couldn't reach %s. Check the URL, or paste the document.", start))
	default:
		svc.Error(w, http.StatusNotFound, svc.CodeNotFound,
			fmt.Sprintf("No OpenAPI document found at %s (tried %d addresses). Enter the document's URL, or paste the document.", start, len(candidates)))
	}
}

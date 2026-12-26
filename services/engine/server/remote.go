package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"time"

	"github.com/Mont-AR/botear/services/engine/flow"
)

// Remote son los servicios que el motor usa en modo live. El motor no guarda nada:
// solo reenvía el pedido con el token interno y la organización que le pasó quien llama.
type Remote struct {
	IntegrationsURL string
	AIURL           string
	InternalToken   string
	HTTP            *http.Client
}

const (
	// APITimeout es lo que se espera a una llamada a una API.
	APITimeout = 15 * time.Second
	// AITimeout es lo que se espera al servicio ai, que a su vez espera al proveedor hasta 45 segundos.
	AITimeout = 55 * time.Second
)

var defaultClient = &http.Client{}

// client no tiene tiempo máximo propio: cada llamada lo pone con su contexto.
func (r *Remote) client() *http.Client {
	if r.HTTP != nil {
		return r.HTTP
	}
	return defaultClient
}

func (r *Remote) post(ctx context.Context, path string, body, out any) error {
	raw, err := json.Marshal(body)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, path, bytes.NewReader(raw))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Botear-Internal-Token", r.InternalToken)
	res, err := r.client().Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	data, err := io.ReadAll(io.LimitReader(res.Body, 2<<20))
	if err != nil {
		return err
	}
	if res.StatusCode != http.StatusOK {
		var e struct {
			Error struct{ Message string } `json:"error"`
		}
		_ = json.Unmarshal(data, &e)
		if e.Error.Message == "" {
			e.Error.Message = fmt.Sprintf("status %d", res.StatusCode)
		}
		return errors.New(e.Error.Message)
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	return dec.Decode(out)
}

// liveCaller hace las llamadas de los pasos de API a través del servicio integrations.
type liveCaller struct {
	remote *Remote
	orgID  string
}

func (c liveCaller) Call(ctx context.Context, req flow.APIRequest) (any, string, error) {
	ctx, cancel := context.WithTimeout(ctx, APITimeout)
	defer cancel()
	var out struct {
		Status   int `json:"status"`
		Response any `json:"response"`
	}
	path := c.remote.IntegrationsURL + "/internal/orgs/" + url.PathEscape(c.orgID) + "/api-connections/" + url.PathEscape(req.ConnectionID) + "/call"
	err := c.remote.post(ctx, path, map[string]string{"method": req.Method, "path": req.Path, "body": req.Body}, &out)
	if err != nil {
		return nil, "failed: " + err.Error(), err
	}
	return out.Response, fmt.Sprintf("status %d", out.Status), nil
}

// liveAssistant responde los pasos de IA con el modelo de la conexión, a través del servicio ai.
type liveAssistant struct {
	remote *Remote
	orgID  string
}

func (a liveAssistant) Complete(ctx context.Context, req flow.AIRequest) (string, string, error) {
	ctx, cancel := context.WithTimeout(ctx, AITimeout)
	defer cancel()
	var out struct {
		Text string `json:"text"`
		Cut  bool   `json:"cut"`
	}
	path := a.remote.AIURL + "/internal/orgs/" + url.PathEscape(a.orgID) + "/ai-connections/" + url.PathEscape(req.ConnectionID) + "/complete"
	body := map[string]any{"system": req.System, "messages": req.Messages, "maxTokens": req.MaxTokens}
	if err := a.remote.post(ctx, path, body, &out); err != nil {
		return "", "failed: " + err.Error(), err
	}
	if out.Cut {
		// La respuesta se usa igual; la traza le muestra al dueño por qué quedó a medias.
		return out.Text, "answered, cut at the max tokens", nil
	}
	return out.Text, "answered", nil
}

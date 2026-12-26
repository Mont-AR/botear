// Package whatsapp habla con la Cloud API de WhatsApp (Graph API de Meta) y traduce sus webhooks.
package whatsapp

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// DefaultBaseURL es la dirección de la Graph API, con la versión.
const DefaultBaseURL = "https://graph.facebook.com/v27.0"

// maxPages es lo más que se recorre de una lista de Meta.
const maxPages = 10

// Client llama a la Graph API. Las credenciales viajan en cada llamada: el cliente no las guarda.
type Client struct {
	BaseURL string
	HTTP    *http.Client
}

// Credentials son las de una app de Meta.
type Credentials struct {
	AccessToken string
	AppSecret   string
}

// NewClient arma un cliente con tiempo límite.
func NewClient(baseURL string) *Client {
	if baseURL == "" {
		baseURL = DefaultBaseURL
	}
	return &Client{BaseURL: strings.TrimRight(baseURL, "/"), HTTP: &http.Client{Timeout: 10 * time.Second}}
}

// APIError es un rechazo de Meta o una falla de red. Nunca incluye las credenciales.
type APIError struct {
	Code        int
	Description string
	Retryable   bool
}

func (e *APIError) Error() string { return e.Description }

// known son los errores que se explican mejor que el mensaje de Meta.
var known = map[int]string{
	10:     "The access token doesn't have the WhatsApp permissions it needs.",
	190:    "Meta rejected the access token. It may be wrong or expired.",
	200:    "The access token doesn't have the WhatsApp permissions it needs.",
	131005: "The access token doesn't have the WhatsApp permissions it needs.",
	131030: "This is a test number, and the contact isn't in its list of allowed recipients. Add them in WhatsApp > API Setup.",
	131047: "More than 24 hours have passed since the contact's last message, so WhatsApp only accepts a template.",
	133010: "This phone number isn't registered on the WhatsApp Business Platform.",
}

// retryable son los límites y fallas pasajeras que informa Meta.
var retryable = map[int]bool{1: true, 2: true, 4: true, 80007: true, 130429: true, 131000: true, 131016: true, 131056: true}

func apiError(status int, raw []byte, cred Credentials) *APIError {
	var out struct {
		Error struct {
			Code        int    `json:"code"`
			Message     string `json:"message"`
			UserMessage string `json:"error_user_msg"`
			Data        struct {
				Details string `json:"details"`
			} `json:"error_data"`
		} `json:"error"`
	}
	_ = json.Unmarshal(raw, &out)
	e := out.Error
	desc := known[e.Code]
	switch {
	case desc != "":
	case strings.Contains(e.Message, "appsecret_proof"):
		desc = "The app secret doesn't belong to the same app as the access token."
	default:
		for _, text := range []string{e.UserMessage, e.Data.Details, e.Message} {
			if text != "" {
				desc = text
				break
			}
		}
	}
	if desc == "" {
		desc = "Meta rejected the request (" + strconv.Itoa(status) + ")."
	}
	// Meta repite el token en algunos errores ("Malformed access token …").
	for _, secret := range []string{cred.AccessToken, cred.AppSecret} {
		if secret != "" {
			desc = strings.ReplaceAll(desc, secret, "…")
		}
	}
	return &APIError{Code: e.Code, Description: desc, Retryable: retryable[e.Code] || status == http.StatusTooManyRequests || status >= 500}
}

// repeatable dice si se puede repetir un pedido que falló por la red. Un POST, solo si no se llegó a
// conectar: si no, Meta pudo recibirlo y el contacto vería el mensaje dos veces.
func repeatable(method string, err error) bool {
	var op *net.OpError
	return method == http.MethodGet || errors.As(err, &op) && op.Op == "dial"
}

func (c *Client) call(ctx context.Context, cred Credentials, method, path string, query url.Values, payload, result any) error {
	if query == nil {
		query = url.Values{}
	}
	// Con la prueba del secreto, Meta rechaza un secreto de otra app: se ve al probar la conexión y no
	// recién cuando los webhooks no pasan la firma.
	mac := hmac.New(sha256.New, []byte(cred.AppSecret))
	mac.Write([]byte(cred.AccessToken))
	query.Set("appsecret_proof", hex.EncodeToString(mac.Sum(nil)))

	var body io.Reader
	if payload != nil {
		raw, err := json.Marshal(payload)
		if err != nil {
			return err
		}
		body = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.BaseURL+path+"?"+query.Encode(), body)
	if err != nil {
		return &APIError{Description: "The connection details aren't valid."}
	}
	req.Header.Set("Authorization", "Bearer "+cred.AccessToken)
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := c.HTTP.Do(req)
	if err != nil {
		// El error de red trae la URL: se reemplaza por uno genérico.
		return &APIError{Description: "Could not reach Meta.", Retryable: repeatable(method, err)}
	}
	defer res.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if err != nil {
		return &APIError{Description: "Could not read Meta's response.", Retryable: repeatable(method, err)}
	}
	if res.StatusCode < 200 || res.StatusCode > 299 {
		return apiError(res.StatusCode, raw, cred)
	}
	if result != nil && json.Unmarshal(raw, result) != nil {
		return &APIError{Description: "Meta sent an unexpected response."}
	}
	return nil
}

// Phone es un número de WhatsApp Business.
type Phone struct {
	ID           string `json:"id"`
	Display      string `json:"display_phone_number"`
	VerifiedName string `json:"verified_name"`
}

// GetPhone prueba las credenciales y lee el número.
func (c *Client) GetPhone(ctx context.Context, cred Credentials, phoneID string) (Phone, error) {
	var p Phone
	err := c.call(ctx, cred, http.MethodGet, "/"+phoneID, url.Values{"fields": {"id,display_phone_number,verified_name"}}, nil, &p)
	return p, err
}

// OwnsPhone dice si el número es de esa cuenta de WhatsApp Business.
func (c *Client) OwnsPhone(ctx context.Context, cred Credentials, wabaID, phoneID string) (bool, error) {
	after := ""
	for range maxPages {
		var out struct {
			Data   []Phone `json:"data"`
			Paging struct {
				Next    string `json:"next"`
				Cursors struct {
					After string `json:"after"`
				} `json:"cursors"`
			} `json:"paging"`
		}
		q := url.Values{"fields": {"id"}, "limit": {"100"}}
		if after != "" {
			q.Set("after", after)
		}
		if err := c.call(ctx, cred, http.MethodGet, "/"+wabaID+"/phone_numbers", q, nil, &out); err != nil {
			return false, err
		}
		for _, p := range out.Data {
			if p.ID == phoneID {
				return true, nil
			}
		}
		after = out.Paging.Cursors.After
		if out.Paging.Next == "" || after == "" {
			break
		}
	}
	return false, nil
}

// Subscribe suscribe la app a la cuenta, solo si no lo está: repetirlo borraría la URL alternativa
// que la cuenta pueda tener para otro sistema.
func (c *Client) Subscribe(ctx context.Context, cred Credentials, wabaID string) error {
	var app struct {
		ID string `json:"id"`
	}
	if err := c.call(ctx, cred, http.MethodGet, "/app", url.Values{"fields": {"id"}}, nil, &app); err != nil {
		return err
	}
	var out struct {
		Data []struct {
			App struct {
				ID string `json:"id"`
			} `json:"whatsapp_business_api_data"`
		} `json:"data"`
	}
	if err := c.call(ctx, cred, http.MethodGet, "/"+wabaID+"/subscribed_apps", nil, nil, &out); err != nil {
		return err
	}
	for _, s := range out.Data {
		if s.App.ID == app.ID {
			return nil
		}
	}
	return c.call(ctx, cred, http.MethodPost, "/"+wabaID+"/subscribed_apps", nil, nil, nil)
}

// SetWebhook manda los mensajes de este número a la URL, sin cambiar la de la app ni la de otros
// números. Meta verifica la URL antes de contestar.
func (c *Client) SetWebhook(ctx context.Context, cred Credentials, phoneID, callback, verifyToken string) error {
	return c.call(ctx, cred, http.MethodPost, "/"+phoneID, nil, map[string]any{
		"webhook_configuration": map[string]string{"override_callback_uri": callback, "verify_token": verifyToken},
	}, nil)
}

// Send envía un mensaje y devuelve su id. to es el user_id de Meta o un teléfono.
func (c *Client) Send(ctx context.Context, cred Credentials, phoneID, to string, message map[string]any) (string, error) {
	payload := map[string]any{"messaging_product": "whatsapp", "recipient_type": "individual"}
	if strings.Trim(to, "0123456789") == "" {
		payload["to"] = to
	} else {
		payload["recipient"] = to
	}
	for k, v := range message {
		payload[k] = v
	}
	var out struct {
		Messages []struct {
			ID string `json:"id"`
		} `json:"messages"`
	}
	if err := c.call(ctx, cred, http.MethodPost, "/"+phoneID+"/messages", nil, payload, &out); err != nil {
		return "", err
	}
	if len(out.Messages) == 0 {
		return "", &APIError{Description: "Meta sent an unexpected response."}
	}
	return out.Messages[0].ID, nil
}

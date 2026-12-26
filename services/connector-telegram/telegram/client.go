// Package telegram habla con la Bot API de Telegram y traduce sus webhooks.
package telegram

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strconv"
	"time"
)

// DefaultBaseURL es la dirección de la Bot API.
const DefaultBaseURL = "https://api.telegram.org"

// Client llama a la Bot API. El token viaja en cada llamada: el cliente no lo guarda.
type Client struct {
	BaseURL string
	HTTP    *http.Client
}

// NewClient arma un cliente con tiempo límite.
func NewClient(baseURL string) *Client {
	if baseURL == "" {
		baseURL = DefaultBaseURL
	}
	return &Client{BaseURL: baseURL, HTTP: &http.Client{Timeout: 10 * time.Second}}
}

// APIError es un rechazo de Telegram o una falla de red. Nunca incluye el token.
type APIError struct {
	Status      int
	Description string
	Retryable   bool
}

func (e *APIError) Error() string { return e.Description }

type apiResponse struct {
	OK          bool            `json:"ok"`
	Result      json.RawMessage `json:"result"`
	Description string          `json:"description"`
	ErrorCode   int             `json:"error_code"`
}

// maxAnswerBytes alcanza para 100 mensajes de 4096 caracteres con todo el texto escapado.
const maxAnswerBytes = 8 << 20

var errTooLarge = &APIError{Description: "Telegram sent a response that is too large."}

// repeatable dice si se puede repetir un pedido que falló por la red. Un envío, solo si no se llegó a
// conectar: si no, Telegram pudo recibirlo y el contacto lo vería dos veces.
func repeatable(method string, err error) bool {
	var op *net.OpError
	return method != "sendMessage" || errors.As(err, &op) && op.Op == "dial"
}

func (c *Client) call(ctx context.Context, token, method string, payload any, result any) error {
	body, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.BaseURL+"/bot"+token+"/"+method, bytes.NewReader(body))
	if err != nil {
		// El error de armar el pedido incluye la URL, que tiene el token.
		return &APIError{Description: "Invalid bot token format."}
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := c.HTTP.Do(req)
	if err != nil {
		// El error de red también incluye la URL: se reemplaza por uno genérico.
		return &APIError{Description: "Could not reach Telegram.", Retryable: repeatable(method, err)}
	}
	defer res.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(res.Body, maxAnswerBytes+1))
	if err != nil {
		return &APIError{Status: res.StatusCode, Description: "Could not read Telegram's response.", Retryable: repeatable(method, err)}
	}
	if len(raw) > maxAnswerBytes {
		return errTooLarge
	}
	var out apiResponse
	if err := json.Unmarshal(raw, &out); err != nil {
		return &APIError{Status: res.StatusCode, Description: "Telegram sent an unexpected response.", Retryable: res.StatusCode >= 500}
	}
	if !out.OK {
		status := out.ErrorCode
		if status == 0 {
			status = res.StatusCode
		}
		desc := out.Description
		if desc == "" {
			desc = "Telegram rejected the request (" + strconv.Itoa(status) + ")."
		}
		return &APIError{Status: status, Description: desc, Retryable: status == http.StatusTooManyRequests || status >= 500}
	}
	if result != nil {
		if err := json.Unmarshal(out.Result, result); err != nil {
			return &APIError{Status: res.StatusCode, Description: "Telegram sent an unexpected response."}
		}
	}
	return nil
}

// Bot es lo que devuelve getMe.
type Bot struct {
	ID        int64  `json:"id"`
	FirstName string `json:"first_name"`
	Username  string `json:"username"`
}

// GetMe prueba el token y devuelve los datos del bot.
func (c *Client) GetMe(ctx context.Context, token string) (Bot, error) {
	var bot Bot
	err := c.call(ctx, token, "getMe", map[string]any{}, &bot)
	return bot, err
}

// SetWebhook registra la URL a la que Telegram envía los mensajes, con el secreto que los firma.
func (c *Client) SetWebhook(ctx context.Context, token, url, secret string) error {
	return c.call(ctx, token, "setWebhook", map[string]any{
		"url":             url,
		"secret_token":    secret,
		"allowed_updates": []string{"message"},
	}, nil)
}

// DeleteWebhook quita el webhook para poder leer los mensajes con GetUpdates.
func (c *Client) DeleteWebhook(ctx context.Context, token string) error {
	return c.call(ctx, token, "deleteWebhook", map[string]any{}, nil)
}

// GetUpdates lee los mensajes pendientes desde offset. Sirve cuando Botear no tiene una URL pública.
func (c *Client) GetUpdates(ctx context.Context, token string, offset int64) ([]json.RawMessage, error) {
	for limit := 100; ; limit /= 2 {
		var updates []json.RawMessage
		err := c.call(ctx, token, "getUpdates", map[string]any{
			"offset":          offset,
			"timeout":         0,
			"limit":           limit,
			"allowed_updates": []string{"message"},
		}, &updates)
		// De a menos, para que un lote enorme no frene al bot.
		if err == errTooLarge && limit > 1 {
			continue
		}
		return updates, err
	}
}

type keyboardButton struct {
	Text string `json:"text"`
}

// SendMessage envía un texto. Si hay opciones, las muestra como botones; si no, quita los anteriores.
func (c *Client) SendMessage(ctx context.Context, token, chatID, text string, options []string) (int64, error) {
	payload := map[string]any{"chat_id": chatID, "text": text}
	if len(options) > 0 {
		rows := make([][]keyboardButton, len(options))
		for i, o := range options {
			rows[i] = []keyboardButton{{Text: o}}
		}
		payload["reply_markup"] = map[string]any{"keyboard": rows, "resize_keyboard": true, "one_time_keyboard": true}
	} else {
		payload["reply_markup"] = map[string]any{"remove_keyboard": true}
	}
	var msg struct {
		MessageID int64 `json:"message_id"`
	}
	if err := c.call(ctx, token, "sendMessage", payload, &msg); err != nil {
		return 0, err
	}
	return msg.MessageID, nil
}

// ExternalID arma el id único de un mensaje dentro de un bot.
func ExternalID(chatID, messageID int64) string { return fmt.Sprintf("%d:%d", chatID, messageID) }

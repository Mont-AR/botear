package svc

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"time"
)

// Client llama a otro servicio de Botear con el token interno.
type Client struct {
	BaseURL string
	Token   string
	HTTP    *http.Client
	// Bearer manda el token como "Authorization: Bearer", como piden los conectores de canales.
	Bearer bool
}

// NewClient arma un cliente con tiempo límite.
func NewClient(baseURL, token string) *Client {
	return &Client{BaseURL: baseURL, Token: token, HTTP: &http.Client{Timeout: 15 * time.Second}}
}

// CallError es una respuesta de error de otro servicio.
type CallError struct {
	Status  int
	Code    string
	Message string
	// Retryable: el conector avisa que la falla es pasajera, o el servicio no contestó.
	Retryable bool
	// NotSent: no se pudo ni conectar, así que el servicio no recibió el pedido.
	NotSent bool
}

func (e *CallError) Error() string {
	return fmt.Sprintf("%d %s: %s", e.Status, e.Code, e.Message)
}

// MaxAnswerBytes es lo más largo que lee Do de una respuesta que hay que decodificar.
const MaxAnswerBytes = 4 << 20

// HeaderClientIP lleva la IP de quien pidió, para los límites de users. Lo pone el gateway, que
// borra cualquier X-Botear-* que llegue de afuera.
const HeaderClientIP = "X-Botear-Client-IP"

type clientIPKey struct{}

// WithClientIP hace que Do pase la IP de quien pidió en HeaderClientIP.
func WithClientIP(ctx context.Context, ip string) context.Context {
	return context.WithValue(ctx, clientIPKey{}, ip)
}

// RawJSON es un cuerpo que ya es JSON: Do lo manda tal cual, sin volver a codificarlo.
type RawJSON []byte

// Do hace un pedido JSON. Si id no es nil, pasa la identidad. out puede ser nil.
func (c *Client) Do(ctx context.Context, method, path string, id *Identity, body, out any) error {
	var reader io.Reader
	if raw, ok := body.(RawJSON); ok {
		reader = bytes.NewReader(raw)
	} else if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return err
		}
		reader = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.BaseURL+path, reader)
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	if c.Bearer {
		if c.Token != "" {
			req.Header.Set("Authorization", "Bearer "+c.Token)
		}
	} else {
		req.Header.Set(HeaderInternalToken, c.Token)
	}
	if id != nil {
		SetIdentity(req.Header, *id)
	}
	if ip, ok := ctx.Value(clientIPKey{}).(string); ok && ip != "" {
		req.Header.Set(HeaderClientIP, ip)
	}
	res, err := c.HTTP.Do(req)
	if err != nil {
		var op *net.OpError
		return &CallError{Status: http.StatusBadGateway, Code: CodeUnavailable, Message: "A Botear service is not available.", Retryable: true,
			NotSent: errors.As(err, &op) && op.Op == "dial"}
	}
	defer res.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(res.Body, MaxAnswerBytes+1))
	if err != nil {
		return err
	}
	if res.StatusCode >= 300 {
		var e struct {
			Error struct {
				Code      string `json:"code"`
				Message   string `json:"message"`
				Retryable bool   `json:"retryable"`
			} `json:"error"`
		}
		_ = json.Unmarshal(raw, &e)
		if e.Error.Code == "" && len(raw) > MaxAnswerBytes && res.StatusCode < 500 {
			return &CallError{Status: res.StatusCode, Code: CodeInvalid, Message: "The answer was too large to read."}
		}
		return &CallError{Status: res.StatusCode, Code: e.Error.Code, Message: e.Error.Message, Retryable: e.Error.Retryable}
	}
	if out != nil && len(raw) > MaxAnswerBytes {
		// Cortada no se puede decodificar: mejor decirlo que dar un error confuso.
		return &CallError{Status: http.StatusRequestEntityTooLarge, Code: CodeInvalid, Message: "The answer was too large. Ask for less data at a time."}
	}
	if out != nil && len(raw) > 0 {
		return json.Unmarshal(raw, out)
	}
	return nil
}

// Pass reenvía al cliente el error de otro servicio, o uno genérico.
func Pass(w http.ResponseWriter, err error) {
	if e, ok := err.(*CallError); ok && e.Code != "" {
		status := e.Status
		if status >= 500 {
			status = http.StatusBadGateway
		}
		Error(w, status, e.Code, e.Message)
		return
	}
	Error(w, http.StatusBadGateway, CodeUnavailable, "A Botear service is not available.")
}

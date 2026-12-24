// Package connector cumple el contrato de canales v1 (contracts/channel/v1.md) para Telegram.
package connector

import (
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"github.com/Mont-AR/botear/services/connector-telegram/telegram"
)

// Version es la versión del conector.
const Version = "0.1.0"

// maxBodyBytes deja lugar a un webhook de 3 MB en base64.
const maxBodyBytes = 5 << 20

// Telegram exige que el secreto del webhook tenga de 1 a 256 caracteres de este conjunto.
var secretPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{1,256}$`)

type field struct {
	Key       string `json:"key"`
	Label     string `json:"label"`
	Help      string `json:"help,omitempty"`
	Secret    bool   `json:"secret,omitempty"`
	Required  bool   `json:"required,omitempty"`
	Generated bool   `json:"generated,omitempty"`
}

type manifest struct {
	ContractVersion int            `json:"contractVersion"`
	ID              string         `json:"id"`
	Name            string         `json:"name"`
	Version         string         `json:"version"`
	Config          []field        `json:"config"`
	Capabilities    map[string]any `json:"capabilities"`
}

var telegramManifest = manifest{
	ContractVersion: 1,
	ID:              "telegram",
	Name:            "Telegram",
	Version:         Version,
	Config: []field{
		{Key: "botToken", Label: "Bot token", Help: "Create a bot with @BotFather and paste the token it gives you.", Secret: true, Required: true},
		{Key: "webhookSecret", Label: "Webhook secret", Help: "Botear generates it to check that messages come from Telegram.", Secret: true, Required: true, Generated: true},
	},
	Capabilities: map[string]any{
		"replyWindowSeconds": nil,
		"templates":          false,
		"quickReplies":       true,
		"maxTextLength":      4096,
		"polling":            true,
	},
}

type config map[string]string

type connectRequest struct {
	Config     config `json:"config"`
	WebhookURL string `json:"webhookUrl"`
}

type pollRequest struct {
	Config config `json:"config"`
	Cursor string `json:"cursor"`
}

type inboundRequest struct {
	Config  config `json:"config"`
	Request struct {
		Method  string            `json:"method"`
		Headers map[string]string `json:"headers"`
		Body    string            `json:"body"`
	} `json:"request"`
}

type sendRequest struct {
	Config  config `json:"config"`
	To      string `json:"to"`
	Message struct {
		Text    string   `json:"text"`
		Options []string `json:"options"`
	} `json:"message"`
}

// New arma el manejador HTTP. Si token no está vacío, se exige en todos los endpoints salvo /healthz.
func New(client *telegram.Client, token string) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})
	protected := http.NewServeMux()
	protected.HandleFunc("GET /v1/manifest", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, telegramManifest)
	})
	protected.HandleFunc("POST /v1/connect", func(w http.ResponseWriter, r *http.Request) {
		var req connectRequest
		if !decode(w, r, &req) {
			return
		}
		botToken, secret := req.Config["botToken"], req.Config["webhookSecret"]
		if botToken == "" || !secretPattern.MatchString(secret) {
			writeError(w, http.StatusBadRequest, "invalid_request", "botToken and a webhookSecret of letters, numbers, _ or - are required.", false)
			return
		}
		if req.WebhookURL != "" {
			if u, err := url.Parse(req.WebhookURL); err != nil || u.Scheme != "https" || u.Host == "" {
				writeError(w, http.StatusBadRequest, "invalid_request", "webhookUrl must be an https URL.", false)
				return
			}
		}
		bot, err := client.GetMe(r.Context(), botToken)
		if err != nil {
			serviceError(w, err)
			return
		}
		mode := "webhook"
		if req.WebhookURL == "" {
			mode = "polling"
			err = client.DeleteWebhook(r.Context(), botToken)
		} else {
			err = client.SetWebhook(r.Context(), botToken, req.WebhookURL, secret)
		}
		if err != nil {
			serviceError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]string{"address": "@" + bot.Username, "displayName": bot.FirstName, "mode": mode})
	})
	protected.HandleFunc("POST /v1/inbound", func(w http.ResponseWriter, r *http.Request) {
		var req inboundRequest
		if !decode(w, r, &req) {
			return
		}
		secret := req.Config["webhookSecret"]
		got := header(req.Request.Headers, "X-Telegram-Bot-Api-Secret-Token")
		if secret == "" || subtle.ConstantTimeCompare([]byte(secret), []byte(got)) != 1 {
			writeError(w, http.StatusUnauthorized, "invalid_signature", "The webhook secret does not match.", false)
			return
		}
		body, err := base64.StdEncoding.DecodeString(req.Request.Body)
		if err != nil {
			writeError(w, http.StatusBadRequest, "invalid_request", "request.body must be base64.", false)
			return
		}
		events, err := telegram.ParseUpdate(body)
		if err != nil {
			writeError(w, http.StatusBadRequest, "invalid_request", "The webhook body is not a Telegram update.", false)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"events": events})
	})
	protected.HandleFunc("POST /v1/poll", func(w http.ResponseWriter, r *http.Request) {
		var req pollRequest
		if !decode(w, r, &req) {
			return
		}
		botToken := req.Config["botToken"]
		if botToken == "" {
			writeError(w, http.StatusBadRequest, "invalid_request", "botToken is required.", false)
			return
		}
		var offset int64
		if req.Cursor != "" {
			n, err := strconv.ParseInt(req.Cursor, 10, 64)
			if err != nil {
				writeError(w, http.StatusBadRequest, "invalid_request", "cursor is not valid.", false)
				return
			}
			offset = n
		}
		updates, err := client.GetUpdates(r.Context(), botToken, offset)
		if err != nil {
			serviceError(w, err)
			return
		}
		events := []telegram.Event{}
		next := offset
		for _, raw := range updates {
			id, err := telegram.UpdateID(raw)
			if err != nil {
				continue
			}
			next = max(next, id+1)
			parsed, err := telegram.ParseUpdate(raw)
			if err == nil {
				events = append(events, parsed...)
			}
		}
		cursor := req.Cursor
		if next > 0 {
			cursor = strconv.FormatInt(next, 10)
		}
		writeJSON(w, http.StatusOK, map[string]any{"events": events, "cursor": cursor})
	})
	protected.HandleFunc("POST /v1/send", func(w http.ResponseWriter, r *http.Request) {
		var req sendRequest
		if !decode(w, r, &req) {
			return
		}
		botToken := req.Config["botToken"]
		if botToken == "" || req.To == "" || strings.TrimSpace(req.Message.Text) == "" {
			writeError(w, http.StatusBadRequest, "invalid_request", "botToken, to and message.text are required.", false)
			return
		}
		chatID, err := strconv.ParseInt(req.To, 10, 64)
		if err != nil {
			writeError(w, http.StatusBadRequest, "invalid_request", "to must be a Telegram chat id.", false)
			return
		}
		messageID, err := client.SendMessage(r.Context(), botToken, req.To, req.Message.Text, req.Message.Options)
		if err != nil {
			serviceError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]string{"externalId": telegram.ExternalID(chatID, messageID)})
	})
	mux.Handle("/v1/", requireToken(token, protected))
	return mux
}

func requireToken(token string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if token != "" {
			got := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
			if subtle.ConstantTimeCompare([]byte(token), []byte(got)) != 1 {
				writeError(w, http.StatusUnauthorized, "unauthorized", "Missing or wrong connector token.", false)
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

// header busca un encabezado sin distinguir mayúsculas.
func header(headers map[string]string, name string) string {
	for k, v := range headers {
		if strings.EqualFold(k, name) {
			return v
		}
	}
	return ""
}

func decode(w http.ResponseWriter, r *http.Request, into any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, maxBodyBytes)
	if err := json.NewDecoder(r.Body).Decode(into); err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			writeError(w, http.StatusRequestEntityTooLarge, "too_large", "The request is over 1 MB.", false)
		} else {
			writeError(w, http.StatusBadRequest, "invalid_request", "The request body is not valid JSON.", false)
		}
		return false
	}
	return true
}

func serviceError(w http.ResponseWriter, err error) {
	var apiErr *telegram.APIError
	if errors.As(err, &apiErr) {
		writeError(w, http.StatusBadGateway, "service_error", apiErr.Description, apiErr.Retryable)
		return
	}
	writeError(w, http.StatusBadGateway, "service_error", "Telegram request failed.", true)
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, code, message string, retryable bool) {
	writeJSON(w, status, map[string]any{"error": map[string]any{"code": code, "message": message, "retryable": retryable}})
}

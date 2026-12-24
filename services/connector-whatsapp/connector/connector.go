// Package connector cumple el contrato de canales v1 (contracts/channel/v1.md) para WhatsApp.
package connector

import (
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"regexp"
	"strings"

	"github.com/Mont-AR/botear/services/connector-whatsapp/whatsapp"
)

// Version es la versión del conector.
const Version = "0.1.0"

const (
	// maxBodyBytes deja lugar a un webhook de 3 MB en base64.
	maxBodyBytes = 5 << 20
	// maxWebhookURL es lo más largo que acepta Meta.
	maxWebhookURL = 200
)

var (
	// Los ids van en la ruta de la Graph API: solo números.
	idPattern = regexp.MustCompile(`^[0-9]{1,32}$`)
	// Un contacto es un teléfono o un user_id de Meta, por ejemplo US.13491208655302741918.
	contactPattern = regexp.MustCompile(`^([0-9]{5,20}|[A-Z]{2}(\.ENT)?\.[A-Za-z0-9]{1,128})$`)
)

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

var whatsappManifest = manifest{
	ContractVersion: 1,
	ID:              "whatsapp",
	Name:            "WhatsApp",
	Version:         Version,
	Config: []field{
		{Key: "phoneNumberId", Label: "Phone number ID", Help: "In your Meta app, WhatsApp > API Setup.", Required: true},
		{Key: "wabaId", Label: "WhatsApp Business Account ID", Help: "In your Meta app, WhatsApp > API Setup.", Required: true},
		{Key: "accessToken", Label: "Access token", Help: "A permanent system user token with the WhatsApp messaging and management permissions.", Secret: true, Required: true},
		{Key: "appSecret", Label: "App secret", Help: "App settings > Basic. Used to check that messages come from Meta.", Secret: true, Required: true},
		{Key: "verifyToken", Label: "Verify token", Help: "Botear generates it. Meta sends it to verify the webhook.", Secret: true, Required: true, Generated: true},
	},
	Capabilities: map[string]any{
		"replyWindowSeconds": 86400,
		"templates":          false,
		"quickReplies":       true,
		"maxTextLength":      whatsapp.MaxText,
		"polling":            false,
	},
}

type config map[string]string

func (c config) credentials() whatsapp.Credentials {
	return whatsapp.Credentials{AccessToken: c["accessToken"], AppSecret: c["appSecret"]}
}

type inboundRequest struct {
	Config  config `json:"config"`
	Request struct {
		Method  string            `json:"method"`
		Query   map[string]string `json:"query"`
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

type server struct{ client *whatsapp.Client }

// New arma el manejador HTTP. Si token no está vacío, se exige en todos los endpoints salvo /healthz.
func New(client *whatsapp.Client, token string) http.Handler {
	s := server{client}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})
	protected := http.NewServeMux()
	protected.HandleFunc("GET /v1/manifest", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, whatsappManifest)
	})
	protected.HandleFunc("POST /v1/connect", s.connect)
	protected.HandleFunc("POST /v1/inbound", s.inbound)
	protected.HandleFunc("POST /v1/send", s.send)
	mux.Handle("/v1/", requireToken(token, protected))
	return mux
}

func (s server) connect(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Config     config `json:"config"`
		WebhookURL string `json:"webhookUrl"`
	}
	if !decode(w, r, &req) {
		return
	}
	phoneID, wabaID, cred := req.Config["phoneNumberId"], req.Config["wabaId"], req.Config.credentials()
	switch {
	case !idPattern.MatchString(phoneID) || !idPattern.MatchString(wabaID):
		invalid(w, "The phone number ID and the WhatsApp Business Account ID must contain only digits.")
		return
	case cred.AccessToken == "" || cred.AppSecret == "" || req.Config["verifyToken"] == "":
		invalid(w, "accessToken, appSecret and verifyToken are required.")
		return
	}
	if req.WebhookURL != "" {
		if u, err := url.Parse(req.WebhookURL); err != nil || u.Scheme != "https" || u.Host == "" || len(req.WebhookURL) > maxWebhookURL {
			invalid(w, "webhookUrl must be an https URL of up to 200 characters.")
			return
		}
	}
	phone, err := s.client.GetPhone(r.Context(), cred, phoneID)
	if err != nil {
		serviceError(w, err)
		return
	}
	owned, err := s.client.OwnsPhone(r.Context(), cred, wabaID, phoneID)
	if err != nil {
		serviceError(w, err)
		return
	}
	if !owned {
		invalid(w, "This phone number doesn't belong to that WhatsApp Business Account.")
		return
	}
	// WhatsApp no tiene forma de consultar mensajes: sin URL pública no hay cómo recibirlos.
	if req.WebhookURL == "" {
		invalid(w, "The details are right, but WhatsApp needs a public HTTPS address to deliver messages. Set BOTEAR_PUBLIC_URL and try again.")
		return
	}
	if err := s.client.Subscribe(r.Context(), cred, wabaID); err != nil {
		serviceError(w, err)
		return
	}
	if err := s.client.SetWebhook(r.Context(), cred, phoneID, req.WebhookURL, req.Config["verifyToken"]); err != nil {
		serviceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"address": phone.Display, "displayName": phone.VerifiedName, "mode": "webhook"})
}

func (s server) inbound(w http.ResponseWriter, r *http.Request) {
	var req inboundRequest
	if !decode(w, r, &req) {
		return
	}
	if req.Request.Method == http.MethodGet {
		q, want := req.Request.Query, req.Config["verifyToken"]
		if q["hub.mode"] != "subscribe" || want == "" || subtle.ConstantTimeCompare([]byte(want), []byte(q["hub.verify_token"])) != 1 {
			writeError(w, http.StatusUnauthorized, "invalid_signature", "The verify token does not match.", false)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"events":  []whatsapp.Event{},
			"respond": map[string]any{"status": http.StatusOK, "contentType": "text/plain", "body": q["hub.challenge"]},
		})
		return
	}
	body, err := base64.StdEncoding.DecodeString(req.Request.Body)
	if err != nil {
		invalid(w, "request.body must be base64.")
		return
	}
	if !whatsapp.ValidSignature(req.Config["appSecret"], header(req.Request.Headers, "X-Hub-Signature-256"), body) {
		writeError(w, http.StatusUnauthorized, "invalid_signature", "The webhook signature does not match.", false)
		return
	}
	events, err := whatsapp.ParseWebhook(body, req.Config["phoneNumberId"])
	if err != nil {
		invalid(w, "The webhook body is not a WhatsApp notification.")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"events": events})
}

func (s server) send(w http.ResponseWriter, r *http.Request) {
	var req sendRequest
	if !decode(w, r, &req) {
		return
	}
	phoneID, cred := req.Config["phoneNumberId"], req.Config.credentials()
	switch {
	case !idPattern.MatchString(phoneID) || cred.AccessToken == "" || cred.AppSecret == "" || strings.TrimSpace(req.Message.Text) == "":
		invalid(w, "phoneNumberId, accessToken, appSecret and message.text are required.")
		return
	case !contactPattern.MatchString(req.To):
		invalid(w, "to must be a phone number or a WhatsApp user ID.")
		return
	}
	id := ""
	for i, message := range whatsapp.Messages(req.Message.Text, req.Message.Options) {
		var err error
		if id, err = s.client.Send(r.Context(), cred, phoneID, req.To, message); err != nil {
			if i > 0 {
				partialError(w, err)
				return
			}
			serviceError(w, err)
			return
		}
	}
	writeJSON(w, http.StatusOK, map[string]string{"externalId": id})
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
			writeError(w, http.StatusRequestEntityTooLarge, "too_large", "The request is too large.", false)
		} else {
			invalid(w, "The request body is not valid JSON.")
		}
		return false
	}
	return true
}

func invalid(w http.ResponseWriter, message string) {
	writeError(w, http.StatusBadRequest, "invalid_request", message, false)
}

func serviceError(w http.ResponseWriter, err error) {
	var apiErr *whatsapp.APIError
	if errors.As(err, &apiErr) {
		writeError(w, http.StatusBadGateway, "service_error", apiErr.Description, apiErr.Retryable)
		return
	}
	writeError(w, http.StatusBadGateway, "service_error", "WhatsApp request failed.", true)
}

// partialError avisa que el contacto ya recibió una parte. No conviene reintentar: la repetiría.
func partialError(w http.ResponseWriter, err error) {
	reason := "WhatsApp request failed."
	var apiErr *whatsapp.APIError
	if errors.As(err, &apiErr) {
		reason = apiErr.Description
	}
	writeError(w, http.StatusBadGateway, "service_error", "The text was sent, but its options were not: "+reason, false)
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, code, message string, retryable bool) {
	writeJSON(w, status, map[string]any{"error": map[string]any{"code": code, "message": message, "retryable": retryable}})
}

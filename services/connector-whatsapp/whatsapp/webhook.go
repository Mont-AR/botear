package whatsapp

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strconv"
	"strings"
	"time"
)

// Contact es quien escribe.
type Contact struct {
	ID     string `json:"id"`
	Name   string `json:"name,omitempty"`
	Handle string `json:"handle,omitempty"`
}

// Event es un mensaje entrante normalizado, según contracts/channel/v1.md.
type Event struct {
	Type       string  `json:"type"`
	ExternalID string  `json:"externalId"`
	Contact    Contact `json:"contact"`
	Text       string  `json:"text,omitempty"`
	ReceivedAt string  `json:"receivedAt"`
}

// ValidSignature compara X-Hub-Signature-256 con la firma del cuerpo crudo.
func ValidSignature(appSecret, header string, body []byte) bool {
	got, err := hex.DecodeString(strings.TrimPrefix(header, "sha256="))
	if err != nil || appSecret == "" || !strings.HasPrefix(header, "sha256=") {
		return false
	}
	mac := hmac.New(sha256.New, []byte(appSecret))
	mac.Write(body)
	return hmac.Equal(got, mac.Sum(nil))
}

type reply struct {
	Title string `json:"title"`
}

type message struct {
	ID         string `json:"id"`
	From       string `json:"from"`
	FromUserID string `json:"from_user_id"`
	GroupID    string `json:"group_id"`
	Timestamp  string `json:"timestamp"`
	Type       string `json:"type"`
	Text       struct {
		Body string `json:"body"`
	} `json:"text"`
	Button struct {
		Text string `json:"text"`
	} `json:"button"`
	Interactive struct {
		ButtonReply *reply `json:"button_reply"`
		ListReply   *reply `json:"list_reply"`
	} `json:"interactive"`
}

type contact struct {
	WaID    string `json:"wa_id"`
	UserID  string `json:"user_id"`
	Profile struct {
		Name     string `json:"name"`
		Username string `json:"username"`
	} `json:"profile"`
}

type payload struct {
	Object string `json:"object"`
	Entry  []struct {
		Changes []struct {
			Field string `json:"field"`
			Value struct {
				Metadata struct {
					PhoneNumberID string `json:"phone_number_id"`
				} `json:"metadata"`
				Contacts []contact `json:"contacts"`
				Messages []message `json:"messages"`
			} `json:"value"`
		} `json:"changes"`
	} `json:"entry"`
}

// silent son los mensajes que no esperan respuesta: avisos, reacciones, ediciones y borrados.
var silent = map[string]bool{"system": true, "reaction": true, "edit": true, "revoke": true}

// ParseWebhook traduce los mensajes que recibió ese número. Un webhook de la app puede traer los de
// otros números con la misma firma: se ignoran, igual que los estados de entrega y los grupos.
func ParseWebhook(body []byte, phoneID string) ([]Event, error) {
	var p payload
	if err := json.Unmarshal(body, &p); err != nil {
		return nil, err
	}
	events := []Event{}
	if p.Object != "whatsapp_business_account" {
		return events, nil
	}
	for _, entry := range p.Entry {
		for _, change := range entry.Changes {
			if change.Field != "messages" || change.Value.Metadata.PhoneNumberID != phoneID {
				continue
			}
			for _, m := range change.Value.Messages {
				if m.ID == "" || m.GroupID != "" || silent[m.Type] {
					continue
				}
				if e := event(m, change.Value.Contacts); e.Contact.ID != "" {
					events = append(events, e)
				}
			}
		}
	}
	return events, nil
}

func event(m message, contacts []contact) Event {
	e := Event{Type: "message", ExternalID: m.ID, Contact: sender(m, contacts), ReceivedAt: received(m.Timestamp)}
	switch {
	case m.Type == "text":
		e.Text = m.Text.Body
	case m.Type == "button":
		e.Text = m.Button.Text
	case m.Type == "interactive" && m.Interactive.ButtonReply != nil:
		e.Text = m.Interactive.ButtonReply.Title
	case m.Type == "interactive" && m.Interactive.ListReply != nil:
		e.Text = m.Interactive.ListReply.Title
	}
	if e.Text == "" {
		e.Type = "unsupported"
	}
	return e
}

// sender identifica a quien escribe por su user_id, que Meta manda siempre: el teléfono falta si la
// persona usa un nombre de usuario, y puede aparecer en un mensaje y en otro no.
func sender(m message, contacts []contact) Contact {
	c := Contact{ID: m.FromUserID}
	phone, username := m.From, ""
	for _, k := range contacts {
		if (m.FromUserID != "" && k.UserID == m.FromUserID) || (m.From != "" && k.WaID == m.From) {
			c.Name = k.Profile.Name
			username = strings.TrimPrefix(k.Profile.Username, "@")
			if c.ID == "" {
				c.ID = k.UserID
			}
			if phone == "" {
				phone = k.WaID
			}
			break
		}
	}
	if c.ID == "" {
		c.ID = phone
	}
	switch {
	case phone != "":
		c.Handle = "+" + phone
	case username != "":
		c.Handle = "@" + username
	}
	return c
}

func received(timestamp string) string {
	seconds, err := strconv.ParseInt(timestamp, 10, 64)
	if err != nil {
		return time.Now().UTC().Format(time.RFC3339)
	}
	return time.Unix(seconds, 0).UTC().Format(time.RFC3339)
}

package telegram

import (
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

type chat struct {
	ID        int64  `json:"id"`
	FirstName string `json:"first_name"`
	LastName  string `json:"last_name"`
	Username  string `json:"username"`
	Title     string `json:"title"`
}

type message struct {
	MessageID int64   `json:"message_id"`
	Date      int64   `json:"date"`
	Chat      *chat   `json:"chat"`
	Text      *string `json:"text"`
}

type update struct {
	UpdateID int64    `json:"update_id"`
	Message  *message `json:"message"`
}

// UpdateID lee el número de un update.
func UpdateID(body []byte) (int64, error) {
	var u update
	err := json.Unmarshal(body, &u)
	return u.UpdateID, err
}

// ParseUpdate traduce un update de Telegram. Devuelve una lista vacía si no trae un mensaje.
func ParseUpdate(body []byte) ([]Event, error) {
	var u update
	if err := json.Unmarshal(body, &u); err != nil {
		return nil, err
	}
	m := u.Message
	if m == nil || m.Chat == nil {
		return []Event{}, nil
	}
	name := strings.TrimSpace(m.Chat.FirstName + " " + m.Chat.LastName)
	if name == "" {
		name = m.Chat.Title
	}
	contact := Contact{ID: strconv.FormatInt(m.Chat.ID, 10), Name: name}
	if m.Chat.Username != "" {
		contact.Handle = "@" + m.Chat.Username
	}
	event := Event{
		Type:       "message",
		ExternalID: ExternalID(m.Chat.ID, m.MessageID),
		Contact:    contact,
		ReceivedAt: time.Unix(m.Date, 0).UTC().Format(time.RFC3339),
	}
	if m.Text == nil {
		event.Type = "unsupported"
	} else {
		event.Text = *m.Text
	}
	return []Event{event}, nil
}

package models

import (
	"time"

	"github.com/google/uuid"
)

// пользователь мессенджера
type User struct {
	ID       string
	Username string
	Password string
}

// чат - комната, в которой состоят люди. Личка - комната на двоих.
// группа - комната на многих.
type Chat struct {
	ID        string
	IsGroup   bool
	Title     string // название группы (для личек не используется)
	CreatedAt time.Time
}

// одно сообщение, хранимое в базе
// (адрессуется всему чату а не конкретному человеку)
type Message struct {
	ID        string
	ChatID    string
	From      string
	Text      string
	CreatedAt time.Time
	Delivered bool
}

// формат входящего от клиента сообщения (что присылают через WebSocket)
type IncomingMessage struct {
	ChatID string `json:"chat_id"`
	Text string `json:"text"`
}

// создаёт нового пользователя с готовым UUID
func NewUser(u, p string) *User {
	return &User{
		ID:       uuid.New().String(),
		Username: u,
		Password: p,
	}
}

// создаёт новый чат с готовым UUID
func NewChat(isGroup bool, title string) *Chat {
	return &Chat{
		ID:        uuid.New().String(),
		IsGroup:   isGroup,
		Title:     title,
		CreatedAt: time.Now(),
	}
}

// создаёт новое сообщение с готовым UUID, текущим временем и статусом "не доставлено"
func NewMessage(from, chatID, text string) *Message {
	return &Message{
		ID:        uuid.New().String(),
		ChatID: chatID,
		From:      from,
		Text:      text,
		CreatedAt: time.Now(),
		Delivered: false,
	}
}

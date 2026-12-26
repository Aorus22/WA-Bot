package model

import (
	"time"

	mediamodel "wa-bot/internal/modules/media/model"

	waProto "go.mau.fi/whatsmeow/proto/waE2E"
)

type QuotedMessage struct {
	ID        string
	SenderJID string
	Text      string
	Type      string
	MediaURL  string
	FileName  string
}

type IncomingMessage struct {
	ID         string
	SenderJID  string
	SenderLID  string
	SenderName string
	ChatID     string
	Text       string
	Type       string
	MediaURL   string
	FileName   string
	ReplyToID  string
	Quoted     *QuotedMessage
	Media      *mediamodel.Media
	VMessage   *waProto.Message
	Timestamp  time.Time
	IsGroup    bool
}

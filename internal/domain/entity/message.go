package entity

import (
	"time"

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

type Message struct {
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
	Media      *Media
	VMessage   *waProto.Message
	Timestamp  time.Time
	IsGroup    bool
}

type MediaType string

const (
	MediaTypeImage    MediaType = "image"
	MediaTypeVideo    MediaType = "video"
	MediaTypeGif      MediaType = "gif"
	MediaTypeDocument MediaType = "document"
	MediaTypeAudio    MediaType = "audio"
	MediaTypePTT      MediaType = "ptt"
	MediaTypeVoice    MediaType = "voice"
)

type Media struct {
	Data       []byte
	Type       MediaType
	IsAnimated bool
}

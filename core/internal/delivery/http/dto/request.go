package dto

import "wa-bot/internal/domain/entity"

type SendMessageRequest struct {
	Secret   string   `json:"secret" validate:"required"`
	Target   string   `json:"target" validate:"required"`
	Message  string   `json:"message" validate:"required"`
	Mentions []string `json:"mentions,omitempty"`
	// NoLinkPreview sends plain text even when the message contains a URL.
	NoLinkPreview bool `json:"noLinkPreview,omitempty"`
}

type SendMediaRequest struct {
	Secret    string `json:"secret" validate:"required"`
	Target    string `json:"target" validate:"required"`
	Message   string `json:"message"`
	MediaType string `json:"type" validate:"required,oneof=image video document audio ptt voice audio-ptt"`
	File      []byte `json:"-"`
	Filename  string `json:"-"`
}

type SendStickerRequest struct {
	Secret     string `json:"secret" validate:"required"`
	Target     string `json:"target" validate:"required"`
	MediaURL   string `json:"mediaUrl" validate:"required"`
	IsAnimated bool   `json:"isAnimated"`
	AudioURL   string `json:"audioUrl,omitempty"`
}

type BulkSendSameRequest struct {
	Secret  string   `json:"secret" validate:"required"`
	Targets []string `json:"targets" validate:"required,min=1"`
	Message string   `json:"message" validate:"required"`
}

type BulkSendMessage struct {
	Targets string `json:"targets" validate:"required"`
	Message string `json:"message" validate:"required"`
}

type BulkSendDifferentRequest struct {
	Secret   string            `json:"secret" validate:"required"`
	Messages []BulkSendMessage `json:"messages" validate:"required,min=1"`
}

type EditMessageRequest struct {
	Content string `json:"content" validate:"required"`
}

type ReplyMessageRequest struct {
	Content  string   `json:"content" validate:"required"`
	Mentions []string `json:"mentions,omitempty"`
}

type ReactMessageRequest struct {
	Emoji string `json:"emoji" validate:"required"`
	// From is the sender of the reacted-to message (needed to react to other
	// people's messages in groups). Empty means own message.
	From string `json:"from"`
}

type SendPollRequest struct {
	Secret      string   `json:"secret"`
	Question    string   `json:"question" validate:"required"`
	Options     []string `json:"options" validate:"required,min=2"`
	MultiSelect bool     `json:"multiSelect"`
}

type QuickReplyButtonDTO struct {
	ID   string `json:"id"`
	Text string `json:"text" validate:"required"`
}

type SendButtonsRequest struct {
	Secret  string                `json:"secret"`
	Body    string                `json:"body" validate:"required"`
	Footer  string                `json:"footer"`
	Buttons []QuickReplyButtonDTO `json:"buttons" validate:"required,min=1"`
}

type SendCTAURLRequest struct {
	Secret string `json:"secret"`
	Body   string `json:"body" validate:"required"`
	Footer string `json:"footer"`
	Text   string `json:"text" validate:"required"`
	URL    string `json:"url" validate:"required"`
}

type SendCTACopyRequest struct {
	Secret   string `json:"secret"`
	Body     string `json:"body" validate:"required"`
	Footer   string `json:"footer"`
	Text     string `json:"text" validate:"required"`
	CopyCode string `json:"copyCode" validate:"required"`
}

type CTAButtonDTO struct {
	Type     string `json:"type" validate:"required"` // "cta_url" | "cta_copy"
	Text     string `json:"text" validate:"required"`
	URL      string `json:"url,omitempty"`
	CopyCode string `json:"copyCode,omitempty"`
}

type SendCTARequest struct {
	Secret  string         `json:"secret"`
	Body    string         `json:"body" validate:"required"`
	Footer  string         `json:"footer"`
	Buttons []CTAButtonDTO `json:"buttons" validate:"required,min=1,max=3"`
}

type InteractiveRowDTO struct {
	ID          string `json:"id"`
	Title       string `json:"title" validate:"required"`
	Description string `json:"description,omitempty"`
}

type InteractiveSectionDTO struct {
	Title string              `json:"title,omitempty"`
	Rows  []InteractiveRowDTO `json:"rows" validate:"required,min=1"`
}

type SendListRequest struct {
	Secret     string                  `json:"secret"`
	Body       string                  `json:"body" validate:"required"`
	Footer     string                  `json:"footer"`
	ButtonText string                  `json:"buttonText" validate:"required"`
	Sections   []InteractiveSectionDTO `json:"sections" validate:"required,min=1"`
}

type InteractiveCardButtonDTO struct {
	Type     string `json:"type"` // "quick_reply" | "cta_url" | "cta_copy"
	ID       string `json:"id,omitempty"`
	Text     string `json:"text" validate:"required"`
	URL      string `json:"url,omitempty"`
	CopyCode string `json:"copyCode,omitempty"`
}

type InteractiveCardDTO struct {
	Title     string                     `json:"title,omitempty"`
	Body      string                     `json:"body,omitempty"`
	Footer    string                     `json:"footer,omitempty"`
	MediaURL  string                     `json:"mediaUrl,omitempty"`
	MediaType string                     `json:"mediaType,omitempty"` // "image" | "video"
	Buttons   []InteractiveCardButtonDTO `json:"buttons" validate:"required,min=1"`
}

type SendCarouselRequest struct {
	Secret string               `json:"secret"`
	Body   string               `json:"body" validate:"required"`
	Footer string               `json:"footer"`
	Cards  []InteractiveCardDTO `json:"cards" validate:"required,min=2,max=10"`
}

type AlbumItemDTO struct {
	MediaURL  string `json:"mediaUrl" validate:"required"`
	MediaType string `json:"mediaType,omitempty"` // "image" | "video"
	Caption   string `json:"caption,omitempty"`
}

type SendAlbumRequest struct {
	Secret  string         `json:"secret"`
	Caption string         `json:"caption"`
	Items   []AlbumItemDTO `json:"items" validate:"required,min=1"`
}

type PollVoteRequest struct {
	Options []string `json:"options" validate:"required"`
}

type SendLocationRequest struct {
	Secret    string  `json:"secret"`
	Latitude  float64 `json:"latitude" validate:"required"`
	Longitude float64 `json:"longitude" validate:"required"`
	Name      string  `json:"name"`
	Address   string  `json:"address"`
	Live      bool    `json:"live"`
	Caption   string  `json:"caption"`
}

type SendContactItem struct {
	DisplayName string `json:"displayName" validate:"required"`
	Phone       string `json:"phone"`
	VCard       string `json:"vcard"`
}

type SendContactRequest struct {
	Secret      string            `json:"secret"`
	DisplayName string            `json:"displayName"`
	Phone       string            `json:"phone"`
	VCard       string            `json:"vcard"`
	Contacts    []SendContactItem `json:"contacts"`
}

type ForwardMessageRequest struct {
	Targets []string `json:"targets" validate:"required,min=1"`
}

type TypingRequest struct {
	IsTyping bool `json:"isTyping"`
}

type FavoriteStickerRequest struct {
	Secret     string `json:"secret" validate:"required"`
	MessageID  string `json:"messageId" validate:"required"`
	MediaURL   string `json:"mediaUrl" validate:"required"`
	IsAnimated bool   `json:"isAnimated"`
	AudioURL   string `json:"audioUrl,omitempty"`
}

type CreateTriggerRequest entity.Trigger

type UpdateTriggerRequest entity.Trigger

type TestTriggerRequest struct {
	Pattern string `json:"pattern" validate:"required"`
	Script  string `json:"script" validate:"required"`
	Message string `json:"message" validate:"required"`
}

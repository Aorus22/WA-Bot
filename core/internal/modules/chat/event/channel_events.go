package event

import (
	"wa-bot/internal/platform/whatsapp"

	"go.mau.fi/whatsmeow/types/events"
)

func (h *WhatsAppEventHandler) handleChannelMessage(evt *events.Message) {
	if h.httpServer == nil {
		return
	}
	msg := whatsapp.ChannelMessageFromEvent(evt.Info.ID, evt.Info.Timestamp, evt.Message)
	h.httpServer.BroadcastMessage("channel_message", map[string]interface{}{
		"channelId": evt.Info.Chat.String(),
		"message":   msg,
	})
}

// handleChannelLiveUpdate forwards reaction/view count updates.
func (h *WhatsAppEventHandler) handleChannelLiveUpdate(evt *events.NewsletterLiveUpdate) {
	if h.httpServer == nil {
		return
	}
	msgs := make([]*whatsapp.ChannelMessage, 0, len(evt.Messages))
	for _, m := range evt.Messages {
		msgs = append(msgs, whatsapp.ChannelMessageFromRaw(m))
	}
	h.httpServer.BroadcastMessage("channel_update", map[string]interface{}{
		"channelId": evt.JID.String(),
		"messages":  msgs,
	})
}

// lidToPhone maps a @lid JID to the phone JID the app files the chat under.

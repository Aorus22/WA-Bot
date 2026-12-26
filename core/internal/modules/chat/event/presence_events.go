package event

import (
	"fmt"

	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"
)

func (h *WhatsAppEventHandler) handleChatPresence(evt *events.ChatPresence) {
	if h.httpServer == nil {
		return
	}
	fmt.Printf("[PRESENCE] chat=%s sender=%s state=%s media=%s\n", evt.Chat, evt.Sender, evt.State, evt.Media)
	chatID := evt.Chat.String()
	sender := ""
	if !evt.Sender.IsEmpty() {
		sender = evt.Sender.ToNonAD().String()
	}
	state := "paused"
	if evt.State == types.ChatPresenceComposing {
		state = "composing"
	}
	media := "text"
	if evt.Media == types.ChatPresenceMediaAudio {
		media = "audio"
	}
	senderName := ""
	if h.msgStore != nil {
		chatID = h.msgStore.ResolveChatID(chatID)
		sender = h.msgStore.ResolveChatID(sender)
	}
	// The app's own LID table can lag behind WhatsApp's; its store is authoritative.
	chatID = h.lidToPhone(chatID)
	sender = h.lidToPhone(sender)
	if h.msgStore != nil && sender != "" {
		senderName, _ = h.msgStore.GetContactName(sender)
	}
	h.httpServer.BroadcastMessage("chat_presence", map[string]interface{}{
		"chatId":     chatID,
		"sender":     sender,
		"senderName": senderName,
		"state":      state,
		"media":      media,
	})
}

// handlePresence broadcasts availability updates for subscribed contacts.
func (h *WhatsAppEventHandler) handlePresence(evt *events.Presence) {
	if h.httpServer == nil || h.msgStore == nil {
		return
	}
	jid := h.msgStore.ResolveChatID(evt.From.ToNonAD().String())
	var lastSeen int64
	if !evt.LastSeen.IsZero() {
		lastSeen = evt.LastSeen.UnixMilli()
	}
	h.httpServer.BroadcastMessage("presence", map[string]interface{}{
		"jid":       jid,
		"available": !evt.Unavailable,
		"lastSeen":  lastSeen,
	})
}

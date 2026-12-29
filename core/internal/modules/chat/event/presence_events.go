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
	chatID, sender, senderName := h.resolvePresenceIdentity(chatID, sender)
	h.botTypingTracker().ObserveRealPresence(chatID, sender, state == "composing")
	h.broadcastChatPresence(chatID, sender, senderName, state, media)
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

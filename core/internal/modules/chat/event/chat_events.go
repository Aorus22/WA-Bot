package event

import (
	"context"
	"fmt"
	"time"

	waProto "go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/types/events"

	chatmodel "wa-bot/internal/modules/chat/model"
	chatrepo "wa-bot/internal/modules/chat/repository"
)

func (h *WhatsAppEventHandler) handlePin(evt *events.Pin) {
	if h.msgStore == nil || evt.Action == nil {
		return
	}
	state, err := h.msgStore.GetChatState(evt.JID.String())
	if err != nil {
		return
	}
	if evt.Action.GetPinned() {
		pinnedAt := evt.Timestamp.UnixMilli()
		state.PinnedAt = &pinnedAt
	} else {
		state.PinnedAt = nil
	}
	h.persistAndBroadcastChatState(state)
}

func (h *WhatsAppEventHandler) handleMute(evt *events.Mute) {
	if h.msgStore == nil || evt.Action == nil {
		return
	}
	state, err := h.msgStore.GetChatState(evt.JID.String())
	if err != nil {
		return
	}
	state.MuteMode = "off"
	state.MutedUntil = nil
	if evt.Action.GetMuted() {
		end := evt.Action.GetMuteEndTimestamp()
		if end < 0 {
			state.MuteMode = "forever"
		} else if end > time.Now().UnixMilli() {
			state.MuteMode = "until"
			state.MutedUntil = &end
		}
	}
	h.persistAndBroadcastChatState(state)
}

func (h *WhatsAppEventHandler) handleArchive(evt *events.Archive) {
	if h.msgStore == nil || evt.Action == nil {
		return
	}
	state, err := h.msgStore.GetChatState(evt.JID.String())
	if err != nil {
		return
	}
	state.Archived = evt.Action.GetArchived()
	if state.Archived {
		state.PinnedAt = nil
	}
	h.persistAndBroadcastChatState(state)
}

// handleMarkChatAsRead clears the unread badge when the chat was read on
// another device (app-state sync).
func (h *WhatsAppEventHandler) handleMarkChatAsRead(evt *events.MarkChatAsRead) {
	if evt.Action == nil {
		return
	}
	chatID := evt.JID.ToNonAD().String()
	if evt.Action.GetRead() {
		h.clearChatUnread(chatID, !evt.FromFullSync)
		return
	}
	// Marked unread on another device: our own unread flag.
	if h.msgStore == nil {
		return
	}
	changed, err := h.msgStore.MarkChatUnread(chatID)
	if err != nil {
		fmt.Printf("[READ_SYNC] Failed to mark %s unread: %v\n", chatID, err)
		return
	}
	if changed && !evt.FromFullSync {
		h.broadcastChatEvent("chat_update", chatID, map[string]interface{}{"unread": 1})
	}
}

// handleDeleteChat hides a chat deleted on another device. The chat and its
// messages stay in the DB, flagged deleted_at; a newer message revives it.
func (h *WhatsAppEventHandler) handleDeleteChat(evt *events.DeleteChat) {
	if h.msgStore == nil {
		return
	}
	changed, err := h.msgStore.MarkChatDeleted(evt.JID.ToNonAD().String(), evt.Timestamp.UnixMilli())
	if err != nil {
		fmt.Printf("[CHAT_SYNC] Failed to mark %s deleted: %v\n", evt.JID, err)
		return
	}
	if changed && !evt.FromFullSync {
		h.broadcastChatEvent("chat_deleted", evt.JID.ToNonAD().String(), nil)
	}
}

// handleClearChat empties a chat cleared on another device; messages are
// flagged deleted_at, not removed.
func (h *WhatsAppEventHandler) handleClearChat(evt *events.ClearChat) {
	if h.msgStore == nil {
		return
	}
	if err := h.msgStore.MarkChatCleared(evt.JID.ToNonAD().String(), evt.Timestamp.UnixMilli()); err != nil {
		fmt.Printf("[CHAT_SYNC] Failed to mark %s cleared: %v\n", evt.JID, err)
		return
	}
	if !evt.FromFullSync {
		h.broadcastChatEvent("chat_cleared", evt.JID.ToNonAD().String(), nil)
	}
}

// handleStar mirrors a star set on another device. Stars are flagged, never removed.
func (h *WhatsAppEventHandler) handleStar(evt *events.Star) {
	if h.msgStore == nil || evt.MessageID == "" {
		return
	}
	starred := evt.Action.GetStarred()
	chatID := evt.ChatJID.ToNonAD().String()
	if err := h.msgStore.SetStarred(chatID, evt.MessageID, starred, evt.Timestamp.UnixMilli()); err != nil {
		fmt.Printf("[STAR] Failed to store star for %s: %v\n", evt.MessageID, err)
		return
	}
	if evt.FromFullSync || h.httpServer == nil {
		return
	}
	h.httpServer.BroadcastMessage("message_starred", map[string]interface{}{
		"chatId":  h.msgStore.ResolveChatID(chatID),
		"id":      evt.MessageID,
		"starred": starred,
	})
}

// handlePinInChat applies a pin / unpin of a message made by anyone in the chat
// (including our own echoes). Unpinned and expired pins stay in the database.
func (h *WhatsAppEventHandler) handlePinInChat(evt *events.Message, pm *waProto.PinInChatMessage) {
	if h.msgStore == nil {
		return
	}
	targetID := pm.GetKey().GetID()
	if targetID == "" {
		return
	}
	chatID := evt.Info.Chat.ToNonAD().String()
	fmt.Printf("[PIN] chat=%s target=%s type=%v fromMe=%v\n", chatID, targetID, pm.GetType(), evt.Info.IsFromMe)
	at := pm.GetSenderTimestampMS()
	if at <= 0 {
		at = evt.Info.Timestamp.UnixMilli()
	}

	switch pm.GetType() {
	case waProto.PinInChatMessage_PIN_FOR_ALL:
		secs := int64(evt.Message.GetMessageContextInfo().GetMessageAddOnDurationInSecs())
		secs = chatrepo.NormalizePinDuration(secs)
		pinnedBy := evt.Info.Sender.ToNonAD().String()
		if evt.Info.IsFromMe {
			pinnedBy = "me"
		}
		if err := h.msgStore.PinMessage(chatID, targetID, pinnedBy, at, at+secs*1000); err != nil {
			fmt.Printf("[PIN] Failed to store pin of %s: %v\n", targetID, err)
			return
		}
	case waProto.PinInChatMessage_UNPIN_FOR_ALL:
		if err := h.msgStore.UnpinMessage(targetID, at); err != nil {
			fmt.Printf("[PIN] Failed to store unpin of %s: %v\n", targetID, err)
			return
		}
	default:
		return
	}
	if h.httpServer != nil {
		h.httpServer.BroadcastMessage("chat_pins_changed", map[string]string{
			"chatId": h.msgStore.ResolveChatID(chatID),
		})
	}
}

// applyDisappearingSetting stores a chat's new disappearing timer and tells
// clients. Existing messages are untouched: nothing is ever deleted here.
func (h *WhatsAppEventHandler) applyDisappearingSetting(chatID string, secs uint32) {
	if h.msgStore == nil {
		return
	}
	changed, err := h.msgStore.SetChatDisappearing(chatID, secs)
	if err != nil {
		fmt.Printf("[DISAPPEARING] Failed to store timer for %s: %v\n", chatID, err)
		return
	}
	if changed {
		h.broadcastChatEvent("chat_update", chatID, map[string]interface{}{"disappearingSecs": secs})
	}
}

// handleDeleteForMe hides a message deleted for the user on another device;
// the row is kept, flagged deleted_at.
func (h *WhatsAppEventHandler) handleDeleteForMe(evt *events.DeleteForMe) {
	if h.msgStore == nil {
		return
	}
	chatID, lastMsg, err := h.msgStore.MarkMessageDeleted(evt.MessageID, evt.Timestamp.UnixMilli())
	if err != nil {
		fmt.Printf("[CHAT_SYNC] Failed to mark message %s deleted: %v\n", evt.MessageID, err)
		return
	}
	if chatID == "" || evt.FromFullSync || h.httpServer == nil {
		return
	}
	h.httpServer.BroadcastMessage("message_deleted", map[string]string{
		"chatId": h.msgStore.ResolveChatID(chatID),
		"id":     evt.MessageID,
	})
	h.broadcastChatEvent("chat_update", chatID, map[string]interface{}{"lastMsg": lastMsg})
}

const settingUnarchiveOnMessage = "unarchive_on_new_message"

func (h *WhatsAppEventHandler) handleUnarchiveChatsSetting(evt *events.UnarchiveChatsSetting) {
	if h.settingsRepo == nil || evt.Action == nil {
		return
	}
	val := "false"
	if evt.Action.GetUnarchiveChats() {
		val = "true"
	}
	if err := h.settingsRepo.Set(context.Background(), settingUnarchiveOnMessage, val); err != nil {
		fmt.Printf("[SETTINGS] Failed to save %s: %v\n", settingUnarchiveOnMessage, err)
	}
}

// unarchiveOnIncoming brings an archived chat back to the list when a new
// message arrives, unless the user keeps chats archived or the chat is muted
// (WhatsApp leaves muted chats archived).
func (h *WhatsAppEventHandler) unarchiveOnIncoming(chatID string) {
	if h.msgStore == nil {
		return
	}
	if h.settingsRepo != nil {
		if val, err := h.settingsRepo.Get(context.Background(), settingUnarchiveOnMessage); err == nil && val == "false" {
			return
		}
	}
	state, err := h.msgStore.GetChatState(chatID)
	if err != nil || !state.Archived || state.MuteMode != "off" {
		return
	}
	state.Archived = false
	h.persistAndBroadcastChatState(state)
}

// clearChatUnread zeroes the stored unread count and tells clients to refresh.
func (h *WhatsAppEventHandler) clearChatUnread(chatID string, broadcast bool) {
	if h.msgStore == nil || chatID == "" {
		return
	}
	if err := h.msgStore.MarkAsRead(chatID); err != nil {
		fmt.Printf("[READ_SYNC] Failed to clear unread for %s: %v\n", chatID, err)
		return
	}
	if broadcast {
		h.broadcastChatEvent("chat_update", chatID, map[string]interface{}{"unread": 0})
	}
}

// broadcastChatEvent sends a targeted chat event keyed by the chat's resolved
// ID so clients patch their list in place instead of refetching it.
func (h *WhatsAppEventHandler) broadcastChatEvent(eventType, chatID string, fields map[string]interface{}) {
	if h.httpServer == nil {
		return
	}
	resolved := h.msgStore.ResolveChatID(chatID)
	payload := map[string]interface{}{"chatId": resolved}
	if bot := chatmodel.BotKind(resolved); bot != "" {
		payload["bot"] = bot
	}
	for k, v := range fields {
		payload[k] = v
	}
	h.httpServer.BroadcastMessage(eventType, payload)
}

func (h *WhatsAppEventHandler) persistAndBroadcastChatState(state chatrepo.ChatState) {
	if err := h.msgStore.UpdateChatState(state); err != nil {
		fmt.Printf("[CHAT_STATE] Failed to persist %s: %v\n", state.ChatID, err)
		return
	}
	if h.httpServer != nil {
		if state.Bot == "" {
			state.Bot = chatmodel.BotKind(state.ChatID)
		}
		h.httpServer.BroadcastMessage("chat_state", state)
	}
}

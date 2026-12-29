package event

import (
	"context"
	"fmt"
	"time"

	"go.mau.fi/whatsmeow/types/events"

	chatmodel "wa-bot/internal/modules/chat/model"
	groupmodel "wa-bot/internal/modules/group/model"
	"wa-bot/internal/platform/whatsapp"
)

// refreshGroupCache re-fetches group metadata from the server, caches it, and
// returns the snapshot (nil on failure).
func (h *WhatsAppEventHandler) refreshGroupCache(ctx context.Context, chatID string) *groupmodel.GroupCache {
	info, err := h.waClient.FetchGroupInfo(ctx, chatID)
	if err != nil || info == nil {
		fmt.Printf("[GROUP] Failed to refresh %s: %v\n", chatID, err)
		return nil
	}
	cache := whatsapp.BuildGroupCache(info, h.waClient.OwnJIDs()...)
	if err := h.groupStore.SaveGroupCache(cache); err != nil {
		fmt.Printf("[GROUP] Failed to cache %s: %v\n", chatID, err)
	}
	return cache
}

func (h *WhatsAppEventHandler) handleGroupInfo(evt *events.GroupInfo) {
	if h.msgStore == nil {
		return
	}
	chatID := evt.JID.String()
	if evt.Ephemeral != nil {
		secs := evt.Ephemeral.DisappearingTimer
		if !evt.Ephemeral.IsEphemeral {
			secs = 0
		}
		h.applyDisappearingSetting(chatID, secs)
	}
	if h.applyGroupMembership(evt) {
		return
	}
	linked := h.applyCommunityLink(evt)
	if h.waClient == nil {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		before := h.groupStore.GetGroupKind(chatID)
		if linked != "" {
			h.refreshGroupCache(ctx, linked)
		}
		cache := h.refreshGroupCache(ctx, chatID)
		if linked != "" || cache != nil && before != h.groupStore.GetGroupKind(chatID) {
			h.communitiesChanged()
		}
		if cache == nil {
			return
		}
		if cache.Name != "" {
			h.msgStore.UpdateChatName(chatID, cache.Name)
		}
		if h.httpServer != nil {
			cache.MentionBots = chatmodel.InlineMentionBots()
			h.httpServer.BroadcastMessage("group_updated", map[string]interface{}{
				"chatId": h.msgStore.ResolveChatID(chatID),
				"group":  cache,
			})
			if cache.Name != "" {
				h.httpServer.BroadcastMessage("chat_name_update", map[string]interface{}{
					"chatId": chatID,
					"name":   cache.Name,
					"avatar": "",
				})
			}
		}
	}()
}

func (h *WhatsAppEventHandler) handleJoinedGroup(evt *events.JoinedGroup) {
	if h.httpServer == nil || h.msgStore == nil {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		if cache := h.refreshGroupCache(ctx, evt.JID.String()); cache != nil && !cache.IsCommunity {
			if err := h.groupStore.EnsureGroupChat(cache.JID, cache.Name); err != nil {
				fmt.Printf("[GROUP] Failed to add chat %s: %v\n", cache.JID, err)
			}
		}
		h.httpServer.BroadcastMessage("chats_changed", map[string]interface{}{"reason": "joined_group"})
	}()
}

package whatsapp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/appstate"
	waProto "go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/proto/waSyncAction"
	waTypes "go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"

	"wa-bot/internal/domain/entity"
	"wa-bot/internal/domain/repository"
	"wa-bot/internal/infrastructure/ai"
	whatsappInfra "wa-bot/internal/infrastructure/whatsapp"
)

type HTTPServer interface {
	BroadcastMessage(msgType string, payload interface{})
	SaveAndBroadcastMessage(msg *repository.Message)
}

// AccountEvents is notified about account link changes so per-account data
// can follow the linked phone number.
type AccountEvents interface {
	HandlePaired(phone string)
	HandleLoggedOut()
}

type WhatsAppEventHandler struct {
	accounts     AccountEvents
	handlerUC    HandlerUseCaseInterface
	waService    *WhatsAppService
	stateRepo    repository.UserStateRepository
	waClient     *whatsappInfra.WhatsAppClient
	msgStore     *repository.MessageStore
	httpServer   HTTPServer
	storage      repository.StorageRepository
	luaService   LuaService
	aiClient     *ai.AIClient
	historySync  *HistorySyncService
	mediaRetries *MediaRetryHub
	settingsRepo repository.SettingsRepository
	statusRepair sync.Once
	groupSync    groupSync
}

type LuaService interface {
	ExecuteTriggers(ctx context.Context, msg *entity.Message) (bool, error)
	TestTrigger(ctx context.Context, pattern, script, message string) (map[string]interface{}, error)
}

func NewWhatsAppEventHandler(
	handlerUC HandlerUseCaseInterface,
	waService *WhatsAppService,
	stateRepo repository.UserStateRepository,
	waClient *whatsappInfra.WhatsAppClient,
	storage repository.StorageRepository,
) *WhatsAppEventHandler {
	return &WhatsAppEventHandler{
		handlerUC: handlerUC,
		waService: waService,
		stateRepo: stateRepo,
		waClient:  waClient,
		storage:   storage,
	}
}

func (h *WhatsAppEventHandler) SetMessageStore(msgStore *repository.MessageStore) {
	h.msgStore = msgStore
}

func (h *WhatsAppEventHandler) SetHTTPServer(server HTTPServer) {
	h.httpServer = server
}

func (h *WhatsAppEventHandler) SetLuaService(luaService LuaService) {
	h.luaService = luaService
}

func (h *WhatsAppEventHandler) SetAIClient(client *ai.AIClient) {
	h.aiClient = client
}

func (h *WhatsAppEventHandler) SetSettingsRepo(repo repository.SettingsRepository) {
	h.settingsRepo = repo
}

func (h *WhatsAppEventHandler) SetAccountEvents(a AccountEvents) {
	h.accounts = a
}

func (h *WhatsAppEventHandler) SetHistorySyncService(service *HistorySyncService) {
	h.historySync = service
}

// SetMediaRetryHub is where the phone's answers to "upload this media again"
// requests are passed on to.
func (h *WhatsAppEventHandler) SetMediaRetryHub(hub *MediaRetryHub) {
	h.mediaRetries = hub
}

func (h *WhatsAppEventHandler) HandleEvent(evt interface{}) {
	// Fix ticks written before per-stage receipts existed once per run. Any
	// event will do: the connected event can fire before the store is bound.
	if h.msgStore != nil {
		h.statusRepair.Do(func() { go h.repairGroupStatuses() })
		h.syncJoinedGroups()
	}
	switch v := evt.(type) {
	case *events.MediaRetry:
		if h.mediaRetries != nil {
			h.mediaRetries.Deliver(v)
		}
	case *events.PairSuccess:
		// Must run synchronously: the account data dir has to be bound before
		// the first history sync / messages of the new account are stored.
		if h.accounts != nil {
			h.accounts.HandlePaired(v.ID.User)
		}
		h.groupSync.reset()
	case *events.LoggedOut:
		// Unlinked from the phone. Reset off the receive loop: it disconnects.
		if h.accounts != nil {
			go h.accounts.HandleLoggedOut()
		}
	case *events.Message:
		if h.historySync != nil {
			if notif := v.Message.GetProtocolMessage().GetHistorySyncNotification(); notif != nil {
				h.historySync.StageNotification(v.Info.ID, notif)
			}
		}

		// Reactions and poll votes are metadata updates on existing messages,
		// not new messages: process them even when IsFromMe (echo from the
		// phone or another linked device) and never render them as bubbles.
		if rm := v.Message.GetReactionMessage(); rm != nil {
			h.handleReaction(v, rm)
			return
		}
		if v.Message.GetEncReactionMessage() != nil {
			h.handleAnnouncementReaction(v)
			return
		}
		if v.Message.GetPollUpdateMessage() != nil {
			h.handlePollUpdate(v)
			return
		}
		if pm := v.Message.GetPinInChatMessage(); pm != nil {
			h.handlePinInChat(v, pm)
			return
		}

		// Status (story) updates arrive on the status broadcast chat; own
		// statuses posted from the phone are IsFromMe and must be kept.
		if v.Info.Chat.String() == waTypes.StatusBroadcastJID.String() {
			h.handleStatusMessage(v)
			return
		}

		// Channel (newsletter) posts are one-way broadcasts: surface them as
		// channel_message events, never as chat messages.
		if v.Info.Chat.Server == waTypes.NewsletterServer {
			h.handleChannelMessage(v)
			return
		}

		fmt.Printf("\n[MSG_IN] ID: %s | From: %s | Alt: %s | Group: %v\n", v.Info.ID, v.Info.Sender.String(), v.Info.SenderAlt.String(), v.Info.IsGroup)

		// Save LID mapping for all messages (both private and group)
		if h.msgStore != nil {
			sender := v.Info.Sender.ToNonAD()
			alt := v.Info.SenderAlt.ToNonAD()

			if !alt.IsEmpty() {
				fmt.Printf("[MAP_DEBUG] Checking: %s | Alt: %s\n", sender.String(), alt.String())

				// Server-agnostic mapping: if one is PN (s.whatsapp.net) and other is not, it's a mapping
				if sender.Server == "s.whatsapp.net" && alt.Server != "s.whatsapp.net" {
					h.msgStore.SaveLIDMapping(alt.String(), sender.String())
					fmt.Printf("[MAP_SAVE] Linked LID %s to PN %s\n", alt.String(), sender.String())
				} else if alt.Server == "s.whatsapp.net" && sender.Server != "s.whatsapp.net" {
					h.msgStore.SaveLIDMapping(sender.String(), alt.String())
					fmt.Printf("[MAP_SAVE] Linked LID %s to PN %s\n", sender.String(), alt.String())
				}
			}
		}

		if v.Message.GetEncCommentMessage() != nil && !h.openComment(v) {
			return
		}
		h.handleMessage(v)
	case *events.Connected:
		// Ticks written before per-member receipts existed can be too far
		// ahead; fix them once per run.
		h.statusRepair.Do(func() { go h.repairGroupStatuses() })
	case *events.Receipt:
		h.handleReceipt(v)
	case *events.Contact:
		h.handleContact(v)
	case *events.HistorySync:
		if h.historySync != nil {
			if err := h.historySync.StageData(v.Data); err != nil {
				fmt.Printf("[HISTORY] Failed to stage event: %v\n", err)
			}
		}
	case *events.Pin:
		h.handlePin(v)
	case *events.Mute:
		h.handleMute(v)
	case *events.Archive:
		h.handleArchive(v)
	case *events.MarkChatAsRead:
		h.handleMarkChatAsRead(v)
	case *events.DeleteChat:
		h.handleDeleteChat(v)
	case *events.ClearChat:
		h.handleClearChat(v)
	case *events.DeleteForMe:
		h.handleDeleteForMe(v)
	case *events.Star:
		h.handleStar(v)
	case *events.AppState:
		h.handleAppState(v)
	case *events.PushName:
		h.handlePushName(v)
	case *events.UserAbout:
		h.handleUserAbout(v)
	case *events.UnarchiveChatsSetting:
		h.handleUnarchiveChatsSetting(v)
	case *events.GroupInfo:
		h.handleGroupInfo(v)
	case *events.JoinedGroup:
		h.handleJoinedGroup(v)
	case *events.Picture:
		h.handlePictureChange(v)
	case *events.NewsletterJoin:
		if h.httpServer != nil {
			h.httpServer.BroadcastMessage("channels_changed", map[string]string{"reason": "joined"})
		}
	case *events.NewsletterLeave:
		if h.httpServer != nil {
			h.httpServer.BroadcastMessage("channels_changed", map[string]string{"reason": "left"})
		}
	case *events.NewsletterMuteChange:
		if h.httpServer != nil {
			h.httpServer.BroadcastMessage("channels_changed", map[string]string{"reason": "mute"})
		}
	case *events.NewsletterLiveUpdate:
		h.handleChannelLiveUpdate(v)
	case *events.ChatPresence:
		h.handleChatPresence(v)
	case *events.Presence:
		h.handlePresence(v)
	}
}

// refreshGroupCache re-fetches group metadata from the server, caches it, and
// returns the snapshot (nil on failure).
func (h *WhatsAppEventHandler) refreshGroupCache(ctx context.Context, chatID string) *repository.GroupCache {
	info, err := h.waClient.FetchGroupInfo(ctx, chatID)
	if err != nil || info == nil {
		fmt.Printf("[GROUP] Failed to refresh %s: %v\n", chatID, err)
		return nil
	}
	cache := whatsappInfra.BuildGroupCache(info, h.waClient.OwnJIDs()...)
	if err := h.msgStore.SaveGroupCache(cache); err != nil {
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
		before := h.msgStore.GetGroupKind(chatID)
		if linked != "" {
			h.refreshGroupCache(ctx, linked)
		}
		cache := h.refreshGroupCache(ctx, chatID)
		if linked != "" || cache != nil && before != h.msgStore.GetGroupKind(chatID) {
			h.communitiesChanged()
		}
		if cache == nil {
			return
		}
		if cache.Name != "" {
			h.msgStore.UpdateChatName(chatID, cache.Name)
		}
		if h.httpServer != nil {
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
			if err := h.msgStore.EnsureGroupChat(cache.JID, cache.Name); err != nil {
				fmt.Printf("[GROUP] Failed to add chat %s: %v\n", cache.JID, err)
			}
		}
		h.httpServer.BroadcastMessage("chats_changed", map[string]interface{}{"reason": "joined_group"})
	}()
}

func (h *WhatsAppEventHandler) handlePictureChange(evt *events.Picture) {
	if h.msgStore == nil {
		return
	}
	jid := evt.JID.String()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		avatar := ""
		if !evt.Remove {
			if url, err := h.waClient.GetProfilePictureInfo(ctx, jid); err == nil {
				avatar = url
			}
		}
		if err := h.msgStore.UpdateChatAvatar(jid, avatar); err == nil && h.httpServer != nil {
			h.httpServer.BroadcastMessage("chat_name_update", map[string]interface{}{
				"chatId": jid,
				"name":   "",
				"avatar": avatar,
			})
		}
	}()
}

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
		secs = repository.NormalizePinDuration(secs)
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

// handlePushName follows a contact renaming themselves.
func (h *WhatsAppEventHandler) handlePushName(evt *events.PushName) {
	if h.msgStore == nil || strings.TrimSpace(evt.NewPushName) == "" {
		return
	}
	seen := map[string]struct{}{}
	for _, jid := range []waTypes.JID{evt.JID.ToNonAD(), evt.JIDAlt.ToNonAD()} {
		if jid.IsEmpty() {
			continue
		}
		id := jid.String()
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		renamed, err := h.msgStore.ApplyPushName(id, evt.OldPushName, evt.NewPushName)
		if err != nil {
			fmt.Printf("[CONTACT] Failed to apply push name for %s: %v\n", id, err)
			continue
		}
		if renamed && h.httpServer != nil {
			h.httpServer.BroadcastMessage("chat_name_update", map[string]interface{}{
				"chatId": id,
				"name":   strings.TrimSpace(evt.NewPushName),
				"avatar": "",
			})
		}
	}
}

// handleUserAbout stores a contact's updated about text.
func (h *WhatsAppEventHandler) handleUserAbout(evt *events.UserAbout) {
	if h.msgStore == nil || evt.JID.IsEmpty() {
		return
	}
	if err := h.msgStore.SaveContactAbout(evt.JID.ToNonAD().String(), evt.Status); err != nil {
		fmt.Printf("[CONTACT] Failed to save about for %s: %v\n", evt.JID, err)
	}
}

// settingUnarchiveOnMessage is the app setting mirroring WhatsApp's "Keep
// chats archived" (inverted). Unset means WhatsApp's default: unarchive.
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
	payload := map[string]interface{}{"chatId": h.msgStore.ResolveChatID(chatID)}
	for k, v := range fields {
		payload[k] = v
	}
	h.httpServer.BroadcastMessage(eventType, payload)
}

func (h *WhatsAppEventHandler) persistAndBroadcastChatState(state repository.ChatState) {
	if err := h.msgStore.UpdateChatState(state); err != nil {
		fmt.Printf("[CHAT_STATE] Failed to persist %s: %v\n", state.ChatID, err)
		return
	}
	if h.httpServer != nil {
		h.httpServer.BroadcastMessage("chat_state", state)
	}
}

func (h *WhatsAppEventHandler) handleReceipt(evt *events.Receipt) {
	// A read receipt from our own account means we read the chat on another
	// device: "read-self" when read receipts are off in privacy settings,
	// otherwise a plain "read" sent by our own JID. Clear the chat's unread
	// badge; the messages are incoming, so there is no tick to update.
	if evt.IsFromMe && (evt.Type == events.ReceiptTypeRead || evt.Type == events.ReceiptTypeReadSelf) {
		fmt.Printf("[READ_SYNC] %s read on another device (%d msgs)\n", evt.Chat, len(evt.MessageIDs))
		h.clearChatUnread(evt.Chat.ToNonAD().String(), true)
		return
	}

	if evt.Type != events.ReceiptTypeDelivered && evt.Type != events.ReceiptTypeRead {
		return
	}

	// In a group each member reports on their own, so the tick follows the
	// whole group: grey double once everyone has the message, blue once
	// everyone has read it. The per-member times back the message info sheet.
	if h.msgStore != nil && evt.IsGroup {
		h.handleGroupReceipt(evt)
		return
	}
	// A private chat has a single recipient.
	if h.msgStore == nil || evt.IsFromMe {
		return
	}
	kind := repository.ReceiptDelivered
	if evt.Type == events.ReceiptTypeRead {
		kind = repository.ReceiptRead
	}
	contact := evt.Chat.ToNonAD().String()
	for _, msgID := range evt.MessageIDs {
		h.applyReceipt(string(msgID), contact, kind, evt.Timestamp.UnixMilli(), nil, 1)
	}
}

// applyReceipt hands one receipt to the store, which derives the message's tick
// from all receipts so far, and tells clients when that tick moved.
func (h *WhatsAppEventHandler) applyReceipt(msgID, who string, kind repository.ReceiptKind, at int64, own map[string]bool, total int) {
	status, changed, err := h.msgStore.RecordReceipt(msgID, who, kind, at, own, total)
	if err != nil {
		fmt.Printf("[RECEIPT] Failed to record receipt for %s: %v\n", msgID, err)
		return
	}
	if changed && h.httpServer != nil {
		h.httpServer.BroadcastMessage("message_status", map[string]interface{}{"id": msgID, "status": status})
		fmt.Printf("✅ Updated status for %s to %s\n", msgID, status)
	}
}

// handleGroupReceipt records one member's delivery or read receipt and moves
// the message's tick forward when the whole group has caught up.
func (h *WhatsAppEventHandler) handleGroupReceipt(evt *events.Receipt) {
	kind := repository.ReceiptDelivered
	if evt.Type == events.ReceiptTypeRead {
		kind = repository.ReceiptRead
	}
	member := evt.Sender.ToNonAD()
	if member.Server == "lid" {
		alt := evt.SenderAlt.ToNonAD()
		if alt.Server == "s.whatsapp.net" {
			member = alt
		} else if resolved := h.msgStore.ResolveChatID(member.String()); resolved != member.String() {
			if parsed, err := waTypes.ParseJID(resolved); err == nil {
				member = parsed
			}
		}
	}
	own := h.ownUsers()
	if own[member.User] {
		return
	}

	total := h.groupRecipientCount(evt.Chat.String(), own)
	for _, msgID := range evt.MessageIDs {
		h.applyReceipt(string(msgID), member.String(), kind, evt.Timestamp.UnixMilli(), own, total)
	}
}

// groupStatusFor is the tick a group message deserves given who has it: sent
// until every member has it, delivered until every member has read it.
func groupStatusFor(delivered, read, total int) string {
	return repository.TickFor(delivered, read, total)
}

// repairGroupStatuses lowers group message ticks that an older build set as
// soon as a single member reported in. Only messages that have receipts are
// judged, and only against an already cached member list.
func (h *WhatsAppEventHandler) repairGroupStatuses() {
	if h.msgStore == nil {
		return
	}
	h.repairLiveMediaSources()
	fmt.Println("[RECEIPT] Checking stored ticks")
	ids, perr := h.msgStore.RepairPrivateReadStatuses()
	if perr != nil {
		fmt.Printf("[RECEIPT] Private tick repair failed: %v\n", perr)
	}
	if perr == nil && len(ids) > 0 {
		for _, id := range ids {
			if h.httpServer != nil {
				h.httpServer.BroadcastMessage("message_status", map[string]interface{}{"id": id, "status": "read"})
			}
		}
		fmt.Printf("[RECEIPT] Corrected %d private message tick(s) to read\n", len(ids))
	}
	rows, err := h.msgStore.GroupMessagesWithReceipts()
	if err != nil {
		fmt.Printf("[RECEIPT] Repair skipped: %v\n", err)
		return
	}
	own := h.ownUsers()
	totals := map[string]int{}
	fixed := 0
	for _, row := range rows {
		if row.Status != "delivered" && row.Status != "read" {
			continue
		}
		total, ok := totals[row.ChatID]
		if !ok {
			if group, err := h.msgStore.GetGroupCache(row.ChatID); err == nil && group != nil {
				total = recipientCount(group, own)
			}
			totals[row.ChatID] = total
		}
		if total == 0 {
			continue
		}
		delivered, read, err := h.msgStore.CountReceipts(row.ChatID, row.ID, own)
		if err != nil {
			continue
		}
		want := groupStatusFor(delivered, read, total)
		if want == row.Status || (want == "read" && row.Status == "delivered") {
			continue
		}
		if err := h.msgStore.UpdateMessageStatus(row.ID, want); err != nil {
			continue
		}
		fixed++
		if h.httpServer != nil {
			h.httpServer.BroadcastMessage("message_status", map[string]interface{}{"id": row.ID, "status": want})
		}
	}
	if fixed > 0 {
		fmt.Printf("[RECEIPT] Corrected %d group message tick(s)\n", fixed)
	}
}

// recipientCount is how many members of the group are not us.
func recipientCount(group *repository.GroupCache, own map[string]bool) int {
	count := 0
	for _, p := range group.Participants {
		user := p.JID
		if i := strings.IndexByte(user, '@'); i >= 0 {
			user = user[:i]
		}
		if !own[user] {
			count++
		}
	}
	return count
}

// ownUsers returns the user parts of our phone-number and LID identities.
func (h *WhatsAppEventHandler) ownUsers() map[string]bool {
	users := map[string]bool{}
	if h.waClient == nil || h.waClient.CoreClient() == nil || h.waClient.CoreClient().Store == nil {
		return users
	}
	store := h.waClient.CoreClient().Store
	if store.ID != nil {
		users[store.ID.User] = true
	}
	if !store.LID.IsEmpty() {
		users[store.LID.User] = true
	}
	return users
}

// groupRecipientCount is how many members besides us a group message goes to.
func (h *WhatsAppEventHandler) groupRecipientCount(chatID string, own map[string]bool) int {
	group, err := h.msgStore.GetGroupCache(chatID)
	if err != nil || group == nil {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if h.waClient == nil {
			return 0
		}
		group = h.refreshGroupCache(ctx, chatID)
		if group == nil {
			return 0
		}
	}
	return recipientCount(group, own)
}

func (h *WhatsAppEventHandler) handleContact(evt *events.Contact) {
	if h.msgStore == nil || evt == nil || evt.Action == nil {
		return
	}
	name := strings.TrimSpace(evt.Action.GetFullName())
	if name == "" {
		name = strings.TrimSpace(evt.Action.GetFirstName())
	}
	if name == "" {
		name = strings.TrimSpace(evt.Action.GetUsername())
	}
	if name == "" {
		return
	}
	jids := []waTypes.JID{evt.JID.ToNonAD()}
	for _, raw := range []string{evt.Action.GetPnJID(), evt.Action.GetLidJID()} {
		if jid, err := waTypes.ParseJID(raw); err == nil && !jid.IsEmpty() {
			jids = append(jids, jid.ToNonAD())
		}
	}
	seen := make(map[string]struct{}, len(jids))
	for _, jid := range jids {
		if jid.IsEmpty() {
			continue
		}
		value := jid.String()
		if _, ok := seen[value]; ok {
			continue
		}
		seen[value] = struct{}{}
		if err := h.msgStore.UpdateContactName(value, name); err != nil {
			fmt.Printf("[CONTACT] Failed to save contact name for %s: %v\n", value, err)
		}
	}
}

// applyEdit stores an edit (keeping the replaced text in the history) and tells
// the clients. An empty text is ignored: it would wipe the message.
func (h *WhatsAppEventHandler) applyEdit(chatID, targetID, newContent string, editedAtMs int64) {
	if h.msgStore == nil || targetID == "" || newContent == "" {
		fmt.Printf("[EDIT] Nothing to apply (target=%q, text %d bytes)\n", targetID, len(newContent))
		return
	}
	extra, err := h.msgStore.ApplyEdit(targetID, newContent, editedAtMs)
	if err != nil {
		fmt.Printf("[EDIT] Failed to apply edit to %s: %v\n", targetID, err)
		return
	}
	fmt.Printf("[EDIT] Applied edit to %s\n", targetID)
	if chat, changed := h.msgStore.SyncChatPreview(targetID, newContent); changed {
		h.broadcastChatEvent("chat_update", chat, map[string]interface{}{"lastMsg": newContent})
	}
	if h.httpServer != nil {
		h.httpServer.BroadcastMessage("message_edited", map[string]interface{}{
			"chatId":  chatID,
			"id":      targetID,
			"content": newContent,
			"extra":   extra,
		})
	}
}

// handleProtocolChange applies "delete for everyone" and message edits. It
// runs before the duplicate check on purpose: these events refer to a message
// that is already stored, so they must never be dropped as duplicates.
func (h *WhatsAppEventHandler) handleProtocolChange(evt *events.Message) bool {
	chatID := evt.Info.Chat.String()
	if chatID == "status@broadcast" {
		return false
	}
	if evt.IsEdit || evt.Info.Edit == waTypes.EditAttributeMessageEdit {
		fmt.Printf("[EDIT] event id=%s chat=%s fromMe=%v isEdit=%v fields=%v\n",
			evt.Info.ID, chatID, evt.Info.IsFromMe, evt.IsEdit, populatedFields(evt.Message))
	}

	// Handle Protocol Messages (Edit/Revoke)
	if evt.Message.GetProtocolMessage() != nil {
		pm := evt.Message.GetProtocolMessage()
		fmt.Printf("[PROTO] type=%v target=%s chat=%s fromMe=%v edit=%q isEdit=%v\n",
			pm.GetType(), pm.GetKey().GetID(), chatID, evt.Info.IsFromMe, evt.Info.Edit, evt.IsEdit)
		// Clients know a chat by the id the list shows (phone number when the
		// LID is mapped), so broadcast that one.
		eventChatID := chatID
		if h.msgStore != nil {
			eventChatID = h.msgStore.ResolveChatID(chatID)
		}
		if isRevoke(pm) {
			// Deleted for everyone: keep the message, flag it.
			targetID := pm.GetKey().GetID()
			revokedAt := evt.Info.Timestamp.UnixMilli()
			if h.msgStore != nil {
				if stored, err := h.msgStore.MarkMessageRevoked(targetID, revokedAt); err != nil {
					fmt.Printf("[REVOKE] Failed to flag %s: %v\n", targetID, err)
				} else if !stored {
					fmt.Printf("[REVOKE] %s is not stored, nothing to flag\n", targetID)
				}
			}
			if h.httpServer != nil {
				h.httpServer.BroadcastMessage("message_revoked", map[string]interface{}{
					"chatId":    eventChatID,
					"id":        targetID,
					"revokedAt": revokedAt,
				})
			}
			return true
		} else if isEdit(pm) {
			h.applyEdit(eventChatID, pm.GetKey().GetID(), editedText(pm.GetEditedMessage()), pm.GetTimestampMS())
			return true
		} else if pm.GetType() == waProto.ProtocolMessage_EPHEMERAL_SETTING {
			h.applyDisappearingSetting(chatID, pm.GetEphemeralExpiration())
			return true
		}
	}

	// Newer clients send an edit as an encrypted payload instead of a
	// protocol message: decrypt it to get the new text.
	if secret := evt.Message.GetSecretEncryptedMessage(); secret != nil &&
		secret.GetSecretEncType() == waProto.SecretEncryptedMessage_MESSAGE_EDIT {
		eventChatID := chatID
		if h.msgStore != nil {
			eventChatID = h.msgStore.ResolveChatID(chatID)
		}
		var edited *waProto.Message
		if h.waClient != nil && h.waClient.CoreClient() != nil {
			var err error
			if edited, err = h.waClient.CoreClient().DecryptSecretEncryptedMessage(context.Background(), evt); err != nil {
				fmt.Printf("[EDIT] Failed to decrypt edit of %s: %v\n", secret.GetTargetMessageKey().GetID(), err)
				return true
			}
		}
		if editedText(edited) == "" {
			fmt.Printf("[EDIT] decrypted edit carries no text; fields=%v\n", populatedFields(edited))
		}
		h.applyEdit(eventChatID, secret.GetTargetMessageKey().GetID(), editedText(edited), evt.Info.Timestamp.UnixMilli())
		return true
	}
	return false
}

func (h *WhatsAppEventHandler) handleMessage(evt *events.Message) {
	if h.handleProtocolChange(evt) {
		return
	}

	// Linked-device echoes may follow messages already persisted by the send
	// handler. Ignore an existing ID, while allowing messages sent directly
	// from the paired phone to be stored through the normal chat path.
	if h.msgStore != nil && h.msgStore.HasMessage(evt.Info.ID) {
		fmt.Printf("[DEBUG] Skipping duplicate message: %s (chat=%s)\n", evt.Info.ID, evt.Info.Chat.String())
		return
	}

	// Extract JIDs
	var senderJID waTypes.JID
	if evt.Info.IsFromMe {
		senderJID = evt.Info.Sender.ToNonAD()
		if senderJID.IsEmpty() && h.waClient != nil && h.waClient.CoreClient().Store.ID != nil {
			senderJID = h.waClient.CoreClient().Store.ID.ToNonAD()
		}
	} else if evt.Info.IsGroup {
		senderJID = evt.Info.Sender.ToNonAD()
		// If sender is LID, try to resolve to PN JID
		if senderJID.Server == "lid" {
			alt := evt.Info.SenderAlt.ToNonAD()
			if !alt.IsEmpty() && alt.Server == "s.whatsapp.net" {
				senderJID = alt
			} else if h.msgStore != nil {
				resolved := h.msgStore.ResolveChatID(senderJID.String())
				if resolved != senderJID.String() {
					senderJID, _ = waTypes.ParseJID(resolved)
				}
			}
		}
	} else {
		senderJID = evt.Info.Chat.ToNonAD()
	}

	chatID := evt.Info.Chat.String()
	// Ignore WhatsApp Status updates
	if chatID == "status@broadcast" {
		return
	}

	senderName := evt.Info.PushName

	// If push name is missing, try to get from our contact store
	if senderName == "" && !evt.Info.IsFromMe && h.msgStore != nil {
		if storedName, err := h.msgStore.GetContactName(senderJID.String()); err == nil && storedName != "" {
			senderName = storedName
		}
	}

	// Update sender info in background
	if h.msgStore != nil && !evt.Info.IsFromMe {
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
			defer cancel()
			avatar, _ := h.waClient.GetProfilePictureInfo(ctx, senderJID.String())
			h.msgStore.SaveContact(&repository.Contact{
				ID:     senderJID.String(),
				Name:   senderName,
				JID:    senderJID.String(),
				Avatar: avatar,
			})
		}()
	}

	// Extract message text
	var messageText string
	isMedia := false
	if evt.Message.ExtendedTextMessage != nil && evt.Message.ExtendedTextMessage.Text != nil {
		messageText = *evt.Message.ExtendedTextMessage.Text
	} else if evt.Message.ImageMessage != nil && evt.Message.ImageMessage.Caption != nil {
		messageText = *evt.Message.ImageMessage.Caption
		isMedia = true
	} else if evt.Message.VideoMessage != nil && evt.Message.VideoMessage.Caption != nil {
		messageText = *evt.Message.VideoMessage.Caption
		isMedia = true
	} else if evt.Message.DocumentMessage != nil && evt.Message.DocumentMessage.Caption != nil {
		messageText = *evt.Message.DocumentMessage.Caption
		isMedia = true
	} else if evt.Message.ImageMessage != nil || evt.Message.VideoMessage != nil || evt.Message.DocumentMessage != nil || evt.Message.StickerMessage != nil || evt.Message.AudioMessage != nil || evt.Message.GetAudioStickerMessage().GetMessage() != nil {
		isMedia = true
		messageText = evt.Message.GetConversation()
	} else if btnText := extractButtonReplyText(evt.Message); btnText != "" {
		messageText = btnText
	} else {
		messageText = evt.Message.GetConversation()
	}

	// 0. Filter out empty messages that are not media and carry no other
	// renderable payload (polls, locations, contacts, view-once wraps).
	hasPayload := isMedia ||
		pollCreation(evt.Message) != nil ||
		evt.Message.GetLocationMessage() != nil ||
		evt.Message.GetLiveLocationMessage() != nil ||
		evt.Message.GetContactMessage() != nil ||
		evt.Message.GetContactsArrayMessage() != nil ||
		evt.Message.GetViewOnceMessage().GetMessage() != nil ||
		evt.Message.GetViewOnceMessageV2().GetMessage() != nil ||
		evt.Message.GetViewOnceMessageV2Extension().GetMessage() != nil ||
		evt.Message.GetAlbumMessage() != nil ||
		evt.Message.GetInteractiveMessage() != nil
	if messageText == "" && !hasPayload {
		fmt.Printf("[DEBUG] Skipping empty message: %s (chat=%s) fields=%s\n", evt.Info.ID, evt.Info.Chat.String(), messageFieldNames(evt.Message))
		return
	}

	// Determine what name to show in the Sidebar
	displayChatName := ""
	if !evt.Info.IsGroup {
		if evt.Info.IsFromMe {
			peerJID := evt.Info.Chat.ToNonAD()
			if h.msgStore != nil {
				displayChatName, _ = h.msgStore.GetContactName(peerJID.String())
			}
			if displayChatName == "" {
				displayChatName = peerJID.User
			}
		} else {
			displayChatName = senderName
		}
		if displayChatName == "" {
			displayChatName = senderJID.User
		}
	}

	// 1. Show message immediately
	h.showMessage(evt, senderJID, messageText, chatID, displayChatName, senderName)
	fmt.Printf("[MSG] Logged message: [%s] from=%s name=%s\n", chatID, senderJID.String(), senderName)

	// 2. Update group name/avatar in background if it's a group
	if evt.Info.IsGroup {
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
			defer cancel()
			groupInfo, err := h.waClient.GetGroupInfo(ctx, chatID)
			if err == nil && groupInfo != nil {
				avatarURL, _ := h.waClient.GetProfilePictureInfo(ctx, chatID)
				if h.msgStore != nil {
					if groupInfo.Name != "" {
						h.msgStore.UpdateChatName(chatID, groupInfo.Name)
					}
					if avatarURL != "" {
						h.msgStore.UpdateChatAvatar(chatID, avatarURL)
					}

					if h.httpServer != nil {
						h.httpServer.BroadcastMessage("chat_name_update", map[string]interface{}{
							"chatId": chatID,
							"name":   groupInfo.Name,
							"avatar": avatarURL,
						})
					}
				}
			}
		}()
	} else {
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
			defer cancel()
			avatarURL, err := h.waClient.GetProfilePictureInfo(ctx, chatID)
			if err == nil && avatarURL != "" && h.msgStore != nil {
				h.msgStore.UpdateChatAvatar(chatID, avatarURL)
			}
		}()
	}

	// Dispatch to AI companion (fire-and-forget)
	if !evt.Info.IsFromMe && h.aiClient != nil && messageText != "" {
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
			defer cancel()
			h.aiClient.Dispatch(ctx, chatID, senderJID.String(), senderName, messageText, evt.Info.ID, evt.Info.IsGroup)
		}()
	}

	// --- LOGIC BOT (RUN IN BACKGROUND WITH FILTERS) ---
	if evt.Info.IsFromMe {
		return
	}
	go func() {
		defer func() {
			if r := recover(); r != nil {
				fmt.Printf("[PANIC] Panic in bot logic: %v\n", r)
			}
		}()

		if senderJID.UserInt() == 13135550002 {
			return
		}

		msgTime := evt.Info.Timestamp
		now := time.Now()
		if now.Sub(msgTime) > 1*time.Minute {
			return
		}

		ctx := context.Background()
		h.processCommand(ctx, evt, senderJID, messageText, chatID)
	}()
}

func (h *WhatsAppEventHandler) showMessage(evt *events.Message, senderJID waTypes.JID, messageText, chatID, chatName, senderName string) {
	fmt.Printf("[DEBUG] showMessage called: msgID=%s, IsFromMe=%v, chat=%s\n", evt.Info.ID, evt.Info.IsFromMe, chatID)
	ctx := context.Background()

	if h.msgStore != nil {
		msgType := "text"
		var mediaURL string
		var content string
		var extra repository.MessageExtra

		// View-once media and audio stickers are wrapped in FutureProofMessage;
		// unwrap them so the regular media branches below handle the inner payload.
		payload := evt.Message
		if inner := payload.GetViewOnceMessageV2().GetMessage(); inner != nil {
			payload = inner
			extra.ViewOnce = &repository.ViewOnceMeta{MediaType: "image", Viewed: false}
		} else if inner := payload.GetViewOnceMessageV2Extension().GetMessage(); inner != nil {
			payload = inner
			extra.ViewOnce = &repository.ViewOnceMeta{MediaType: "image", Viewed: false}
		} else if inner := payload.GetViewOnceMessage().GetMessage(); inner != nil {
			payload = inner
			extra.ViewOnce = &repository.ViewOnceMeta{MediaType: "image", Viewed: false}
		} else if inner := payload.GetAudioStickerMessage().GetMessage(); inner != nil {
			payload = inner
		}

		forwarded := false
		if ci := getContextInfo(payload); ci != nil {
			forwarded = ci.GetIsForwarded()
			if len(ci.GetMentionedJID()) > 0 {
				extra.Mentions = append([]string(nil), ci.GetMentionedJID()...)
			}
			// A message sent under a disappearing timer is kept; we only note
			// when phones drop it. It also tells us the chat's current timer.
			if secs := ci.GetExpiration(); secs > 0 {
				extra.Disappearing = &repository.DisappearingMeta{
					Seconds:   secs,
					ExpiresAt: evt.Info.Timestamp.UnixMilli() + int64(secs)*1000,
				}
				// Only fresh messages: a delayed older one must not undo a
				// timer that was switched off since.
				if !evt.Info.IsFromMe && time.Since(evt.Info.Timestamp) < 10*time.Minute {
					h.applyDisappearingSetting(chatID, secs)
				}
			}
			// A reply to a status quotes a message that is not in this chat.
			if ci.GetRemoteJID() == waTypes.StatusBroadcastJID.String() && ci.GetStanzaID() != "" {
				if entry, err := h.msgStore.GetStatusByID(ci.GetStanzaID()); err == nil {
					extra.StatusReply = repository.NewStatusReplyMeta(entry)
				} else {
					extra.StatusReply = &repository.StatusReplyMeta{StatusID: ci.GetStanzaID(), Sender: ci.GetParticipant()}
				}
			}
		}

		// Child media belonging to a MEDIA_ALBUM parent is folded into the
		// parent album row instead of creating a standalone media bubble.
		if assoc := evt.Message.GetMessageContextInfo().GetMessageAssociation(); assoc != nil && assoc.GetAssociationType() == waProto.MessageAssociation_MEDIA_ALBUM {
			if parentKey := assoc.GetParentMessageKey(); parentKey != nil && parentKey.GetID() != "" {
				if h.handleAlbumChildMedia(ctx, evt, senderJID, chatID, chatName, senderName, parentKey.GetID()) {
					return
				}
			}
		}

		if payload.GetImageMessage() != nil {
			msgType = "image"
			img := payload.GetImageMessage()
			if extra.ViewOnce != nil {
				extra.ViewOnce.MediaType = "image"
			}
			msg := &entity.Message{
				VMessage:  payload,
				Timestamp: evt.Info.Timestamp,
				IsGroup:   evt.Info.IsGroup,
				SenderJID: senderJID.String(),
			}

			data, _, err := h.waClient.DownloadMedia(ctx, msg)
			if err == nil && len(data) > 0 {
				ext := ".jpg"
				if img.GetMimetype() == "image/png" {
					ext = ".png"
				} else if img.GetMimetype() == "image/webp" {
					ext = ".webp"
				}
				safeJID := strings.ReplaceAll(senderJID.String(), "@", "_")
				safeJID = strings.ReplaceAll(safeJID, ".", "_")
				filename := fmt.Sprintf("img_%d_%s%s", time.Now().UnixMilli(), safeJID, ext)

				if _, err := h.storage.Save(ctx, filename, bytes.NewReader(data)); err == nil {
					mediaURL = fmt.Sprintf("/media/%s", filename)
				}
				content = img.GetCaption()
			} else {
				content = img.GetCaption()
				if content == "" {
					content = "[Image]"
				}
			}
		} else if payload.GetStickerMessage() != nil {
			msgType = "sticker"
			sticker := payload.GetStickerMessage()
			msg := &entity.Message{
				VMessage:  payload,
				Timestamp: evt.Info.Timestamp,
				IsGroup:   evt.Info.IsGroup,
				SenderJID: senderJID.String(),
			}

			stamp := time.Now().UnixMilli()
			safeSender := strings.ReplaceAll(senderJID.String(), "@", "_")
			data, _, err := h.waClient.DownloadMedia(ctx, msg)
			if err == nil && len(data) > 0 {
				filename := fmt.Sprintf("sticker_%d_%s.webp", stamp, safeSender)

				if _, err := h.storage.Save(ctx, filename, bytes.NewReader(data)); err == nil {
					mediaURL = fmt.Sprintf("/media/%s", filename)
				}
			}
			if audioMsg := sticker.GetAudioMessage(); audioMsg != nil {
				extra.StickerAudioDuration = audioMsg.GetSeconds()
				audioData, aErr := h.waClient.DownloadAudioMessage(ctx, audioMsg)
				if aErr == nil && len(audioData) > 0 {
					ext := ".ogg"
					if strings.Contains(audioMsg.GetMimetype(), "mpeg") || strings.Contains(audioMsg.GetMimetype(), "mp3") {
						ext = ".mp3"
					} else if strings.Contains(audioMsg.GetMimetype(), "mp4") || strings.Contains(audioMsg.GetMimetype(), "aac") {
						ext = ".m4a"
					}
					audioFile := fmt.Sprintf("sticker_audio_%d_%s%s", stamp, strings.ReplaceAll(safeSender, ".", "_"), ext)
					if _, sErr := h.storage.Save(ctx, audioFile, bytes.NewReader(audioData)); sErr == nil {
						extra.StickerAudioURL = fmt.Sprintf("/media/%s", audioFile)
					}
				}
				if extra.StickerAudioURL == "" {
					extra.StickerAudioURL = onDemandStickerAudioURL(chatID, evt.Info.ID)
				}
			}
			content = "[Sticker]"
		} else if payload.GetVideoMessage() != nil {
			vid := payload.GetVideoMessage()
			if extra.ViewOnce != nil {
				extra.ViewOnce.MediaType = "video"
			}
			if vid.GetGifPlayback() {
				// WhatsApp represents GIFs as silent MP4 videos with the
				// gifPlayback flag set.
				msgType = "gif"
				extra.GIF = true
				content = vid.GetCaption()
				if content == "" {
					content = "[GIF]"
				}
			} else {
				msgType = "video"
				content = vid.GetCaption()
				if content == "" {
					content = "[Video]"
				}
			}
			safeJID := strings.NewReplacer("@", "_", ".", "_").Replace(senderJID.String())
			stamp := time.Now().UnixMilli()
			if thumb := vid.GetJPEGThumbnail(); len(thumb) > 0 {
				name := fmt.Sprintf("vidthumb_%d_%s.jpg", stamp, safeJID)
				if _, err := h.storage.Save(ctx, name, bytes.NewReader(thumb)); err == nil {
					extra.Thumbnail = "/media/" + name
				}
			}
			// The video itself is fetched when it is opened (see below), so a
			// large one does not hold the message back.
		} else if payload.GetDocumentMessage() != nil {
			msgType = "document"
			doc := payload.GetDocumentMessage()
			msg := &entity.Message{
				VMessage:  payload,
				Timestamp: evt.Info.Timestamp,
				IsGroup:   evt.Info.IsGroup,
				SenderJID: senderJID.String(),
			}

			data, _, err := h.waClient.DownloadMedia(ctx, msg)
			if err == nil && len(data) > 0 {
				ext := filepath.Ext(doc.GetFileName())
				if ext == "" {
					ext = ".bin"
				}
				safeJID := strings.ReplaceAll(senderJID.String(), "@", "_")
				safeJID = strings.ReplaceAll(safeJID, ".", "_")
				filename := fmt.Sprintf("doc_%d_%s%s", time.Now().UnixMilli(), safeJID, ext)

				if _, err := h.storage.Save(ctx, filename, bytes.NewReader(data)); err == nil {
					mediaURL = fmt.Sprintf("/media/%s", filename)
				}
				content = doc.GetFileName()
				if content == "" {
					content = doc.GetTitle()
				}
			} else {
				content = doc.GetTitle()
				if content == "" {
					content = "[Document]"
				}
			}
		} else if payload.GetAudioMessage() != nil {
			audio := payload.GetAudioMessage()
			if audio.GetPTT() {
				msgType = "ptt"
			} else {
				msgType = "audio"
			}
			msg := &entity.Message{
				VMessage:  payload,
				Timestamp: evt.Info.Timestamp,
				IsGroup:   evt.Info.IsGroup,
				SenderJID: senderJID.String(),
			}

			data, _, err := h.waClient.DownloadMedia(ctx, msg)
			if err == nil && len(data) > 0 {
				ext := ".ogg"
				switch audio.GetMimetype() {
				case "audio/mpeg":
					ext = ".mp3"
				case "audio/mp4":
					ext = ".m4a"
				case "audio/opus":
					ext = ".opus"
				case "audio/wav":
					ext = ".wav"
				case "audio/webm":
					ext = ".webm"
				}
				safeJID := strings.ReplaceAll(senderJID.String(), "@", "_")
				safeJID = strings.ReplaceAll(safeJID, ".", "_")
				filename := fmt.Sprintf("audio_%d_%s%s", time.Now().UnixMilli(), safeJID, ext)

				if _, err := h.storage.Save(ctx, filename, bytes.NewReader(data)); err == nil {
					mediaURL = fmt.Sprintf("/media/%s", filename)
				}
			}
			content = "[Audio]"
			if audio.GetPTT() {
				content = "[Voice Message]"
			}
		} else if loc := payload.GetLocationMessage(); loc != nil {
			msgType = "location"
			extra.Location = &repository.LocationMeta{
				Latitude:  loc.GetDegreesLatitude(),
				Longitude: loc.GetDegreesLongitude(),
				Name:      loc.GetName(),
				Address:   loc.GetAddress(),
			}
			content = strings.TrimSpace(loc.GetName() + " " + loc.GetAddress())
			if content == "" {
				content = "[Lokasi]"
			}
			if thumb := loc.GetJPEGThumbnail(); len(thumb) > 0 {
				if url := h.savePreviewBytes(ctx, thumb); url != "" {
					extra.Location.ThumbnailURL = url
				}
			}
		} else if ll := payload.GetLiveLocationMessage(); ll != nil {
			msgType = "location"
			extra.Location = &repository.LocationMeta{
				Latitude:  ll.GetDegreesLatitude(),
				Longitude: ll.GetDegreesLongitude(),
				Live:      true,
			}
			content = "[Lokasi Langsung]"
			if caption := ll.GetCaption(); caption != "" {
				content = caption
			}
			if thumb := ll.GetJPEGThumbnail(); len(thumb) > 0 {
				if url := h.savePreviewBytes(ctx, thumb); url != "" {
					extra.Location.ThumbnailURL = url
				}
			}
		} else if cm := payload.GetContactMessage(); cm != nil {
			msgType = "contact"
			extra.Contact = &repository.ContactMeta{
				DisplayName: cm.GetDisplayName(),
				Contacts: []repository.ContactEntry{{
					DisplayName: cm.GetDisplayName(),
					VCard:       cm.GetVcard(),
				}},
			}
			content = cm.GetDisplayName()
			if content == "" {
				content = "[Kontak]"
			}
		} else if ca := payload.GetContactsArrayMessage(); ca != nil {
			msgType = "contact"
			entries := make([]repository.ContactEntry, 0, len(ca.GetContacts()))
			for _, c := range ca.GetContacts() {
				entries = append(entries, repository.ContactEntry{
					DisplayName: c.GetDisplayName(),
					VCard:       c.GetVcard(),
				})
			}
			extra.Contact = &repository.ContactMeta{
				DisplayName: ca.GetDisplayName(),
				Contacts:    entries,
			}
			content = fmt.Sprintf("%s (%d kontak)", ca.GetDisplayName(), len(entries))
		} else if poll := pollCreation(payload); poll != nil {
			msgType = "poll"
			options := make([]repository.PollOption, 0, len(poll.GetOptions()))
			for _, o := range poll.GetOptions() {
				options = append(options, repository.PollOption{Name: o.GetOptionName()})
			}
			extra.Poll = &repository.PollMeta{
				Question:    poll.GetName(),
				Options:     options,
				MultiSelect: poll.GetSelectableOptionsCount() > 1,
				Votes:       map[string][]string{},
			}
			content = "📊 " + poll.GetName()
		} else if payload.GetAlbumMessage() != nil {
			msgType = "album"
			extra.Album = &repository.AlbumMeta{Items: []repository.AlbumItemMeta{}}
			content = "[Album]"
		} else if im := payload.GetInteractiveMessage(); im != nil {
			msgType = "interactive"
			extra.Interactive = h.parseInteractiveMessage(ctx, evt.Info.Timestamp, evt.Info.IsGroup, senderJID, im)
			if extra.Interactive != nil && strings.TrimSpace(extra.Interactive.Body) != "" {
				content = extra.Interactive.Body
			} else {
				content = "[Interactive]"
			}
		} else {
			if btnDisplay := h.resolveButtonReplyDisplayText(payload); btnDisplay != "" {
				content = btnDisplay
			} else {
				content = messageText
			}
			if et := payload.GetExtendedTextMessage(); et != nil {
				if preview := h.extractLinkPreview(ctx, et); preview != nil {
					extra.LinkPreview = preview
				}
			}
		}

		from := senderJID.String()
		to := "me"
		status := "received"
		if evt.Info.IsFromMe {
			from = "me"
			to = chatID
			status = "sent"
		}
		msg := &repository.Message{
			ID:          evt.Info.ID,
			ChatID:      chatID,
			From:        from,
			To:          to,
			Content:     content,
			Timestamp:   evt.Info.Timestamp.UnixMilli(),
			Status:      status,
			Type:        msgType,
			MediaURL:    mediaURL,
			IsAutomatic: false,
			SenderName:  senderName,
			ChatName:    chatName,
			Forwarded:   forwarded,
			ReplyToID: func() string {
				ctxInfo := getContextInfo(payload)
				if ctxInfo != nil {
					return ctxInfo.GetStanzaID()
				}
				return ""
			}(),
		}
		if extra.Poll != nil || extra.Location != nil || extra.Contact != nil || extra.ViewOnce != nil || extra.GIF || extra.LinkPreview != nil || len(extra.Mentions) > 0 || extra.Disappearing != nil || extra.StatusReply != nil || extra.Thumbnail != "" || extra.StickerAudioURL != "" || extra.Album != nil || extra.Interactive != nil {
			msg.Extra = &extra
		}
		// Keep the serialized original proto for lossless forwarding.
		if raw, err := proto.Marshal(evt.Message); err == nil {
			msg.RawProto = raw
		}
		// Media keeps what downloading its file needs. A file not stored now
		// (a video, or a failed download) is fetched when it is first opened,
		// or by the media download in Settings.
		if slices.Contains(repository.MediaTypes, msg.Type) {
			if raw, err := mediaDescriptor(evt.Info.Chat, evt.Info.Sender, evt.Info.IsFromMe, evt.Info.ID, evt.Info.Timestamp, evt.Message); err == nil {
				msg.RawWeb = raw
				if msg.MediaURL == "" {
					msg.MediaURL = onDemandMediaURL(msg.ChatID, msg.ID)
				}
			}
		}

		if h.httpServer != nil {
			h.httpServer.SaveAndBroadcastMessage(msg)
		} else {
			h.msgStore.SaveMessage(msg)
		}
		if !evt.Info.IsFromMe {
			h.unarchiveOnIncoming(chatID)
		}
	}
}

// savePreviewBytes persists a sender-supplied thumbnail (JPEG bytes) to local
// storage and returns its /media URL, or "" on failure.
func (h *WhatsAppEventHandler) savePreviewBytes(ctx context.Context, thumb []byte) string {
	filename := fmt.Sprintf("preview_%d.jpg", time.Now().UnixNano())
	if _, err := h.storage.Save(ctx, filename, bytes.NewReader(thumb)); err != nil {
		return ""
	}
	return fmt.Sprintf("/media/%s", filename)
}

// extractLinkPreview reads the link preview metadata a sender attached to an
// ExtendedTextMessage (title/description/thumbnail) and materializes the
// thumbnail into local storage.
func (h *WhatsAppEventHandler) extractLinkPreview(ctx context.Context, et *waProto.ExtendedTextMessage) *repository.LinkPreviewMeta {
	url := et.GetMatchedText()
	if url == "" {
		url = whatsappInfra.FirstURLInText(et.GetText())
	}
	if url == "" {
		return nil
	}
	meta := &repository.LinkPreviewMeta{
		URL:         url,
		Title:       et.GetTitle(),
		Description: et.GetDescription(),
	}
	if thumb := et.GetJPEGThumbnail(); len(thumb) > 0 {
		meta.ThumbnailURL = h.savePreviewBytes(ctx, thumb)
	}
	return meta
}

// handleReaction applies an incoming ReactionMessage (from anyone, including
// echoes of our own reactions sent from the phone) onto the stored message
// and broadcasts the updated reaction list.
func (h *WhatsAppEventHandler) handleReaction(evt *events.Message, rm *waProto.ReactionMessage) {
	if h.msgStore == nil {
		return
	}
	targetID := rm.GetKey().GetID()
	if targetID == "" {
		return
	}

	reactor := evt.Info.Sender.ToNonAD()
	if reactor.Server != waTypes.DefaultUserServer {
		if alt := evt.Info.SenderAlt.ToNonAD(); !alt.IsEmpty() && alt.Server == waTypes.DefaultUserServer {
			reactor = alt
		} else if resolved := h.msgStore.ResolveChatID(reactor.String()); resolved != reactor.String() {
			reactor, _ = waTypes.ParseJID(resolved)
		}
	}

	senderID := reactor.String()
	if evt.Info.IsFromMe {
		senderID = "me"
	}

	stored, err := h.msgStore.GetMessageByID(targetID)
	if err != nil {
		fmt.Printf("[REACTION] Target message %s not found: %v\n", targetID, err)
		return
	}

	reactions := repository.ApplyReaction(stored.Reactions, senderID, rm.GetText())
	if err := h.msgStore.UpdateMessageReactions(targetID, reactions); err != nil {
		fmt.Printf("[REACTION] Failed to persist: %v\n", err)
		return
	}

	if h.httpServer != nil {
		h.httpServer.BroadcastMessage("message_reaction", map[string]interface{}{
			"chatId":    h.msgStore.ResolveChatID(stored.ChatID),
			"id":        targetID,
			"reactions": reactions,
		})
	}
	fmt.Printf("[REACTION] %s -> %q on %s\n", senderID, rm.GetText(), targetID)
}

// handlePollUpdate decrypts an incoming poll vote, maps the selected option
// hashes back to names, and stores/broadcasts the updated tally.
func (h *WhatsAppEventHandler) handlePollUpdate(evt *events.Message) {
	if h.msgStore == nil {
		return
	}
	pu := evt.Message.GetPollUpdateMessage()
	pollID := pu.GetPollCreationMessageKey().GetID()
	if pollID == "" {
		return
	}

	stored, err := h.msgStore.GetMessageByID(pollID)
	if err != nil || stored.Extra == nil || stored.Extra.Poll == nil {
		fmt.Printf("[POLL] Vote for unknown poll %s: %v\n", pollID, err)
		return
	}

	vote, err := h.waClient.CoreClient().DecryptPollVote(context.Background(), evt)
	if err != nil {
		fmt.Printf("[POLL] Failed to decrypt vote: %v\n", err)
		return
	}

	optionNames := make([]string, len(stored.Extra.Poll.Options))
	for i, o := range stored.Extra.Poll.Options {
		optionNames[i] = o.Name
	}
	hashes := whatsmeow.HashPollOptions(optionNames)
	selected := make([]string, 0, len(vote.GetSelectedOptions()))
	for _, selHash := range vote.GetSelectedOptions() {
		for i, h2 := range hashes {
			if bytes.Equal(h2, selHash) {
				selected = append(selected, optionNames[i])
			}
		}
	}

	voter := evt.Info.Sender.ToNonAD().String()
	if evt.Info.IsFromMe {
		voter = "me"
	}
	if stored.Extra.Poll.Votes == nil {
		stored.Extra.Poll.Votes = map[string][]string{}
	}
	if len(selected) == 0 {
		delete(stored.Extra.Poll.Votes, voter)
	} else {
		stored.Extra.Poll.Votes[voter] = selected
	}

	if err := h.msgStore.UpdateMessageExtra(pollID, stored.Extra); err != nil {
		fmt.Printf("[POLL] Failed to persist vote: %v\n", err)
		return
	}
	if h.httpServer != nil {
		h.httpServer.BroadcastMessage("poll_update", map[string]interface{}{
			"chatId": h.msgStore.ResolveChatID(stored.ChatID),
			"id":     pollID,
			"extra":  stored.Extra,
		})
	}
	fmt.Printf("[POLL] %s voted %v on %s\n", voter, selected, pollID)
}

func (h *WhatsAppEventHandler) processCommand(ctx context.Context, evt *events.Message, senderJID waTypes.JID, messageText, chatID string) {
	msgType := "text"
	mediaURL := ""
	fileName := ""

	payload := evt.Message
	if inner := payload.GetAudioStickerMessage().GetMessage(); inner != nil {
		payload = inner
	}

	if payload.GetStickerMessage() != nil {
		msgType = "sticker"
	} else if payload.GetImageMessage() != nil {
		msgType = "image"
	} else if payload.GetVideoMessage() != nil {
		msgType = "video"
	} else if doc := payload.GetDocumentMessage(); doc != nil {
		msgType = "document"
		fileName = strings.TrimSpace(doc.GetFileName())
		if fileName == "" {
			fileName = strings.TrimSpace(doc.GetTitle())
		}
	} else if payload.GetAudioMessage() != nil {
		if payload.GetAudioMessage().GetPTT() {
			msgType = "ptt"
		} else {
			msgType = "audio"
		}
	}

	if h.msgStore != nil && evt.Info.ID != "" {
		if stored, err := h.msgStore.GetMessageByID(evt.Info.ID); err == nil && stored != nil {
			if stored.MediaURL != "" {
				mediaURL = stored.MediaURL
			}
			if stored.Type != "" && msgType == "text" {
				msgType = stored.Type
			}
		}
	}

	replyToID := ""
	if ci := getContextInfo(payload); ci != nil {
		replyToID = strings.TrimSpace(ci.GetStanzaID())
	}
	var quoted *entity.QuotedMessage
	if replyToID != "" && h.msgStore != nil {
		if qMsg, err := h.msgStore.GetMessageByID(replyToID); err == nil && qMsg != nil {
			qFileName := ""
			if qMsg.Type == "document" && strings.TrimSpace(qMsg.Content) != "" && qMsg.Content != "[Document]" {
				qFileName = strings.TrimSpace(qMsg.Content)
			}
			quoted = &entity.QuotedMessage{
				ID:        qMsg.ID,
				SenderJID: qMsg.From,
				Text:      qMsg.Content,
				Type:      qMsg.Type,
				MediaURL:  qMsg.MediaURL,
				FileName:  qFileName,
			}
		}
	}

	msg := &entity.Message{
		ID:         evt.Info.ID,
		ChatID:     chatID,
		Text:       messageText,
		Type:       msgType,
		MediaURL:   mediaURL,
		FileName:   fileName,
		ReplyToID:  replyToID,
		Quoted:     quoted,
		VMessage:   evt.Message,
		Timestamp:  evt.Info.Timestamp,
		IsGroup:    evt.Info.IsGroup,
		SenderJID:  senderJID.String(),
		SenderLID:  evt.Info.Sender.ToNonAD().String(),
		SenderName: evt.Info.PushName,
	}

	// Try to get actual LID if available
	if evt.Info.Sender.Server == waTypes.MessengerServer {
		msg.SenderLID = evt.Info.Sender.String()
	}

	// Check Lua Triggers
	if h.luaService != nil {
		matched, err := h.luaService.ExecuteTriggers(ctx, msg)
		if err != nil {
			fmt.Printf("[LUA] Failed to execute triggers for chat=%s msg=%s: %v\n", chatID, evt.Info.ID, err)
		} else if matched {
			fmt.Printf("[LUA] Lua Trigger Matched for: %s\n", messageText)
			return
		}
	}

	// Unknown Command Fallback (Optional)
	if strings.HasPrefix(messageText, "!") && !evt.Info.IsGroup {
		// h.waClient.SendMessageToJID(ctx, senderJID, "Unknown Command. Please use triggers configured in Dashboard.", true)
	}
}

type HandlerUseCaseInterface interface {
	HandleCancel(senderJID string)
}

type WhatsAppService struct {
	waClient *whatsappInfra.WhatsAppClient
	config   repository.ConfigRepository
}

func NewWhatsAppService(waClient *whatsappInfra.WhatsAppClient, config repository.ConfigRepository) *WhatsAppService {
	return &WhatsAppService{
		waClient: waClient,
		config:   config,
	}
}

func (h *WhatsAppEventHandler) isFromAllowedGroups(vInfo *waTypes.MessageInfo) bool {
	adminGroups := strings.Split(os.Getenv("ADMIN_GROUPS_JID"), ",")
	groupJID := vInfo.Chat.String()
	for _, allowedGroup := range adminGroups {
		if strings.EqualFold(strings.TrimSpace(allowedGroup), groupJID) {
			return true
		}
	}
	return false
}

func getContextInfo(msg *waProto.Message) *waProto.ContextInfo {
	if msg == nil {
		return nil
	}
	if msg.ExtendedTextMessage != nil {
		return msg.ExtendedTextMessage.ContextInfo
	}
	if msg.ImageMessage != nil {
		return msg.ImageMessage.ContextInfo
	}
	if msg.VideoMessage != nil {
		return msg.VideoMessage.ContextInfo
	}
	if msg.AudioMessage != nil {
		return msg.AudioMessage.ContextInfo
	}
	if msg.DocumentMessage != nil {
		return msg.DocumentMessage.ContextInfo
	}
	if msg.StickerMessage != nil {
		return msg.StickerMessage.ContextInfo
	}
	if inner := msg.GetAudioStickerMessage().GetMessage(); inner != nil && inner.StickerMessage != nil {
		return inner.StickerMessage.ContextInfo
	}
	if msg.ContactMessage != nil {
		return msg.ContactMessage.ContextInfo
	}
	if msg.ContactsArrayMessage != nil {
		return msg.ContactsArrayMessage.ContextInfo
	}
	if msg.ListMessage != nil {
		return msg.ListMessage.ContextInfo
	}
	if msg.ButtonsMessage != nil {
		return msg.ButtonsMessage.ContextInfo
	}
	if msg.TemplateMessage != nil {
		return msg.TemplateMessage.ContextInfo
	}
	if msg.TemplateButtonReplyMessage != nil {
		return msg.TemplateButtonReplyMessage.ContextInfo
	}
	if msg.ButtonsResponseMessage != nil {
		return msg.ButtonsResponseMessage.ContextInfo
	}
	if msg.ListResponseMessage != nil {
		return msg.ListResponseMessage.ContextInfo
	}
	if msg.InteractiveResponseMessage != nil {
		return msg.InteractiveResponseMessage.ContextInfo
	}
	if msg.InteractiveMessage != nil {
		return msg.InteractiveMessage.ContextInfo
	}
	return nil
}

// handleStatusMessage stores an incoming status (story) update: media is
// downloaded to local storage where possible, then a status_new event is
// broadcast.
func (h *WhatsAppEventHandler) handleStatusMessage(evt *events.Message) {
	if h.msgStore == nil {
		return
	}
	sender := evt.Info.Sender.ToNonAD()
	if sender.Server != waTypes.DefaultUserServer {
		if alt := evt.Info.SenderAlt.ToNonAD(); !alt.IsEmpty() && alt.Server == waTypes.DefaultUserServer {
			sender = alt
		}
	}

	entry := &repository.StatusEntry{
		ID:        evt.Info.ID,
		Sender:    sender.String(),
		Timestamp: evt.Info.Timestamp.UnixMilli(),
		ExpiresAt: evt.Info.Timestamp.Add(24 * time.Hour).UnixMilli(),
		Type:      "text",
	}

	msg := evt.Message
	// Statuses may be wrapped (view-once style); unwrap for rendering.
	if inner := msg.GetViewOnceMessageV2().GetMessage(); inner != nil {
		msg = inner
	}

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	switch {
	case msg.GetExtendedTextMessage() != nil:
		entry.Content = msg.GetExtendedTextMessage().GetText()
	case msg.GetConversation() != "":
		entry.Content = msg.GetConversation()
	case msg.GetImageMessage() != nil:
		entry.Type = "image"
		entry.Content = msg.GetImageMessage().GetCaption()
		data, err := h.waClient.CoreClient().Download(ctx, msg.GetImageMessage())
		if err == nil && len(data) > 0 {
			filename := fmt.Sprintf("status_%d_%s.jpg", time.Now().UnixMilli(), strings.ReplaceAll(sender.String(), "@", "_"))
			if _, serr := h.storage.Save(ctx, filename, bytes.NewReader(data)); serr == nil {
				entry.MediaURL = "/media/" + filename
			}
		}
	case msg.GetVideoMessage() != nil:
		entry.Type = "video"
		entry.Content = msg.GetVideoMessage().GetCaption()
	case msg.GetAudioMessage() != nil:
		entry.Type = "audio"
	}
	if entry.Type == "text" && strings.TrimSpace(entry.Content) == "" {
		return // unsupported/empty status
	}

	if raw, err := proto.Marshal(evt.Message); err == nil {
		h.msgStore.SaveStatus(entry, raw)
	} else {
		h.msgStore.SaveStatus(entry, nil)
	}

	if h.httpServer != nil {
		h.httpServer.BroadcastMessage("status_new", map[string]interface{}{
			"sender": h.msgStore.ResolveChatID(entry.Sender),
			"id":     entry.ID,
		})
	}
	fmt.Printf("[STATUS] Stored %s from %s (type=%s)", entry.ID, entry.Sender, entry.Type)
}

// handleChannelMessage broadcasts an incoming channel post to clients.
func (h *WhatsAppEventHandler) handleChannelMessage(evt *events.Message) {
	if h.httpServer == nil {
		return
	}
	msg := whatsappInfra.ChannelMessageFromEvent(evt.Info.ID, evt.Info.Timestamp, evt.Message)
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
	msgs := make([]*whatsappInfra.ChannelMessage, 0, len(evt.Messages))
	for _, m := range evt.Messages {
		msgs = append(msgs, whatsappInfra.ChannelMessageFromRaw(m))
	}
	h.httpServer.BroadcastMessage("channel_update", map[string]interface{}{
		"channelId": evt.JID.String(),
		"messages":  msgs,
	})
}

// lidToPhone maps a @lid JID to the phone JID the app files the chat under.
func (h *WhatsAppEventHandler) lidToPhone(jid string) string {
	if !strings.HasSuffix(jid, "@lid") || h.waClient == nil {
		return jid
	}
	core := h.waClient.CoreClient()
	if core == nil || core.Store == nil || core.Store.LIDs == nil {
		return jid
	}
	parsed, err := waTypes.ParseJID(jid)
	if err != nil {
		return jid
	}
	phone, err := core.Store.LIDs.GetPNForLID(context.Background(), parsed)
	if err != nil || phone.IsEmpty() {
		return jid
	}
	if h.msgStore != nil {
		_ = h.msgStore.SaveLIDMapping(parsed.ToNonAD().String(), phone.ToNonAD().String())
	}
	return phone.ToNonAD().String()
}

// handleChatPresence broadcasts incoming typing/recording indicators.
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
	if evt.State == waTypes.ChatPresenceComposing {
		state = "composing"
	}
	media := "text"
	if evt.Media == waTypes.ChatPresenceMediaAudio {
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

// handleAppState follows app-state changes that have no typed event. Right now
// that is the stickers starred in WhatsApp, which the picker shows as "Starred".
func (h *WhatsAppEventHandler) handleAppState(evt *events.AppState) {
	if h.msgStore == nil || evt == nil || len(evt.Index) < 2 || evt.Index[0] != appstate.IndexFavoriteSticker {
		return
	}
	action := evt.SyncActionValue.GetStickerAction()
	if action == nil {
		return
	}
	id := evt.Index[1]
	if !action.GetIsFavorite() {
		if err := h.msgStore.DeleteFavoriteSticker(id); err != nil {
			fmt.Printf("[STICKER] Failed to remove starred sticker %s: %v\n", id, err)
		}
		return
	}
	go h.saveStarredSticker(id, action)
}

func (h *WhatsAppEventHandler) saveStarredSticker(id string, action *waSyncAction.StickerAction) {
	if h.storage == nil || h.waClient == nil || h.waClient.CoreClient() == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	// The sync action carries no plain-file hash, so the download cannot be
	// verified against one; the MAC check on the encrypted file still runs.
	data, err := h.waClient.CoreClient().DownloadMediaWithPath(ctx, action.GetDirectPath(),
		action.GetFileEncSHA256(), nil, action.GetMediaKey(), whatsmeow.MediaImage, "", true)
	if err != nil && !errors.Is(err, whatsmeow.ErrInvalidMediaSHA256) {
		fmt.Printf("[STICKER] Failed to download starred sticker %s: %v\n", id, err)
		return
	}
	if len(data) == 0 {
		return
	}
	safe := strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '_' {
			return r
		}
		return '_'
	}, id)
	filename := fmt.Sprintf("wa_sticker_%s.webp", safe)
	if _, err := h.storage.Save(ctx, filename, bytes.NewReader(data)); err != nil {
		fmt.Printf("[STICKER] Failed to store starred sticker %s: %v\n", id, err)
		return
	}
	if err := h.msgStore.SaveStarredSticker(id, "/media/"+filename, action.GetIsLottie()); err != nil {
		fmt.Printf("[STICKER] Failed to save starred sticker %s: %v\n", id, err)
	}
}

// repairLiveMediaSources makes media received live before descriptors were
// kept downloadable again: their original proto is still stored, which is all
// the on-demand download needs.
func (h *WhatsAppEventHandler) repairLiveMediaSources() {
	rows, err := h.msgStore.LiveMediaWithoutSource()
	if err != nil {
		fmt.Printf("[MEDIA] Media repair skipped: %v\n", err)
		return
	}
	fixed := 0
	for _, row := range rows {
		var msg waProto.Message
		if proto.Unmarshal(row.Proto, &msg) != nil {
			continue
		}
		chat, err := waTypes.ParseJID(row.ChatID)
		if err != nil {
			continue
		}
		fromMe := row.SenderID == "me"
		var sender waTypes.JID
		if !fromMe {
			sender, _ = waTypes.ParseJID(row.SenderID)
		}
		raw, err := mediaDescriptor(chat, sender, fromMe, row.ID, time.UnixMilli(row.Timestamp), &msg)
		if err != nil {
			continue
		}
		if h.msgStore.SetMediaSource(row.ID, raw, onDemandMediaURL(row.ChatID, row.ID)) == nil {
			fixed++
		}
		h.restoreVideoThumbnail(row.ID, msg.GetVideoMessage())
	}
	if fixed > 0 {
		fmt.Printf("[MEDIA] %d received media file(s) can be downloaded again\n", fixed)
		if h.httpServer != nil {
			h.httpServer.BroadcastMessage("chats_changed", map[string]interface{}{})
		}
	}
}

// restoreVideoThumbnail stores the preview picture that came inside a video
// message, for videos received before it was kept.
func (h *WhatsAppEventHandler) restoreVideoThumbnail(messageID string, video *waProto.VideoMessage) {
	thumb := video.GetJPEGThumbnail()
	if len(thumb) == 0 || h.storage == nil {
		return
	}
	stored, err := h.msgStore.GetMessageByID(messageID)
	if err != nil {
		return
	}
	extra := stored.Extra
	if extra == nil {
		extra = &repository.MessageExtra{}
	}
	if extra.Thumbnail != "" {
		return
	}
	name := fmt.Sprintf("vidthumb_%s.jpg", messageID)
	if _, err := h.storage.Save(context.Background(), name, bytes.NewReader(thumb)); err != nil {
		return
	}
	extra.Thumbnail = "/media/" + name
	_ = h.msgStore.UpdateMessageExtra(messageID, extra)
}

// messageFieldNames lists which top-level fields a message carries, so skipped
// messages can be told apart in the log.
func messageFieldNames(msg *waProto.Message) string {
	var names []string
	msg.ProtoReflect().Range(func(fd protoreflect.FieldDescriptor, _ protoreflect.Value) bool {
		names = append(names, string(fd.Name()))
		return true
	})
	return strings.Join(names, ",")
}

// extractButtonReplyText extracts the selected button ID (falling back to its
// display text) from incoming WhatsApp button/interactive reply messages so
// Lua triggers can match button taps just like text commands.
func extractButtonReplyText(msg *waProto.Message) string {
	if msg == nil {
		return ""
	}
	if r := msg.GetTemplateButtonReplyMessage(); r != nil {
		if id := strings.TrimSpace(r.GetSelectedID()); id != "" {
			return id
		}
		return strings.TrimSpace(r.GetSelectedDisplayText())
	}
	if r := msg.GetButtonsResponseMessage(); r != nil {
		if id := strings.TrimSpace(r.GetSelectedButtonID()); id != "" {
			return id
		}
		return strings.TrimSpace(r.GetSelectedDisplayText())
	}
	if r := msg.GetListResponseMessage(); r != nil {
		if sr := r.GetSingleSelectReply(); sr != nil {
			if id := strings.TrimSpace(sr.GetSelectedRowID()); id != "" {
				return id
			}
		}
		return strings.TrimSpace(r.GetTitle())
	}
	if r := msg.GetInteractiveResponseMessage(); r != nil {
		if nf := r.GetNativeFlowResponseMessage(); nf != nil {
			if raw := strings.TrimSpace(nf.GetParamsJSON()); raw != "" {
				var parsed map[string]interface{}
				if err := json.Unmarshal([]byte(raw), &parsed); err == nil {
					if id, ok := parsed["id"].(string); ok && strings.TrimSpace(id) != "" {
						return strings.TrimSpace(id)
					}
					if id, ok := parsed["selectedRowId"].(string); ok && strings.TrimSpace(id) != "" {
						return strings.TrimSpace(id)
					}
				}
			}
		}
		if body := r.GetBody(); body != nil {
			return strings.TrimSpace(body.GetText())
		}
	}
	return ""
}

// resolveButtonReplyDisplayText extracts the human-readable label for incoming
// button/list/interactive replies so chat UIs display the button label rather
// than raw IDs like "btn_1". If an interactive response only includes a raw ID,
// it falls back to looking up the label from the quoted interactive message.
func (h *WhatsAppEventHandler) resolveButtonReplyDisplayText(msg *waProto.Message) string {
	if msg == nil {
		return ""
	}
	if r := msg.GetTemplateButtonReplyMessage(); r != nil {
		if label := strings.TrimSpace(r.GetSelectedDisplayText()); label != "" {
			return label
		}
		return strings.TrimSpace(r.GetSelectedID())
	}
	if r := msg.GetButtonsResponseMessage(); r != nil {
		if label := strings.TrimSpace(r.GetSelectedDisplayText()); label != "" {
			return label
		}
		return strings.TrimSpace(r.GetSelectedButtonID())
	}
	if r := msg.GetListResponseMessage(); r != nil {
		if label := strings.TrimSpace(r.GetTitle()); label != "" {
			return label
		}
		if sr := r.GetSingleSelectReply(); sr != nil {
			return strings.TrimSpace(sr.GetSelectedRowID())
		}
		return ""
	}
	if r := msg.GetInteractiveResponseMessage(); r != nil {
		if body := r.GetBody(); body != nil {
			if text := strings.TrimSpace(body.GetText()); text != "" {
				return text
			}
		}
		var rawID string
		if nf := r.GetNativeFlowResponseMessage(); nf != nil {
			if raw := strings.TrimSpace(nf.GetParamsJSON()); raw != "" {
				var parsed map[string]interface{}
				if err := json.Unmarshal([]byte(raw), &parsed); err == nil {
					for _, key := range []string{"display_text", "title", "text"} {
						if v, ok := parsed[key].(string); ok && strings.TrimSpace(v) != "" {
							return strings.TrimSpace(v)
						}
					}
					for _, key := range []string{"id", "selectedRowId"} {
						if v, ok := parsed[key].(string); ok && strings.TrimSpace(v) != "" {
							rawID = strings.TrimSpace(v)
							break
						}
					}
				}
			}
		}
		if rawID != "" {
			if label := h.lookupInteractiveButtonLabel(r.GetContextInfo(), rawID); label != "" {
				return label
			}
			return rawID
		}
	}
	return ""
}

func (h *WhatsAppEventHandler) lookupInteractiveButtonLabel(ci *waProto.ContextInfo, buttonID string) string {
	if ci == nil || buttonID == "" {
		return ""
	}
	if qim := ci.GetQuotedMessage().GetInteractiveMessage(); qim != nil {
		if label := findInteractiveProtoLabel(qim, buttonID); label != "" {
			return label
		}
	}
	if stanzaID := strings.TrimSpace(ci.GetStanzaID()); stanzaID != "" && h.msgStore != nil {
		if quoted, err := h.msgStore.GetMessageByID(stanzaID); err == nil && quoted != nil && quoted.Extra != nil && quoted.Extra.Interactive != nil {
			if label := findInteractiveMetaLabel(quoted.Extra.Interactive, buttonID); label != "" {
				return label
			}
		}
	}
	return ""
}

func findInteractiveProtoLabel(im *waProto.InteractiveMessage, buttonID string) string {
	if im == nil {
		return ""
	}
	if nf := im.GetNativeFlowMessage(); nf != nil {
		for _, b := range parseNativeFlowButtons(nf) {
			if label := matchInteractiveButtonLabel(b, buttonID); label != "" {
				return label
			}
		}
	}
	if car := im.GetCarouselMessage(); car != nil {
		for _, card := range car.GetCards() {
			if cnf := card.GetNativeFlowMessage(); cnf != nil {
				for _, b := range parseNativeFlowButtons(cnf) {
					if label := matchInteractiveButtonLabel(b, buttonID); label != "" {
						return label
					}
				}
			}
		}
	}
	return ""
}

func findInteractiveMetaLabel(meta *repository.InteractiveMeta, buttonID string) string {
	if meta == nil {
		return ""
	}
	for _, b := range meta.Buttons {
		if label := matchInteractiveButtonLabel(b, buttonID); label != "" {
			return label
		}
	}
	for _, card := range meta.Cards {
		for _, b := range card.Buttons {
			if label := matchInteractiveButtonLabel(b, buttonID); label != "" {
				return label
			}
		}
	}
	return ""
}

func matchInteractiveButtonLabel(b repository.InteractiveButtonMeta, buttonID string) string {
	if b.ID == buttonID && strings.TrimSpace(b.Text) != "" {
		return strings.TrimSpace(b.Text)
	}
	for _, sec := range b.Sections {
		for _, row := range sec.Rows {
			if row.ID == buttonID && strings.TrimSpace(row.Title) != "" {
				return strings.TrimSpace(row.Title)
			}
		}
	}
	return ""
}

func (h *WhatsAppEventHandler) handleAlbumChildMedia(ctx context.Context, evt *events.Message, senderJID waTypes.JID, chatID, chatName, senderName, parentID string) bool {
	if h.msgStore == nil || h.storage == nil {
		return false
	}
	payload := evt.Message
	var item repository.AlbumItemMeta
	item.MsgID = evt.Info.ID

	safeJID := strings.NewReplacer("@", "_", ".", "_").Replace(senderJID.String())
	stamp := time.Now().UnixMilli()

	if img := payload.GetImageMessage(); img != nil {
		item.MediaType = "image"
		item.Caption = img.GetCaption()
		msg := &entity.Message{
			VMessage:  payload,
			Timestamp: evt.Info.Timestamp,
			IsGroup:   evt.Info.IsGroup,
			SenderJID: senderJID.String(),
		}
		if data, _, err := h.waClient.DownloadMedia(ctx, msg); err == nil && len(data) > 0 {
			ext := ".jpg"
			if img.GetMimetype() == "image/png" {
				ext = ".png"
			} else if img.GetMimetype() == "image/webp" {
				ext = ".webp"
			}
			filename := fmt.Sprintf("album_img_%d_%s%s", stamp, safeJID, ext)
			if _, err := h.storage.Save(ctx, filename, bytes.NewReader(data)); err == nil {
				item.MediaURL = "/media/" + filename
			}
		}
	} else if vid := payload.GetVideoMessage(); vid != nil {
		item.MediaType = "video"
		item.Caption = vid.GetCaption()
		if thumb := vid.GetJPEGThumbnail(); len(thumb) > 0 {
			thumbName := fmt.Sprintf("album_vidthumb_%d_%s.jpg", stamp, safeJID)
			if _, err := h.storage.Save(ctx, thumbName, bytes.NewReader(thumb)); err == nil {
				item.Thumbnail = "/media/" + thumbName
			}
		}
		msg := &entity.Message{
			VMessage:  payload,
			Timestamp: evt.Info.Timestamp,
			IsGroup:   evt.Info.IsGroup,
			SenderJID: senderJID.String(),
		}
		if data, _, err := h.waClient.DownloadMedia(ctx, msg); err == nil && len(data) > 0 {
			filename := fmt.Sprintf("album_vid_%d_%s.mp4", stamp, safeJID)
			if _, err := h.storage.Save(ctx, filename, bytes.NewReader(data)); err == nil {
				item.MediaURL = "/media/" + filename
			}
		}
	} else {
		return false
	}

	parent, err := h.msgStore.GetMessageByID(parentID)
	if err != nil || parent == nil {
		from := senderJID.String()
		to := "me"
		status := "received"
		if evt.Info.IsFromMe {
			from = "me"
			to = chatID
			status = "sent"
		}
		content := item.Caption
		if content == "" {
			content = "[Album]"
		}
		parent = &repository.Message{
			ID:         parentID,
			ChatID:     chatID,
			From:       from,
			To:         to,
			Content:    content,
			Timestamp:  evt.Info.Timestamp.UnixMilli(),
			Status:     status,
			Type:       "album",
			SenderName: senderName,
			ChatName:   chatName,
			Extra: &repository.MessageExtra{
				Album: &repository.AlbumMeta{Items: []repository.AlbumItemMeta{item}},
			},
		}
		if h.httpServer != nil {
			h.httpServer.SaveAndBroadcastMessage(parent)
		} else {
			_ = h.msgStore.SaveMessage(parent)
		}
		return true
	}

	if parent.Extra == nil {
		parent.Extra = &repository.MessageExtra{}
	}
	if parent.Extra.Album == nil {
		parent.Extra.Album = &repository.AlbumMeta{}
	}
	for _, existing := range parent.Extra.Album.Items {
		if existing.MsgID == item.MsgID && item.MsgID != "" {
			return true
		}
	}
	parent.Extra.Album.Items = append(parent.Extra.Album.Items, item)
	if err := h.msgStore.UpdateMessageExtra(parentID, parent.Extra); err != nil {
		return true
	}
	if item.Caption != "" && (parent.Content == "" || parent.Content == "[Album]") {
		_ = h.msgStore.UpdateMessageContent(parentID, item.Caption)
		parent.Content = item.Caption
	}
	if h.httpServer != nil {
		h.httpServer.BroadcastMessage("album_update", map[string]interface{}{
			"chatId":  h.msgStore.ResolveChatID(parent.ChatID),
			"id":      parentID,
			"content": parent.Content,
			"extra":   parent.Extra,
		})
	}
	return true
}

func (h *WhatsAppEventHandler) parseInteractiveMessage(ctx context.Context, ts time.Time, isGroup bool, senderJID waTypes.JID, im *waProto.InteractiveMessage) *repository.InteractiveMeta {
	if im == nil {
		return nil
	}
	meta := &repository.InteractiveMeta{
		Kind: "buttons",
	}
	if body := im.GetBody(); body != nil {
		meta.Body = body.GetText()
	}
	if footer := im.GetFooter(); footer != nil {
		meta.Footer = footer.GetText()
	}
	if hdr := im.GetHeader(); hdr != nil {
		meta.HeaderTitle = hdr.GetTitle()
		if img := hdr.GetImageMessage(); img != nil {
			meta.HeaderMediaType = "image"
			if url := h.downloadHeaderMedia(ctx, ts, isGroup, senderJID, &waProto.Message{ImageMessage: img}, ".jpg"); url != "" {
				meta.HeaderMediaURL = url
			}
		} else if vid := hdr.GetVideoMessage(); vid != nil {
			meta.HeaderMediaType = "video"
			if url := h.downloadHeaderMedia(ctx, ts, isGroup, senderJID, &waProto.Message{VideoMessage: vid}, ".mp4"); url != "" {
				meta.HeaderMediaURL = url
			}
		}
	}

	if nf := im.GetNativeFlowMessage(); nf != nil {
		buttons := parseNativeFlowButtons(nf)
		meta.Buttons = buttons
		for _, b := range buttons {
			if b.Type == "single_select" {
				meta.Kind = "list"
				break
			}
		}
	} else if car := im.GetCarouselMessage(); car != nil {
		meta.Kind = "carousel"
		for _, card := range car.GetCards() {
			cMeta := repository.InteractiveCardMeta{}
			if b := card.GetBody(); b != nil {
				cMeta.Body = b.GetText()
			}
			if f := card.GetFooter(); f != nil {
				cMeta.Footer = f.GetText()
			}
			if hdr := card.GetHeader(); hdr != nil {
				cMeta.Title = hdr.GetTitle()
				if img := hdr.GetImageMessage(); img != nil {
					cMeta.HeaderMediaType = "image"
					cMeta.HeaderMediaURL = h.downloadHeaderMedia(ctx, ts, isGroup, senderJID, &waProto.Message{ImageMessage: img}, ".jpg")
				} else if vid := hdr.GetVideoMessage(); vid != nil {
					cMeta.HeaderMediaType = "video"
					cMeta.HeaderMediaURL = h.downloadHeaderMedia(ctx, ts, isGroup, senderJID, &waProto.Message{VideoMessage: vid}, ".mp4")
				}
			}
			if cnf := card.GetNativeFlowMessage(); cnf != nil {
				cMeta.Buttons = parseNativeFlowButtons(cnf)
			}
			meta.Cards = append(meta.Cards, cMeta)
		}
	}
	return meta
}

func (h *WhatsAppEventHandler) downloadHeaderMedia(ctx context.Context, ts time.Time, isGroup bool, senderJID waTypes.JID, msgProto *waProto.Message, ext string) string {
	if h.storage == nil {
		return ""
	}
	msg := &entity.Message{
		VMessage:  msgProto,
		Timestamp: ts,
		IsGroup:   isGroup,
		SenderJID: senderJID.String(),
	}
	data, _, err := h.waClient.DownloadMedia(ctx, msg)
	if err != nil || len(data) == 0 {
		return ""
	}
	safeJID := strings.NewReplacer("@", "_", ".", "_").Replace(senderJID.String())
	name := fmt.Sprintf("nf_%d_%s%s", time.Now().UnixNano(), safeJID, ext)
	if _, err := h.storage.Save(ctx, name, bytes.NewReader(data)); err != nil {
		return ""
	}
	return "/media/" + name
}

func parseNativeFlowButtons(nf *waProto.InteractiveMessage_NativeFlowMessage) []repository.InteractiveButtonMeta {
	if nf == nil {
		return nil
	}
	out := make([]repository.InteractiveButtonMeta, 0, len(nf.GetButtons()))
	for _, b := range nf.GetButtons() {
		name := strings.TrimSpace(b.GetName())
		if name == "cta_call" {
			continue
		}
		var parsed map[string]interface{}
		_ = json.Unmarshal([]byte(b.GetButtonParamsJSON()), &parsed)
		str := func(k string) string {
			if v, ok := parsed[k].(string); ok {
				return v
			}
			return ""
		}
		switch name {
		case "quick_reply":
			out = append(out, repository.InteractiveButtonMeta{
				Type: "quick_reply",
				ID:   str("id"),
				Text: str("display_text"),
			})
		case "cta_url":
			out = append(out, repository.InteractiveButtonMeta{
				Type: "cta_url",
				Text: str("display_text"),
				URL:  str("url"),
			})
		case "cta_copy":
			out = append(out, repository.InteractiveButtonMeta{
				Type:     "cta_copy",
				Text:     str("display_text"),
				CopyCode: str("copy_code"),
			})
		case "single_select":
			var sections []repository.InteractiveSectionMeta
			if rawSecs, ok := parsed["sections"].([]interface{}); ok {
				for _, rs := range rawSecs {
					secMap, ok := rs.(map[string]interface{})
					if !ok {
						continue
					}
					sec := repository.InteractiveSectionMeta{}
					if t, ok := secMap["title"].(string); ok {
						sec.Title = t
					}
					if rawRows, ok := secMap["rows"].([]interface{}); ok {
						for _, rr := range rawRows {
							rowMap, ok := rr.(map[string]interface{})
							if !ok {
								continue
							}
							row := repository.InteractiveRowMeta{}
							if v, ok := rowMap["id"].(string); ok {
								row.ID = v
							}
							if v, ok := rowMap["title"].(string); ok {
								row.Title = v
							}
							if v, ok := rowMap["description"].(string); ok {
								row.Description = v
							}
							sec.Rows = append(sec.Rows, row)
						}
					}
					sections = append(sections, sec)
				}
			}
			out = append(out, repository.InteractiveButtonMeta{
				Type:     "single_select",
				Text:     str("title"),
				Sections: sections,
			})
		}
	}
	return out
}

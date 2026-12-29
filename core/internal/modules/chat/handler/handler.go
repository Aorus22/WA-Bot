package handler

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	appconfig "wa-bot/internal/config"
	chatmodel "wa-bot/internal/modules/chat/model"
	chatrepo "wa-bot/internal/modules/chat/repository"
	chatsvc "wa-bot/internal/modules/chat/service"
	groupmodel "wa-bot/internal/modules/group/model"
	grouprepo "wa-bot/internal/modules/group/repository"
	settingsrepo "wa-bot/internal/modules/settings/repository"
	"wa-bot/internal/platform/httpx"
	"wa-bot/internal/platform/storage"
	whatsappInfra "wa-bot/internal/platform/whatsapp"
	"wa-bot/internal/platform/ws"
)

// Handler holds the shared dependencies and write-serialization logic for the
// chat, message, flag, and sticker HTTP handlers.
type Handler struct {
	messageWriteMu sync.Mutex
	client         *whatsappInfra.WhatsAppClient
	config         appconfig.Reader
	storage        storage.StorageRepository
	msgRepo        *chatrepo.MessageStore
	groupRepo      *grouprepo.Store
	settingsRepo   settingsrepo.Repository
	names          *chatsvc.NameService
	botIdentity    *chatsvc.BotIdentityService
	hub            ws.UserBroadcaster
	onOutgoing     func(*chatrepo.Message)
	onChatOpened   func(chatID string)
	listApprovals  func() []chatmodel.BotApproval
	decideApproval func(ctx context.Context, approvalID string, req chatmodel.ApprovalDecisionRequest) (chatmodel.BotApproval, error)
}

func NewHandler(
	client *whatsappInfra.WhatsAppClient,
	config appconfig.Reader,
	storage storage.StorageRepository,
	msgRepo *chatrepo.MessageStore,
	groupRepo *grouprepo.Store,
	settingsRepo settingsrepo.Repository,
	names *chatsvc.NameService,
	hub ws.UserBroadcaster,
) *Handler {
	if names == nil {
		names = chatsvc.NewNameService(client, msgRepo, groupRepo, settingsRepo)
	}
	return &Handler{
		client:       client,
		config:       config,
		storage:      storage,
		msgRepo:      msgRepo,
		groupRepo:    groupRepo,
		settingsRepo: settingsRepo,
		names:        names,
		hub:          hub,
	}
}

func (h *Handler) SetHub(hub ws.UserBroadcaster)                         { h.hub = hub }
func (h *Handler) SetMessageRepo(repo *chatrepo.MessageStore)            { h.msgRepo = repo }
func (h *Handler) SetGroupRepo(repo *grouprepo.Store)                    { h.groupRepo = repo }
func (h *Handler) SetSettingsRepo(repo settingsrepo.Repository)          { h.settingsRepo = repo }
func (h *Handler) SetNameService(names *chatsvc.NameService)             { h.names = names }
func (h *Handler) SetBotIdentityService(svc *chatsvc.BotIdentityService) { h.botIdentity = svc }
func (h *Handler) SetOnOutgoingSaved(fn func(*chatrepo.Message))         { h.onOutgoing = fn }
func (h *Handler) SetOnChatOpened(fn func(chatID string))                { h.onChatOpened = fn }
func (h *Handler) SetApprovalHandlers(
	list func() []chatmodel.BotApproval,
	decide func(ctx context.Context, approvalID string, req chatmodel.ApprovalDecisionRequest) (chatmodel.BotApproval, error),
) {
	h.listApprovals = list
	h.decideApproval = decide
}
func (h *Handler) MessageRepo() *chatrepo.MessageStore             { return h.msgRepo }
func (h *Handler) NameService() *chatsvc.NameService               { return h.names }
func (h *Handler) BotIdentityService() *chatsvc.BotIdentityService { return h.botIdentity }

func (h *Handler) sendJSON(w http.ResponseWriter, data interface{}) { httpx.WriteJSON(w, data) }
func (h *Handler) sendJSONWithStatus(w http.ResponseWriter, status int, data interface{}) {
	httpx.WriteJSONStatus(w, status, data)
}
func (h *Handler) sendError(w http.ResponseWriter, code int, msg string) {
	httpx.WriteError(w, code, msg)
}
func (h *Handler) sendSuccess(w http.ResponseWriter, data map[string]interface{}) {
	httpx.WriteSuccess(w, data)
}
func (h *Handler) getJID(r *http.Request, key string) string { return httpx.PathVar(r, key) }
func (h *Handler) readJSON(r *http.Request, v interface{}) error {
	return httpx.ReadJSON(r, v)
}
func (h *Handler) readMultipartFile(r *http.Request, fieldName string) ([]byte, *httpx.MultipartFileHeader, error) {
	return httpx.ReadMultipartFile(r, fieldName)
}
func (h *Handler) validateSecretValue(secret string) bool { return httpx.ValidateSecretValue(secret) }

// ReadReceiptsEnabled reports whether outgoing read receipts are enabled.
func (h *Handler) ReadReceiptsEnabled(ctx context.Context) bool {
	if h.settingsRepo == nil {
		return true
	}
	val, err := h.settingsRepo.Get(ctx, "read_receipts")
	if err != nil || val == "" {
		return true
	}
	return val == "true" || val == "1"
}

func (h *Handler) newNameResolver() *chatsvc.NameResolver { return h.names.NewResolver() }
func (h *Handler) ownMentionJIDs() []string               { return h.names.OwnMentionJIDs() }
func (h *Handler) applyChatNames(chats []chatrepo.Chat)   { h.names.ApplyChatNames(chats) }
func (h *Handler) applyContactNames(contacts []chatrepo.Contact) {
	h.names.ApplyContactNames(contacts)
}
func (h *Handler) enrichMessagesMentions(messages []chatrepo.Message) {
	h.names.EnrichMessagesMentions(messages)
}
func (h *Handler) applyChatPreviewMentions(chats []chatrepo.Chat, resolver *chatsvc.NameResolver) {
	h.names.ApplyChatPreviewMentions(chats, resolver)
}

func (h *Handler) saveMediaFile(ctx context.Context, data []byte, target, filename string) (string, error) {
	_ = os.MkdirAll("media", 0755)
	ext := filepath.Ext(filename)
	if ext == "" {
		ext = ".bin"
	}
	safeJID := strings.ReplaceAll(target, "@", "_")
	safeJID = strings.ReplaceAll(safeJID, ".", "_")
	savedFilename := fmt.Sprintf("sent_%d_%s%s", time.Now().UnixMilli(), safeJID, ext)
	mediaURL := fmt.Sprintf("/media/%s", savedFilename)
	if _, err := h.storage.Save(ctx, savedFilename, bytes.NewReader(data)); err != nil {
		return "", fmt.Errorf("failed to save media: %w", err)
	}
	return mediaURL, nil
}

func (h *Handler) LogSentMessage(msgID, chatID, from, to, content, msgType, mediaURL string, isAutomatic bool, replyToID string) {
	h.SaveAndBroadcastMessage(&chatrepo.Message{
		ID:          msgID,
		ChatID:      chatID,
		From:        from,
		To:          to,
		Content:     content,
		Timestamp:   time.Now().Unix() * 1000,
		Status:      "sent",
		Type:        msgType,
		MediaURL:    mediaURL,
		IsAutomatic: isAutomatic,
		ReplyToID:   replyToID,
	})
}

func (h *Handler) LogSentMessageWithMentions(msgID, chatID, from, to, content, msgType, mediaURL string, isAutomatic bool, replyToID string, mentions []string) {
	msg := &chatrepo.Message{
		ID:          msgID,
		ChatID:      chatID,
		From:        from,
		To:          to,
		Content:     content,
		Timestamp:   time.Now().Unix() * 1000,
		Status:      "sent",
		Type:        msgType,
		MediaURL:    mediaURL,
		IsAutomatic: isAutomatic,
		ReplyToID:   replyToID,
	}
	if len(mentions) > 0 {
		msg.Extra = &chatrepo.MessageExtra{Mentions: append([]string(nil), mentions...)}
	}
	h.SaveAndBroadcastMessage(msg)
}

func (h *Handler) LogSentMessageWithPreview(msgID, chatID, from, to, content, msgType, mediaURL string, isAutomatic bool, replyToID string, mentions []string, preview *whatsappInfra.LinkPreview) {
	msg := &chatrepo.Message{
		ID:          msgID,
		ChatID:      chatID,
		From:        from,
		To:          to,
		Content:     content,
		Timestamp:   time.Now().Unix() * 1000,
		Status:      "sent",
		Type:        msgType,
		MediaURL:    mediaURL,
		IsAutomatic: isAutomatic,
		ReplyToID:   replyToID,
	}
	extra := &chatrepo.MessageExtra{}
	if len(mentions) > 0 {
		extra.Mentions = append([]string(nil), mentions...)
	}
	if preview != nil {
		extra.LinkPreview = &chatrepo.LinkPreviewMeta{
			URL:          preview.URL,
			Title:        preview.Title,
			Description:  preview.Description,
			ThumbnailURL: h.saveLinkPreviewThumb(context.Background(), preview.URL, preview.JPEGThumbnail),
		}
	}
	msg.Extra = extra
	h.SaveAndBroadcastMessage(msg)
}

// SaveSentRawProto stores the serialized outgoing waE2E.Message protobuf so
// sent messages (including media) can be forwarded natively later.
func (h *Handler) SaveSentRawProto(msgID string, raw []byte) {
	if h.msgRepo == nil || msgID == "" || len(raw) == 0 {
		return
	}
	if err := h.msgRepo.UpdateMessageRawProto(msgID, raw); err != nil {
		fmt.Printf("Failed to save sent raw proto for %s: %v\n", msgID, err)
	}
}

func (h *Handler) ChatDisappearingSecs(chatID string) uint32 {
	if h.msgRepo == nil {
		return 0
	}
	return h.msgRepo.GetChatDisappearing(chatID)
}

func (h *Handler) GroupKind(jid string) groupmodel.GroupKind {
	if h.groupRepo == nil {
		return groupmodel.GroupKind{}
	}
	return h.groupRepo.GetGroupKind(jid)
}

func (h *Handler) AnnouncementTarget(chatID string) string {
	if h.groupRepo == nil {
		return chatID
	}
	return h.groupRepo.AnnouncementTarget(chatID)
}

func (h *Handler) ResolveChatID(chatID string) string {
	if h.msgRepo == nil {
		return chatID
	}
	return h.msgRepo.ResolveChatID(chatID)
}

func (h *Handler) SaveAndBroadcastMessage(msg *chatrepo.Message) {
	if h.msgRepo == nil {
		return
	}
	if msg.From == "me" {
		msg.ChatID = h.AnnouncementTarget(msg.ChatID)
	}
	h.messageWriteMu.Lock()
	defer h.messageWriteMu.Unlock()
	if h.msgRepo.HasMessage(msg.ID) {
		return
	}
	h.names.EnrichMessageMentions(msg, h.names.OwnMentionJIDs())
	h.stampDisappearing(msg)
	if err := h.msgRepo.SaveMessage(msg); err != nil {
		fmt.Printf("Failed to save message: %v\n", err)
		return
	}
	fmt.Printf("[DB] Saved message to database (auto=%v)\n", msg.IsAutomatic)

	if h.hub != nil {
		h.BroadcastSavedMessage(msg)
	}
	if msg.From == "me" && h.onOutgoing != nil {
		h.onOutgoing(msg)
	}
}

// BroadcastSavedMessage publishes an already-persisted message as new_message
// with notification policy and display-name resolution applied.
func (h *Handler) BroadcastSavedMessage(msg *chatrepo.Message) {
	if h.hub == nil || h.msgRepo == nil || msg == nil {
		return
	}
	resolvedChatID := h.msgRepo.ResolveChatID(msg.ChatID)
	notificationSuppressed, err := h.msgRepo.ChatNotificationsSuppressed(resolvedChatID)
	if err != nil {
		fmt.Printf("Failed to read chat notification policy: %v\n", err)
		notificationSuppressed = true
	}
	senderName, chatName := msg.SenderName, msg.ChatName
	if msg.From != "me" {
		resolver := h.names.Resolver(false)
		senderName = resolver.Resolve(msg.From, senderName)
		if !strings.HasSuffix(resolvedChatID, "@g.us") {
			chatName = resolver.Resolve(resolvedChatID, chatName)
		}
	}
	payload := map[string]interface{}{
		"id":                     msg.ID,
		"chatId":                 resolvedChatID,
		"from":                   msg.From,
		"to":                     msg.To,
		"content":                msg.Content,
		"timestamp":              msg.Timestamp,
		"status":                 msg.Status,
		"type":                   msg.Type,
		"mediaUrl":               msg.MediaURL,
		"isAutomatic":            msg.IsAutomatic,
		"senderName":             senderName,
		"chatName":               chatName,
		"notificationSuppressed": notificationSuppressed,
	}
	if msg.ReplyToID != "" {
		payload["replyToId"] = msg.ReplyToID
	}
	if msg.Forwarded {
		payload["forwarded"] = true
	}
	if msg.Reactions != nil {
		payload["reactions"] = msg.Reactions
	}
	if msg.Extra != nil {
		payload["extra"] = msg.Extra
	}
	if bot := chatmodel.BotKind(resolvedChatID); bot != "" {
		payload["bot"] = bot
	}
	fmt.Printf("[WS] Broadcasted message via WebSocket (chatId=%s, resolved=%s, id=%s)\n", msg.ChatID, resolvedChatID, msg.ID)
	h.hub.BroadcastMessage("new_message", payload)
}

func (h *Handler) stampDisappearing(msg *chatrepo.Message) {
	if msg.From != "me" || (msg.Extra != nil && msg.Extra.Disappearing != nil) {
		return
	}
	secs := h.msgRepo.GetChatDisappearing(msg.ChatID)
	if secs == 0 {
		return
	}
	if msg.Extra == nil {
		msg.Extra = &chatrepo.MessageExtra{}
	}
	msg.Extra.Disappearing = &chatrepo.DisappearingMeta{
		Seconds:   secs,
		ExpiresAt: msg.Timestamp + int64(secs)*1000,
	}
}

func (h *Handler) BroadcastMessage(msgType string, payload interface{}) {
	if h.hub != nil {
		h.hub.BroadcastMessage(msgType, payload)
	}
}

func (h *Handler) SendToUser(userID string, msgType string, payload interface{}) {
	if h.hub != nil {
		h.hub.SendMessageToUser(userID, msgType, payload)
	}
}

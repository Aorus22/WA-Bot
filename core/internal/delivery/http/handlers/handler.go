package handlers

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/mux"

	"wa-bot/internal/delivery/cron"
	"wa-bot/internal/domain/repository"
	"wa-bot/internal/infrastructure/ai"
	"wa-bot/internal/infrastructure/call"
	whatsappInfra "wa-bot/internal/infrastructure/whatsapp"
)

type LuaService interface {
	TestTrigger(ctx context.Context, pattern, script, message string) (map[string]interface{}, error)
}

type Handler struct {
	messageWriteMu sync.Mutex
	client         *whatsappInfra.WhatsAppClient
	config         repository.ConfigRepository
	storage        repository.StorageRepository
	msgRepo        *repository.MessageStore
	triggerRepo    repository.TriggerRepository
	cronRepo       repository.CronJobRepository
	webhookRepo    repository.WebhookRepository
	webhookLogRepo repository.WebhookLogRepository
	cronScheduler  *cron.CronScheduler
	lua            LuaService
	gemini         *ai.GeminiService
	text           *ai.TextRouter
	hub            any
	callService    *call.CallService
	apiKeyRepo     repository.APIKeyRepository
	ttsProvider    call.TTSProvider
	settingsRepo   repository.SettingsRepository
	historySync    HistorySyncService
	historyMedia   HistoryMediaService
	accounts       AccountController
	backup         BackupService
}

// AccountController owns the logout -> new QR flow and per-account data.
type AccountController interface {
	Logout() error
}

func (h *Handler) SetAccountController(a AccountController) {
	h.accounts = a
}

func NewHandler(
	client *whatsappInfra.WhatsAppClient,
	config repository.ConfigRepository,
	storage repository.StorageRepository,
) *Handler {
	return &Handler{
		client:  client,
		config:  config,
		storage: storage,
	}
}

func (h *Handler) SetMessageRepo(repo *repository.MessageStore) {
	h.msgRepo = repo
}

func (h *Handler) SetTriggerRepo(repo repository.TriggerRepository) {
	h.triggerRepo = repo
}

func (h *Handler) SetCronRepo(repo repository.CronJobRepository) {
	h.cronRepo = repo
}

func (h *Handler) SetWebhookRepo(repo repository.WebhookRepository) {
	h.webhookRepo = repo
}

func (h *Handler) GetWebhookRepo() repository.WebhookRepository {
	return h.webhookRepo
}

func (h *Handler) SetWebhookLogRepo(repo repository.WebhookLogRepository) {
	h.webhookLogRepo = repo
}

func (h *Handler) GetWebhookLogRepo() repository.WebhookLogRepository {
	return h.webhookLogRepo
}

func (h *Handler) SetCronScheduler(scheduler *cron.CronScheduler) {
	h.cronScheduler = scheduler
}

func (h *Handler) SetLuaService(lua LuaService) {
	h.lua = lua
}

func (h *Handler) SetGeminiService(gemini *ai.GeminiService) {
	h.gemini = gemini
}

func (h *Handler) GetCronRepo() repository.CronJobRepository {
	return h.cronRepo
}

func (h *Handler) GetCronScheduler() *cron.CronScheduler {
	return h.cronScheduler
}

func (h *Handler) GetLuaService() LuaService {
	return h.lua
}

func (h *Handler) SetTextRouter(t *ai.TextRouter) { h.text = t }

func (h *Handler) GetGeminiService() *ai.GeminiService {
	return h.gemini
}

func (h *Handler) SetHub(hub any) {
	h.hub = hub
}

func (h *Handler) GetHub() any {
	return h.hub
}

func (h *Handler) SetCallService(svc *call.CallService) {
	h.callService = svc
}

func (h *Handler) GetCallService() *call.CallService {
	return h.callService
}

func (h *Handler) SetAPIKeyRepo(repo repository.APIKeyRepository) {
	h.apiKeyRepo = repo
}

func (h *Handler) GetAPIKeyRepo() repository.APIKeyRepository {
	return h.apiKeyRepo
}

func (h *Handler) SetTTSProvider(p call.TTSProvider) {
	h.ttsProvider = p
}

func (h *Handler) GetTTSProvider() call.TTSProvider {
	return h.ttsProvider
}

func (h *Handler) SetSettingsRepo(repo repository.SettingsRepository) {
	h.settingsRepo = repo
}

// HistorySyncService is the manual "load older messages" job.
type HistorySyncService interface {
	Start(opts repository.HistorySyncOptions) (repository.HistorySyncStatus, error)
	// Resume continues a stopped or interrupted sync where it left off.
	Resume() (repository.HistorySyncStatus, error)
	Cancel() (repository.HistorySyncStatus, error)
	Status() repository.HistorySyncStatus
}

func (h *Handler) SetHistorySync(service HistorySyncService) {
	h.historySync = service
}

// HistoryMediaService downloads the media of messages imported from history.
type HistoryMediaService interface {
	Start(opts repository.HistoryMediaOptions) (repository.HistoryMediaStatus, error)
	// Resume continues a stopped or interrupted download where it left off.
	Resume() (repository.HistoryMediaStatus, error)
	Cancel() (repository.HistoryMediaStatus, error)
	Status() repository.HistoryMediaStatus
}

func (h *Handler) SetHistoryMedia(service HistoryMediaService) {
	h.historyMedia = service
}

func (h *Handler) GetSettingsRepo() repository.SettingsRepository {
	return h.settingsRepo
}

func (h *Handler) sendJSON(w http.ResponseWriter, data interface{}) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(data)
}

func (h *Handler) sendJSONWithStatus(w http.ResponseWriter, status int, data interface{}) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(data)
}

func (h *Handler) sendError(w http.ResponseWriter, code int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(map[string]string{"error": msg})
}

func (h *Handler) sendSuccess(w http.ResponseWriter, data map[string]interface{}) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	if data == nil {
		data = make(map[string]interface{})
	}
	if _, ok := data["status"]; !ok {
		data["status"] = "success"
	}
	json.NewEncoder(w).Encode(data)
}

func (h *Handler) getJID(r *http.Request, key string) string {
	vars := mux.Vars(r)
	return vars[key]
}

func (h *Handler) getQueryParam(r *http.Request, key string) string {
	return r.URL.Query().Get(key)
}

func (h *Handler) readJSON(r *http.Request, v interface{}) error {
	return json.NewDecoder(r.Body).Decode(v)
}

func (h *Handler) readMultipartFile(r *http.Request, fieldName string) ([]byte, *multipartFileHeader, error) {
	if err := r.ParseMultipartForm(50 << 20); err != nil {
		return nil, nil, fmt.Errorf("failed to parse form: %w", err)
	}

	file, header, err := r.FormFile(fieldName)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to get file: %w", err)
	}
	defer file.Close()

	data := make([]byte, header.Size)
	if _, err := file.Read(data); err != nil {
		return nil, nil, fmt.Errorf("failed to read file: %w", err)
	}

	return data, &multipartFileHeader{
		Filename: header.Filename,
		Size:     header.Size,
	}, nil
}

type multipartFileHeader struct {
	Filename string
	Size     int64
}

// ReadReceiptsEnabled reports whether outgoing read receipts are enabled.
// Defaults to true (WhatsApp default) when unset or unparsable.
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

// validateSecretValue checks the API secret; when API_SECRET is unset the
// default matches the frontends' fallback.
func (h *Handler) validateSecretValue(secret string) bool {
	apiSecret := os.Getenv("API_SECRET")
	if apiSecret == "" {
		apiSecret = "default-secret"
	}
	return secret == apiSecret
}

func (h *Handler) saveMediaFile(ctx context.Context, data []byte, target, filename string) (string, error) {
	os.MkdirAll("media", 0755)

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
	msg := &repository.Message{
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
	h.SaveAndBroadcastMessage(msg)
}

func (h *Handler) LogSentMessageWithMentions(msgID, chatID, from, to, content, msgType, mediaURL string, isAutomatic bool, replyToID string, mentions []string) {
	msg := &repository.Message{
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
		msg.Extra = &repository.MessageExtra{Mentions: append([]string(nil), mentions...)}
	}
	h.SaveAndBroadcastMessage(msg)
}

// LogSentMessageWithPreview stores an outgoing text together with the link
// preview card that went with it.
func (h *Handler) LogSentMessageWithPreview(msgID, chatID, from, to, content, msgType, mediaURL string, isAutomatic bool, replyToID string, mentions []string, preview *whatsappInfra.LinkPreview) {
	msg := &repository.Message{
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
	extra := &repository.MessageExtra{}
	if len(mentions) > 0 {
		extra.Mentions = append([]string(nil), mentions...)
	}
	if preview != nil {
		extra.LinkPreview = &repository.LinkPreviewMeta{
			URL:          preview.URL,
			Title:        preview.Title,
			Description:  preview.Description,
			ThumbnailURL: h.saveLinkPreviewThumb(context.Background(), preview.URL, preview.JPEGThumbnail),
		}
	}
	msg.Extra = extra
	h.SaveAndBroadcastMessage(msg)
}

// ChatDisappearingSecs is the chat's disappearing timer (0 = off); outgoing
// messages carry it so recipients' phones apply the same timer.
func (h *Handler) ChatDisappearingSecs(chatID string) uint32 {
	if h.msgRepo == nil {
		return 0
	}
	return h.msgRepo.GetChatDisappearing(chatID)
}

// GroupKind tells the WhatsApp client how a group relates to a community.
func (h *Handler) GroupKind(jid string) repository.GroupKind {
	if h.msgRepo == nil {
		return repository.GroupKind{}
	}
	return h.msgRepo.GetGroupKind(jid)
}

type wsHub interface {
	BroadcastMessage(msgType string, payload interface{})
	SendMessageToUser(userID string, msgType string, payload interface{})
	Run()
}

func (h *Handler) SaveAndBroadcastMessage(msg *repository.Message) {
	if h.msgRepo != nil {
		if msg.From == "me" {
			// A post to a community lands in its announcement group.
			msg.ChatID = h.msgRepo.AnnouncementTarget(msg.ChatID)
		}
		// Serialize existence checks and inserts so the WhatsApp event echo and
		// the send request cannot both broadcast the same message ID.
		h.messageWriteMu.Lock()
		defer h.messageWriteMu.Unlock()
		if h.msgRepo.HasMessage(msg.ID) {
			return
		}
		h.enrichMessageMentions(msg, h.ownMentionJIDs())
		h.stampDisappearing(msg)
		if err := h.msgRepo.SaveMessage(msg); err != nil {
			fmt.Printf("Failed to save message: %v\n", err)
			return
		}
		fmt.Printf("[DB] Saved message to database (auto=%v)\n", msg.IsAutomatic)

		if hub, ok := h.hub.(wsHub); ok && hub != nil {
			resolvedChatID := h.msgRepo.ResolveChatID(msg.ChatID)
			// Capture this before WhatsApp's unarchive-on-message update. The
			// desktop daemon may not have loaded any chat rows yet.
			notificationSuppressed, err := h.msgRepo.ChatNotificationsSuppressed(resolvedChatID)
			if err != nil {
				fmt.Printf("Failed to read chat notification policy: %v\n", err)
				notificationSuppressed = true
			}
			senderName, chatName := msg.SenderName, msg.ChatName
			if msg.From != "me" {
				resolver := h.nameResolver(false)
				senderName = resolver.resolve(msg.From, senderName)
				if !strings.HasSuffix(resolvedChatID, "@g.us") {
					chatName = resolver.resolve(resolvedChatID, chatName)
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
			fmt.Printf("[WS] Broadcasted message via WebSocket (chatId=%s, resolved=%s, id=%s)\n", msg.ChatID, resolvedChatID, msg.ID)
			hub.BroadcastMessage("new_message", payload)
		}
	}
}

// stampDisappearing records the chat's current timer on an outgoing message
// (incoming ones are stamped from the sender's own value). The message is kept
// forever; this only lets clients show when phones drop it.
func (h *Handler) stampDisappearing(msg *repository.Message) {
	if msg.From != "me" || (msg.Extra != nil && msg.Extra.Disappearing != nil) {
		return
	}
	secs := h.msgRepo.GetChatDisappearing(msg.ChatID)
	if secs == 0 {
		return
	}
	if msg.Extra == nil {
		msg.Extra = &repository.MessageExtra{}
	}
	msg.Extra.Disappearing = &repository.DisappearingMeta{
		Seconds:   secs,
		ExpiresAt: msg.Timestamp + int64(secs)*1000,
	}
}

func (h *Handler) BroadcastMessage(msgType string, payload interface{}) {
	if hub, ok := h.hub.(wsHub); ok && hub != nil {
		hub.BroadcastMessage(msgType, payload)
	}
}

func (h *Handler) SendToUser(userID string, msgType string, payload interface{}) {
	if hub, ok := h.hub.(wsHub); ok && hub != nil {
		hub.SendMessageToUser(userID, msgType, payload)
	}
}

func generateID() string {
	return fmt.Sprintf("%d", time.Now().UnixMilli())
}

func readAllData(reader io.ReadCloser) ([]byte, error) {
	defer reader.Close()
	return io.ReadAll(reader)
}

type bytesReader interface {
	io.Reader
}

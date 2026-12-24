package routes

import (
	"mime"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/gorilla/mux"

	"wa-bot/internal/delivery/http/handlers"
	"wa-bot/internal/delivery/http/middleware"
	"wa-bot/internal/domain/repository"
	"wa-bot/internal/infrastructure/lua"
	"wa-bot/internal/infrastructure/media"
)

type Router struct {
	muxRouter   *mux.Router
	handler     *handlers.Handler
	chatHandler *handlers.ChatHandler
	storage     repository.StorageRepository
	wsHandler   http.HandlerFunc
	qrHandler   http.HandlerFunc
	callMedia   http.HandlerFunc
}

func NewRouter(h *handlers.Handler, storage repository.StorageRepository) *Router {
	return &Router{
		muxRouter: mux.NewRouter(),
		handler:   h,
		storage:   storage,
	}
}

func (r *Router) SetWebSocketHandler(handler http.HandlerFunc) {
	r.wsHandler = handler
}

func (r *Router) SetQrHandler(handler http.HandlerFunc) {
	r.qrHandler = handler
}

// SetCallMediaHandler registers the dedicated binary media WebSocket handler,
// served at the top-level (non-API) /ws/calls/{id}/media path.
func (r *Router) SetCallMediaHandler(handler http.HandlerFunc) {
	r.callMedia = handler
}

func (r *Router) RegisterRoutes() *mux.Router {
	messageHandler := handlers.NewMessageHandler(r.handler)
	chatHandler := handlers.NewChatHandler(r.handler)
	r.chatHandler = chatHandler
	historySyncHandler := handlers.NewHistorySyncHandler(r.handler)
	historyMediaHandler := handlers.NewHistoryMediaHandler(r.handler)
	storageUsageHandler := handlers.NewStorageUsageHandler(r.handler)
	triggerHandler := handlers.NewTriggerHandler(r.handler)

	// Type assertion needed because handler interface doesn't match concrete type directly in struct initialization
	luaSvc := r.handler.GetLuaService().(*lua.LuaService)

	cronHandler := handlers.NewCronHandler(r.handler.GetCronRepo(), r.handler.GetCronScheduler(), luaSvc)
	cronHandler.SetHandler(r.handler)
	stickerHandler := handlers.NewStickerHandler(r.handler)
	systemHandler := handlers.NewSystemHandler(r.handler)
	msgMgmtHandler := handlers.NewMessageManagementHandler(r.handler)
	msgTypeHandler := handlers.NewMessageTypeHandler(r.handler)
	flagsHandler := handlers.NewMessageFlagsHandler(r.handler)
	aiHandler := handlers.NewAIHandler(r.handler)

	callHandler := handlers.NewCallHandler(r.handler)
	apiKeyHandler := handlers.NewAPIKeyHandler(r.handler)
	extCallHandler := handlers.NewExternalCallHandler(r.handler)

	groupHandler := handlers.NewGroupHandler(r.handler)
	communityHandler := handlers.NewCommunityHandler(groupHandler)
	statusHandler := handlers.NewStatusHandler(r.handler)
	channelHandler := handlers.NewChannelHandler(r.handler)

	settingsHandler := handlers.NewSettingsHandler(r.handler, r.handler.GetSettingsRepo())

	api := r.muxRouter.PathPrefix("/api").Subrouter()

	api.HandleFunc("/send-message", messageHandler.SendMessage).Methods("POST", "OPTIONS")
	api.HandleFunc("/send-media", messageHandler.SendMedia).Methods("POST", "OPTIONS")
	api.HandleFunc("/send-sticker", messageHandler.SendSticker).Methods("POST", "OPTIONS")
	api.HandleFunc("/send-bulk-same-message", messageHandler.BulkSendSame).Methods("POST", "OPTIONS")
	api.HandleFunc("/send-bulk-different-messages", messageHandler.BulkSendDifferent).Methods("POST", "OPTIONS")

	backupHandler := handlers.NewBackupHandler(r.handler)
	api.HandleFunc("/backup/run", backupHandler.Run).Methods("POST", "OPTIONS")
	api.HandleFunc("/backup/status", backupHandler.Status).Methods("GET")
	api.HandleFunc("/backup/list", backupHandler.List).Methods("GET")
	api.HandleFunc("/backup/restore", backupHandler.Restore).Methods("POST", "OPTIONS")
	api.HandleFunc("/backup/restore/status", backupHandler.RestoreStatus).Methods("GET")

	api.HandleFunc("/chats", chatHandler.GetChats).Methods("GET")
	api.HandleFunc("/chats/{id}/messages", chatHandler.GetMessages).Methods("GET")
	api.HandleFunc("/chats/{id}/search", chatHandler.SearchMessages).Methods("GET")
	api.HandleFunc("/chats/{id}/messages/{msgId}/context", chatHandler.GetMessageContext).Methods("GET")
	api.HandleFunc("/chats/{chatId}/messages/{messageId}/receipts", chatHandler.GetMessageReceipts).Methods("GET")
	api.HandleFunc("/chats/{id}/media", chatHandler.GetChatMedia).Methods("GET")
	api.HandleFunc("/chats/{id}/docs", chatHandler.GetChatDocs).Methods("GET")
	api.HandleFunc("/chats/{id}/links", chatHandler.GetChatLinks).Methods("GET")
	api.HandleFunc("/chats/{id}/read", chatHandler.MarkAsRead).Methods("POST", "OPTIONS")
	api.HandleFunc("/chats/{id}/presence-subscribe", chatHandler.SubscribePresence).Methods("POST", "OPTIONS")
	api.HandleFunc("/chats/{id}/pin", chatHandler.PinChat).Methods("POST", "OPTIONS")
	api.HandleFunc("/chats/{id}/archive", chatHandler.ArchiveChat).Methods("POST", "OPTIONS")
	api.HandleFunc("/chats/{id}/mute", chatHandler.MuteChat).Methods("POST", "OPTIONS")
	api.HandleFunc("/chats/{id}/messages/{messageId}/media", chatHandler.GetHistoricalMedia).Methods("GET")
	api.HandleFunc("/chats/{id}/messages/{messageId}/sticker-audio", chatHandler.GetHistoricalStickerAudio).Methods("GET")
	api.HandleFunc("/history-sync", historySyncHandler.Start).Methods("POST", "OPTIONS")
	api.HandleFunc("/history-sync/status", historySyncHandler.Status).Methods("GET")
	api.HandleFunc("/history-sync/cancel", historySyncHandler.Cancel).Methods("POST", "OPTIONS")
	api.HandleFunc("/history-media", historyMediaHandler.Start).Methods("POST", "OPTIONS")
	api.HandleFunc("/history-media/status", historyMediaHandler.Status).Methods("GET")
	api.HandleFunc("/history-media/cancel", historyMediaHandler.Cancel).Methods("POST", "OPTIONS")
	api.HandleFunc("/storage/usage", storageUsageHandler.Get).Methods("GET")

	api.HandleFunc("/chats/{chatId}/messages/{id}/delete", msgMgmtHandler.DeleteMessage).Methods("POST", "OPTIONS")
	api.HandleFunc("/chats/{chatId}/messages/{id}/delete-for-me", msgMgmtHandler.DeleteMessageForMe).Methods("POST", "OPTIONS")
	api.HandleFunc("/chats/{chatId}/messages/{id}/edit", msgMgmtHandler.EditMessage).Methods("POST", "OPTIONS")
	api.HandleFunc("/chats/{chatId}/messages/{id}/reply", msgMgmtHandler.ReplyMessage).Methods("POST", "OPTIONS")
	api.HandleFunc("/chats/{chatId}/messages/{id}/react", messageHandler.SendReaction).Methods("POST", "OPTIONS")
	api.HandleFunc("/chats/{chatId}/messages/{id}/forward", msgTypeHandler.ForwardMessage).Methods("POST", "OPTIONS")
	api.HandleFunc("/chats/{chatId}/messages/{id}/vote", msgTypeHandler.SendPollVote).Methods("POST", "OPTIONS")
	api.HandleFunc("/chats/{chatId}/messages/{id}/star", flagsHandler.Star).Methods("POST", "OPTIONS")
	api.HandleFunc("/chats/{chatId}/messages/{id}/pin", flagsHandler.Pin).Methods("POST", "OPTIONS")
	api.HandleFunc("/chats/{id}/pins", flagsHandler.Pins).Methods("GET")
	api.HandleFunc("/chats/{chatId}/disappearing", flagsHandler.Disappearing).Methods("POST", "OPTIONS")
	api.HandleFunc("/starred", flagsHandler.Starred).Methods("GET")
	api.HandleFunc("/link-preview", flagsHandler.LinkPreview).Methods("GET")
	api.HandleFunc("/chats/{chatId}/typing", messageHandler.SendTyping).Methods("POST", "OPTIONS")

	api.HandleFunc("/chats/{chatId}/poll", msgTypeHandler.SendPoll).Methods("POST", "OPTIONS")
	api.HandleFunc("/chats/{chatId}/buttons", msgTypeHandler.SendButtons).Methods("POST", "OPTIONS")
	api.HandleFunc("/chats/{chatId}/cta-url", msgTypeHandler.SendCTAURL).Methods("POST", "OPTIONS")
	api.HandleFunc("/chats/{chatId}/cta-copy", msgTypeHandler.SendCTACopy).Methods("POST", "OPTIONS")
	api.HandleFunc("/chats/{chatId}/cta", msgTypeHandler.SendCTA).Methods("POST", "OPTIONS")
	api.HandleFunc("/chats/{chatId}/list", msgTypeHandler.SendList).Methods("POST", "OPTIONS")
	api.HandleFunc("/chats/{chatId}/carousel", msgTypeHandler.SendCarousel).Methods("POST", "OPTIONS")
	api.HandleFunc("/chats/{chatId}/album", msgTypeHandler.SendAlbum).Methods("POST", "OPTIONS")
	api.HandleFunc("/chats/{chatId}/location", msgTypeHandler.SendLocation).Methods("POST", "OPTIONS")
	api.HandleFunc("/chats/{chatId}/contact", msgTypeHandler.SendContact).Methods("POST", "OPTIONS")

	// Group management (phase 2 parity).
	api.HandleFunc("/groups/preview", groupHandler.PreviewLink).Methods("GET")
	api.HandleFunc("/groups/join", groupHandler.JoinLink).Methods("POST", "OPTIONS")
	api.HandleFunc("/groups/create", groupHandler.CreateGroup).Methods("POST", "OPTIONS")
	api.HandleFunc("/groups/{id}", groupHandler.GetGroup).Methods("GET")
	api.HandleFunc("/groups/{id}", groupHandler.UpdateGroup).Methods("PATCH", "OPTIONS")
	api.HandleFunc("/groups/{id}/photo", groupHandler.SetGroupPhoto).Methods("POST", "OPTIONS")
	api.HandleFunc("/groups/{id}/participants", groupHandler.UpdateParticipants).Methods("POST", "OPTIONS")
	api.HandleFunc("/groups/{id}/invite-link", groupHandler.InviteLink).Methods("GET", "POST", "OPTIONS")
	api.HandleFunc("/groups/{id}/join-requests", groupHandler.JoinRequests).Methods("GET")
	api.HandleFunc("/groups/{id}/join-requests", groupHandler.UpdateJoinRequests).Methods("POST", "OPTIONS")
	api.HandleFunc("/groups/{id}/leave", groupHandler.LeaveGroup).Methods("POST", "OPTIONS")

	// Communities. A community is a group as well: rename it, or change its
	// description or photo, through /groups/{id}.
	api.HandleFunc("/communities", communityHandler.ListCommunities).Methods("GET")
	api.HandleFunc("/communities", communityHandler.CreateCommunity).Methods("POST", "OPTIONS")
	api.HandleFunc("/communities/{id}", communityHandler.GetCommunity).Methods("GET")
	api.HandleFunc("/communities/{id}/participants", communityHandler.CommunityParticipants).Methods("GET")
	api.HandleFunc("/communities/{id}/groups", communityHandler.AddGroup).Methods("POST", "OPTIONS")
	api.HandleFunc("/communities/{id}/groups/{groupId}", communityHandler.RemoveGroup).Methods("DELETE", "OPTIONS")

	api.HandleFunc("/stickers/favorites", stickerHandler.GetFavoritesDeduped).Methods("GET")
	api.HandleFunc("/stickers/recent", stickerHandler.GetRecentDeduped).Methods("GET")
	api.HandleFunc("/stickers/thumb", stickerHandler.GetStickerThumb).Methods("GET")
	api.HandleFunc("/stickers/favorite", stickerHandler.FavoriteSticker).Methods("POST", "OPTIONS")
	api.HandleFunc("/stickers/favorites/{id}", stickerHandler.DeleteFavorite).Methods("DELETE", "OPTIONS")

	api.HandleFunc("/contacts", chatHandler.GetContacts).Methods("GET")

	// Status (stories): list, post, viewed receipts, media, privacy.
	// Namespaced under /statuses to avoid clashing with GET /api/status.
	api.HandleFunc("/statuses", statusHandler.List).Methods("GET")
	api.HandleFunc("/statuses/text", statusHandler.PostText).Methods("POST", "OPTIONS")
	api.HandleFunc("/statuses/media", statusHandler.PostMedia).Methods("POST", "OPTIONS")
	api.HandleFunc("/statuses/{id}/reply", statusHandler.Reply).Methods("POST", "OPTIONS")
	api.HandleFunc("/statuses/{id}/viewed", statusHandler.Viewed).Methods("POST", "OPTIONS")
	api.HandleFunc("/statuses/{id}/media", statusHandler.Media).Methods("GET")
	api.HandleFunc("/statuses/privacy", statusHandler.Privacy).Methods("GET")

	// Channels (newsletters): list/follow/unfollow/mute/messages/react.
	api.HandleFunc("/channels", channelHandler.List).Methods("GET")
	api.HandleFunc("/channels", channelHandler.Follow).Methods("POST", "OPTIONS")
	api.HandleFunc("/channels/preview", channelHandler.Preview).Methods("GET")
	api.HandleFunc("/channels/{id}", channelHandler.Unfollow).Methods("DELETE", "OPTIONS")
	api.HandleFunc("/channels/{id}/mute", channelHandler.Mute).Methods("POST", "OPTIONS")
	api.HandleFunc("/channels/{id}/messages", channelHandler.Messages).Methods("GET")
	api.HandleFunc("/channels/{id}/messages/{serverId}/react", channelHandler.React).Methods("POST", "OPTIONS")

	api.HandleFunc("/status", systemHandler.GetStatus).Methods("GET")
	api.HandleFunc("/qr-code", r.qrHandler).Methods("GET")
	api.HandleFunc("/logout", systemHandler.Logout).Methods("POST", "OPTIONS")
	api.HandleFunc("/health", systemHandler.HealthCheck).Methods("GET")

	// DB-backed TTS + AI settings. No auth middleware for now, matching
	// /api/triggers and /api/cron.
	api.HandleFunc("/settings", settingsHandler.Get).Methods("GET")
	api.HandleFunc("/settings", settingsHandler.Update).Methods("PUT", "OPTIONS")

	api.HandleFunc("/triggers", triggerHandler.GetTriggers).Methods("GET")
	api.HandleFunc("/triggers", triggerHandler.CreateTrigger).Methods("POST", "OPTIONS")
	api.HandleFunc("/triggers/test", triggerHandler.TestTrigger).Methods("POST", "OPTIONS")
	api.HandleFunc("/triggers/{id}", triggerHandler.UpdateTrigger).Methods("PUT", "OPTIONS")
	api.HandleFunc("/triggers", triggerHandler.DeleteAllTriggers).Methods("DELETE", "OPTIONS")
	api.HandleFunc("/triggers/{id}", triggerHandler.DeleteTrigger).Methods("DELETE", "OPTIONS")

	api.HandleFunc("/cron", cronHandler.GetAll).Methods("GET")
	api.HandleFunc("/cron", cronHandler.Create).Methods("POST", "OPTIONS")
	api.HandleFunc("/cron", cronHandler.DeleteAll).Methods("DELETE", "OPTIONS")
	api.HandleFunc("/cron/test", cronHandler.Test).Methods("POST", "OPTIONS")
	api.HandleFunc("/cron/{id}", cronHandler.Update).Methods("PUT", "OPTIONS")
	api.HandleFunc("/cron/{id}", cronHandler.Delete).Methods("DELETE", "OPTIONS")

	webhookHandler := handlers.NewWebhookHandler(r.handler, r.handler.GetWebhookRepo(), r.handler.GetWebhookLogRepo(), luaSvc)

	api.HandleFunc("/webhooks", webhookHandler.GetAll).Methods("GET")
	api.HandleFunc("/webhooks", webhookHandler.Create).Methods("POST", "OPTIONS")
	api.HandleFunc("/webhooks/test", webhookHandler.Test).Methods("POST", "OPTIONS")
	api.HandleFunc("/webhooks/logs", webhookHandler.GetLogs).Methods("GET")
	api.HandleFunc("/webhooks/logs", webhookHandler.DeleteAllLogs).Methods("DELETE", "OPTIONS")
	api.HandleFunc("/webhooks/{id}", webhookHandler.Update).Methods("PUT", "OPTIONS")
	api.HandleFunc("/webhooks/{id}", webhookHandler.Delete).Methods("DELETE", "OPTIONS")
	api.HandleFunc("/webhooks", webhookHandler.DeleteAll).Methods("DELETE", "OPTIONS")
	api.HandleFunc("/docs", aiHandler.GetDocs).Methods("GET")
	api.HandleFunc("/ai/assistant", aiHandler.ChatAssistant).Methods("POST", "OPTIONS")

	// Call routes. Literal paths (active/history) are registered before the
	// {id} pattern to avoid mux matching conflicts.
	api.HandleFunc("/calls/active", callHandler.GetActiveCall).Methods("GET")
	api.HandleFunc("/calls/history", callHandler.GetHistory).Methods("GET")
	api.HandleFunc("/calls", callHandler.CreateCall).Methods("POST", "OPTIONS")
	api.HandleFunc("/calls/group", callHandler.CreateGroupCall).Methods("POST", "OPTIONS")
	api.HandleFunc("/calls/{id}/answer", callHandler.AnswerCall).Methods("POST", "OPTIONS")
	api.HandleFunc("/calls/{id}/reject", callHandler.RejectCall).Methods("POST", "OPTIONS")
	api.HandleFunc("/calls/{id}/hangup", callHandler.HangupCall).Methods("POST", "OPTIONS")
	api.HandleFunc("/calls/{id}/video/start", callHandler.StartVideo).Methods("POST", "OPTIONS")
	api.HandleFunc("/calls/{id}/video/accept", callHandler.AcceptVideo).Methods("POST", "OPTIONS")
	api.HandleFunc("/calls/{id}/video/reject", callHandler.RejectVideo).Methods("POST", "OPTIONS")
	api.HandleFunc("/calls/{id}/video/stop", callHandler.StopVideo).Methods("POST", "OPTIONS")
	api.HandleFunc("/calls/{id}/participants", callHandler.AddCallParticipants).Methods("POST", "OPTIONS")
	api.HandleFunc("/calls/{id}/ring", callHandler.RingCallParticipant).Methods("POST", "OPTIONS")

	// Internal API key management (PRD §40). These routes manage credentials
	// that mint calls:write keys, so they require the internal X-API-Secret
	// (API_SECRET env). Missing/misconfigured secret fails closed (401).
	api.HandleFunc("/api-keys", middleware.Auth(apiKeyHandler.List)).Methods("GET", "OPTIONS")
	api.HandleFunc("/api-keys", middleware.Auth(apiKeyHandler.Create)).Methods("POST", "OPTIONS")
	api.HandleFunc("/api-keys/{id}/revoke", middleware.Auth(apiKeyHandler.Revoke)).Methods("POST", "OPTIONS")
	api.HandleFunc("/api-keys/{id}", middleware.Auth(apiKeyHandler.Delete)).Methods("DELETE", "OPTIONS")

	// External call API (PRD §33-37), authenticated via bearer API keys. The
	// create + hangup routes require calls:write; status requires calls:read.
	apiKeyMW := middleware.NewAPIKeyMiddleware(r.handler.GetAPIKeyRepo())
	external := api.PathPrefix("/external/v1").Subrouter()
	external.HandleFunc("/calls", apiKeyMW.RequireScope("calls:write", extCallHandler.CreateCall)).Methods("POST", "OPTIONS")
	external.HandleFunc("/calls/{id}/hangup", apiKeyMW.RequireScope("calls:write", extCallHandler.HangupCall)).Methods("POST", "OPTIONS")
	external.HandleFunc("/calls/{id}", apiKeyMW.RequireScope("calls:read", extCallHandler.GetCallStatus)).Methods("GET", "OPTIONS")

	api.HandleFunc("/avatar/{jid}", systemHandler.AvatarProxy).Methods("GET")

	api.PathPrefix("/media/").Handler(http.StripPrefix("/api/media/", http.HandlerFunc(r.handleMediaFile)))

	if r.wsHandler != nil {
		r.muxRouter.HandleFunc("/ws", r.wsHandler)
	}

	if r.callMedia != nil {
		r.muxRouter.HandleFunc("/ws/calls/{id}/media", r.callMedia)
	}

	r.muxRouter.PathPrefix("/public/media/").Handler(http.StripPrefix("/public/media/", http.HandlerFunc(r.handlePublicMediaFile))).Methods("GET", "HEAD")

	r.muxRouter.HandleFunc("/webhook/{path:.+}", webhookHandler.ExecuteWebhook)

	r.setupStaticRoutes()

	return r.muxRouter
}

func parseOnDemandMediaKey(key string) (chatID, messageID string, ok bool) {
	parts := strings.Split(strings.Trim(key, "/"), "/")
	if len(parts) == 5 && parts[0] == "chats" && parts[2] == "messages" && parts[4] == "media" && parts[1] != "" && parts[3] != "" {
		return parts[1], parts[3], true
	}
	return "", "", false
}

func (r *Router) handlePublicMediaFile(w http.ResponseWriter, req *http.Request) {
	q := req.URL.Query()
	key, ok := media.VerifySignedMedia(req.URL.Path, q.Get("exp"), q.Get("sig"), time.Now())
	if !ok {
		http.Error(w, "invalid or expired media link", http.StatusForbidden)
		return
	}
	w.Header().Set("Cache-Control", "private, max-age=60")
	if chatID, messageID, isOnDemand := parseOnDemandMediaKey(key); isOnDemand && r.chatHandler != nil {
		r.chatHandler.ServeHistoricalMedia(w, req, chatID, messageID)
		return
	}
	r.storage.ServeMedia(w, req, key)
}

func (r *Router) handleMediaFile(w http.ResponseWriter, req *http.Request) {
	filename := req.URL.Path
	decodedFilename, err := url.QueryUnescape(filename)
	if err != nil {
		decodedFilename = filename
	}

	// Streams from the object storage with Range, HEAD, ETag and conditional
	// request support; unknown files answer 404.
	r.storage.ServeMedia(w, req, decodedFilename)
}

func (r *Router) setupStaticRoutes() {
	_ = mime.AddExtensionType(".js", "application/javascript")
	_ = mime.AddExtensionType(".mjs", "application/javascript")
	_ = mime.AddExtensionType(".css", "text/css")
	_ = mime.AddExtensionType(".wasm", "application/wasm")

	candidates := []string{
		os.Getenv("WEB_DIST_PATH"),
		os.Getenv("FRONTEND_DIST_PATH"),
		filepath.Join(".", "web", "dist"),
		filepath.Join(".", "frontend", "dist"),
		filepath.Join("..", "web", "dist"),
		filepath.Join("..", "frontend", "dist"),
	}

	resolveDistPath := func() string {
		for _, p := range candidates {
			if p == "" {
				continue
			}
			if info, err := os.Stat(p); err == nil && info.IsDir() {
				if _, err := os.Stat(filepath.Join(p, "index.html")); err == nil {
					return p
				}
			}
		}
		return ""
	}

	r.muxRouter.PathPrefix("/").Handler(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		distPath := resolveDistPath()
		if distPath != "" {
			reqPath := filepath.Clean(req.URL.Path)
			if reqPath == "/" || reqPath == "." {
				http.ServeFile(w, req, filepath.Join(distPath, "index.html"))
				return
			}

			filePath := filepath.Join(distPath, reqPath)
			if info, err := os.Stat(filePath); err == nil && !info.IsDir() {
				http.ServeFile(w, req, filePath)
				return
			}
			http.ServeFile(w, req, filepath.Join(distPath, "index.html"))
		} else {
			w.WriteHeader(http.StatusNotFound)
			w.Write([]byte("Frontend build not found. Please run 'npm run build' inside web directory."))
		}
	}))
}

package chat

import (
	"github.com/gorilla/mux"

	appconfig "wa-bot/internal/config"
	"wa-bot/internal/modules/chat/handler"
	"wa-bot/internal/modules/chat/migration"
	"wa-bot/internal/modules/chat/repository"
	"wa-bot/internal/modules/chat/service"
	grouprepo "wa-bot/internal/modules/group/repository"
	settingsrepo "wa-bot/internal/modules/settings/repository"
	"wa-bot/internal/platform/msgstore"
	"wa-bot/internal/platform/storage"
	"wa-bot/internal/platform/whatsapp"
	"wa-bot/internal/platform/ws"
)

type Module struct {
	Store       *repository.MessageStore
	Names       *service.NameService
	BotIdentity *service.BotIdentityService
	Handler     *handler.Handler
	ChatHandler *handler.ChatHandler
	MsgHandler  *handler.MessageHandler
	MgmtHandler *handler.MessageManagementHandler
	TypeHandler *handler.MessageTypeHandler
	FlagHandler *handler.MessageFlagsHandler
	StkrHandler *handler.StickerHandler
}

func NewModule(
	ms *msgstore.Store,
	client *whatsapp.WhatsAppClient,
	cfg appconfig.Reader,
	storage storage.StorageRepository,
	groupRepo *grouprepo.Store,
	settingsRepo settingsrepo.Repository,
	hub ws.UserBroadcaster,
) (*Module, error) {
	store, err := repository.NewMessageStoreFromDB(ms)
	if err != nil {
		return nil, err
	}
	botIdentity := service.NewBotIdentityService(client, store, settingsRepo)
	names := service.NewNameService(client, store, groupRepo, settingsRepo)
	names.SetBotIdentityService(botIdentity)
	h := handler.NewHandler(client, cfg, storage, store, groupRepo, settingsRepo, names, hub)
	h.SetBotIdentityService(botIdentity)
	return &Module{
		Store:       store,
		Names:       names,
		BotIdentity: botIdentity,
		Handler:     h,
		ChatHandler: handler.NewChatHandler(h),
		MsgHandler:  handler.NewMessageHandler(h),
		MgmtHandler: handler.NewMessageManagementHandler(h),
		TypeHandler: handler.NewMessageTypeHandler(h),
		FlagHandler: handler.NewMessageFlagsHandler(h),
		StkrHandler: handler.NewStickerHandler(h),
	}, nil
}

func Migrate(ms *msgstore.Store) error {
	return ms.OnInit(migration.Up)
}

func (m *Module) RegisterRoutes(api *mux.Router) {
	api.HandleFunc("/send-message", m.MsgHandler.SendMessage).Methods("POST", "OPTIONS")
	api.HandleFunc("/send-media", m.MsgHandler.SendMedia).Methods("POST", "OPTIONS")
	api.HandleFunc("/send-sticker", m.MsgHandler.SendSticker).Methods("POST", "OPTIONS")
	api.HandleFunc("/send-bulk-same-message", m.MsgHandler.BulkSendSame).Methods("POST", "OPTIONS")
	api.HandleFunc("/send-bulk-different-messages", m.MsgHandler.BulkSendDifferent).Methods("POST", "OPTIONS")

	api.HandleFunc("/chats", m.ChatHandler.GetChats).Methods("GET")
	api.HandleFunc("/bots", m.ChatHandler.GetBots).Methods("GET")
	api.HandleFunc("/approvals", m.ChatHandler.GetApprovals).Methods("GET")
	api.HandleFunc("/approvals/{id}/decide", m.ChatHandler.DecideApproval).Methods("POST", "OPTIONS")
	api.HandleFunc("/chats/{id}/messages", m.ChatHandler.GetMessages).Methods("GET")
	api.HandleFunc("/chats/{id}/search", m.ChatHandler.SearchMessages).Methods("GET")
	api.HandleFunc("/chats/{id}/messages/{msgId}/context", m.ChatHandler.GetMessageContext).Methods("GET")
	api.HandleFunc("/chats/{chatId}/messages/{messageId}/receipts", m.ChatHandler.GetMessageReceipts).Methods("GET")
	api.HandleFunc("/chats/{id}/media", m.ChatHandler.GetChatMedia).Methods("GET")
	api.HandleFunc("/chats/{id}/docs", m.ChatHandler.GetChatDocs).Methods("GET")
	api.HandleFunc("/chats/{id}/links", m.ChatHandler.GetChatLinks).Methods("GET")
	api.HandleFunc("/chats/{id}/read", m.ChatHandler.MarkAsRead).Methods("POST", "OPTIONS")
	api.HandleFunc("/chats/{id}/presence-subscribe", m.ChatHandler.SubscribePresence).Methods("POST", "OPTIONS")
	api.HandleFunc("/chats/{id}/pin", m.ChatHandler.PinChat).Methods("POST", "OPTIONS")
	api.HandleFunc("/chats/{id}/archive", m.ChatHandler.ArchiveChat).Methods("POST", "OPTIONS")
	api.HandleFunc("/chats/{id}/mute", m.ChatHandler.MuteChat).Methods("POST", "OPTIONS")
	api.HandleFunc("/chats/{id}/messages/{messageId}/media", m.ChatHandler.GetHistoricalMedia).Methods("GET")
	api.HandleFunc("/chats/{id}/messages/{messageId}/sticker-audio", m.ChatHandler.GetHistoricalStickerAudio).Methods("GET")

	api.HandleFunc("/chats/{chatId}/messages/{id}/delete", m.MgmtHandler.DeleteMessage).Methods("POST", "OPTIONS")
	api.HandleFunc("/chats/{chatId}/messages/{id}/delete-for-me", m.MgmtHandler.DeleteMessageForMe).Methods("POST", "OPTIONS")
	api.HandleFunc("/chats/{chatId}/messages/{id}/edit", m.MgmtHandler.EditMessage).Methods("POST", "OPTIONS")
	api.HandleFunc("/chats/{chatId}/messages/{id}/reply", m.MgmtHandler.ReplyMessage).Methods("POST", "OPTIONS")
	api.HandleFunc("/chats/{chatId}/messages/{id}/react", m.MsgHandler.SendReaction).Methods("POST", "OPTIONS")
	api.HandleFunc("/chats/{chatId}/messages/{id}/forward", m.TypeHandler.ForwardMessage).Methods("POST", "OPTIONS")
	api.HandleFunc("/chats/{chatId}/messages/{id}/vote", m.TypeHandler.SendPollVote).Methods("POST", "OPTIONS")
	api.HandleFunc("/chats/{chatId}/messages/{id}/star", m.FlagHandler.Star).Methods("POST", "OPTIONS")
	api.HandleFunc("/chats/{chatId}/messages/{id}/pin", m.FlagHandler.Pin).Methods("POST", "OPTIONS")
	api.HandleFunc("/chats/{id}/pins", m.FlagHandler.Pins).Methods("GET")
	api.HandleFunc("/chats/{chatId}/disappearing", m.FlagHandler.Disappearing).Methods("POST", "OPTIONS")
	api.HandleFunc("/starred", m.FlagHandler.Starred).Methods("GET")
	api.HandleFunc("/link-preview", m.FlagHandler.LinkPreview).Methods("GET")
	api.HandleFunc("/chats/{chatId}/typing", m.MsgHandler.SendTyping).Methods("POST", "OPTIONS")

	api.HandleFunc("/chats/{chatId}/poll", m.TypeHandler.SendPoll).Methods("POST", "OPTIONS")
	api.HandleFunc("/chats/{chatId}/buttons", m.TypeHandler.SendButtons).Methods("POST", "OPTIONS")
	api.HandleFunc("/chats/{chatId}/cta-url", m.TypeHandler.SendCTAURL).Methods("POST", "OPTIONS")
	api.HandleFunc("/chats/{chatId}/cta-copy", m.TypeHandler.SendCTACopy).Methods("POST", "OPTIONS")
	api.HandleFunc("/chats/{chatId}/cta", m.TypeHandler.SendCTA).Methods("POST", "OPTIONS")
	api.HandleFunc("/chats/{chatId}/list", m.TypeHandler.SendList).Methods("POST", "OPTIONS")
	api.HandleFunc("/chats/{chatId}/carousel", m.TypeHandler.SendCarousel).Methods("POST", "OPTIONS")
	api.HandleFunc("/chats/{chatId}/album", m.TypeHandler.SendAlbum).Methods("POST", "OPTIONS")
	api.HandleFunc("/chats/{chatId}/location", m.TypeHandler.SendLocation).Methods("POST", "OPTIONS")
	api.HandleFunc("/chats/{chatId}/contact", m.TypeHandler.SendContact).Methods("POST", "OPTIONS")

	api.HandleFunc("/stickers/favorites", m.StkrHandler.GetFavoritesDeduped).Methods("GET")
	api.HandleFunc("/stickers/recent", m.StkrHandler.GetRecentDeduped).Methods("GET")
	api.HandleFunc("/stickers/thumb", m.StkrHandler.GetStickerThumb).Methods("GET")
	api.HandleFunc("/stickers/favorite", m.StkrHandler.FavoriteSticker).Methods("POST", "OPTIONS")
	api.HandleFunc("/stickers/favorites/{id}", m.StkrHandler.DeleteFavorite).Methods("DELETE", "OPTIONS")
}

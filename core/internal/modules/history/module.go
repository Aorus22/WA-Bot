package history

import (
	"github.com/gorilla/mux"

	chatrepo "wa-bot/internal/modules/chat/repository"
	"wa-bot/internal/modules/history/handler"
	"wa-bot/internal/modules/history/service"
	"wa-bot/internal/platform/storage"
	"wa-bot/internal/platform/whatsapp"
	"wa-bot/internal/platform/ws"
)

type Module struct {
	Sync         *service.HistorySyncService
	Media        *service.HistoryMediaService
	MediaRetries *service.MediaRetryHub
	SyncHandler  *handler.HistorySyncHandler
	MediaHandler *handler.HistoryMediaHandler
}

func NewModule(
	client *whatsapp.WhatsAppClient,
	store *chatrepo.MessageStore,
	storage storage.StorageRepository,
	broadcaster ws.Broadcaster,
) *Module {
	syncSvc := service.NewHistorySyncService(client, store)
	syncSvc.SetBroadcaster(broadcaster)
	retries := service.NewMediaRetryHub()
	mediaSvc := service.NewHistoryMediaService(client, store, storage, retries)
	mediaSvc.SetBroadcaster(broadcaster)
	return &Module{
		Sync:         syncSvc,
		Media:        mediaSvc,
		MediaRetries: retries,
		SyncHandler:  handler.NewHistorySyncHandler(syncSvc),
		MediaHandler: handler.NewHistoryMediaHandler(mediaSvc),
	}
}

func (m *Module) RegisterRoutes(api *mux.Router) {
	api.HandleFunc("/history-sync", m.SyncHandler.Start).Methods("POST", "OPTIONS")
	api.HandleFunc("/history-sync/status", m.SyncHandler.Status).Methods("GET")
	api.HandleFunc("/history-sync/cancel", m.SyncHandler.Cancel).Methods("POST", "OPTIONS")
	api.HandleFunc("/history-media", m.MediaHandler.Start).Methods("POST", "OPTIONS")
	api.HandleFunc("/history-media/status", m.MediaHandler.Status).Methods("GET")
	api.HandleFunc("/history-media/cancel", m.MediaHandler.Cancel).Methods("POST", "OPTIONS")
}

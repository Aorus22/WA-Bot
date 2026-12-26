package system

import (
	"github.com/gorilla/mux"

	"wa-bot/internal/modules/system/handler"
	"wa-bot/internal/platform/msgstore"
	"wa-bot/internal/platform/storage"
	"wa-bot/internal/platform/whatsapp"
)

type Module struct {
	Handler      *handler.Handler
	UsageHandler *handler.StorageUsageHandler
}

func NewModule(
	client *whatsapp.WhatsAppClient,
	ms *msgstore.Store,
	storage storage.StorageRepository,
	hasTriggers bool,
) *Module {
	return &Module{
		Handler:      handler.NewHandler(client, ms != nil, hasTriggers),
		UsageHandler: handler.NewStorageUsageHandler(ms, storage),
	}
}

func (m *Module) RegisterRoutes(api *mux.Router) {
	api.HandleFunc("/health", m.Handler.HealthCheck).Methods("GET")
	api.HandleFunc("/avatar/{jid}", m.Handler.AvatarProxy).Methods("GET")
	api.HandleFunc("/storage/usage", m.UsageHandler.Get).Methods("GET")
}

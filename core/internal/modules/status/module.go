package status

import (
	"database/sql"

	"github.com/gorilla/mux"

	"wa-bot/internal/modules/status/handler"
	"wa-bot/internal/modules/status/migration"
	"wa-bot/internal/modules/status/repository"
	"wa-bot/internal/platform/msgstore"
	"wa-bot/internal/platform/storage"
	"wa-bot/internal/platform/whatsapp"
	"wa-bot/internal/platform/ws"
)

type Module struct {
	Repo    *repository.Store
	Handler *handler.StatusHandler
}

func NewModule(
	ms *msgstore.Store,
	client *whatsapp.WhatsAppClient,
	storage storage.StorageRepository,
	broadcaster ws.Broadcaster,
	messages handler.MessageRecorder,
) *Module {
	repo := repository.NewStore(ms)
	return &Module{
		Repo:    repo,
		Handler: handler.NewStatusHandler(repo, client, storage, broadcaster, messages),
	}
}

func Migrate(db *sql.DB) error {
	return migration.Up(db)
}

func (m *Module) RegisterRoutes(api *mux.Router) {
	api.HandleFunc("/statuses", m.Handler.List).Methods("GET")
	api.HandleFunc("/statuses/text", m.Handler.PostText).Methods("POST", "OPTIONS")
	api.HandleFunc("/statuses/media", m.Handler.PostMedia).Methods("POST", "OPTIONS")
	api.HandleFunc("/statuses/{id}/reply", m.Handler.Reply).Methods("POST", "OPTIONS")
	api.HandleFunc("/statuses/{id}/viewed", m.Handler.Viewed).Methods("POST", "OPTIONS")
	api.HandleFunc("/statuses/{id}/media", m.Handler.Media).Methods("GET")
	api.HandleFunc("/statuses/privacy", m.Handler.Privacy).Methods("GET")
}

package group

import (
	"database/sql"

	"github.com/gorilla/mux"

	chatrepo "wa-bot/internal/modules/chat/repository"
	"wa-bot/internal/modules/group/handler"
	"wa-bot/internal/modules/group/migration"
	"wa-bot/internal/modules/group/repository"
	"wa-bot/internal/platform/msgstore"
	"wa-bot/internal/platform/whatsapp"
	"wa-bot/internal/platform/ws"
)

type Module struct {
	Repo    *repository.Store
	Handler *handler.GroupHandler
}

func NewModule(
	ms *msgstore.Store,
	chatStore *chatrepo.MessageStore,
	client *whatsapp.WhatsAppClient,
	broadcaster ws.Broadcaster,
	names handler.DisplayNameService,
) *Module {
	repo := repository.NewStore(ms)
	return &Module{
		Repo:    repo,
		Handler: handler.NewGroupHandler(repo, chatStore, client, broadcaster, names),
	}
}

func Migrate(db *sql.DB) error {
	return migration.Up(db)
}

func (m *Module) RegisterRoutes(api *mux.Router) {
	api.HandleFunc("/groups/preview", m.Handler.PreviewLink).Methods("GET")
	api.HandleFunc("/groups/join", m.Handler.JoinLink).Methods("POST", "OPTIONS")
	api.HandleFunc("/groups/create", m.Handler.CreateGroup).Methods("POST", "OPTIONS")
	api.HandleFunc("/groups/{id}", m.Handler.GetGroup).Methods("GET")
	api.HandleFunc("/groups/{id}", m.Handler.UpdateGroup).Methods("PATCH", "OPTIONS")
	api.HandleFunc("/groups/{id}/photo", m.Handler.SetGroupPhoto).Methods("POST", "OPTIONS")
	api.HandleFunc("/groups/{id}/participants", m.Handler.UpdateParticipants).Methods("POST", "OPTIONS")
	api.HandleFunc("/groups/{id}/invite-link", m.Handler.InviteLink).Methods("GET", "POST", "OPTIONS")
	api.HandleFunc("/groups/{id}/join-requests", m.Handler.JoinRequests).Methods("GET")
	api.HandleFunc("/groups/{id}/join-requests", m.Handler.UpdateJoinRequests).Methods("POST", "OPTIONS")
	api.HandleFunc("/groups/{id}/leave", m.Handler.LeaveGroup).Methods("POST", "OPTIONS")
}

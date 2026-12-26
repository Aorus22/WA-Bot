package community

import (
	"github.com/gorilla/mux"

	"wa-bot/internal/modules/community/handler"
	"wa-bot/internal/modules/community/repository"
	grouphandler "wa-bot/internal/modules/group/handler"
	grouprepo "wa-bot/internal/modules/group/repository"
	"wa-bot/internal/platform/msgstore"
	"wa-bot/internal/platform/whatsapp"
	"wa-bot/internal/platform/ws"
)

type Module struct {
	Repo    *repository.Store
	Handler *handler.CommunityHandler
}

func NewModule(
	ms *msgstore.Store,
	groups *grouprepo.Store,
	groupHandler *grouphandler.GroupHandler,
	client *whatsapp.WhatsAppClient,
	broadcaster ws.Broadcaster,
) *Module {
	repo := repository.NewStore(ms, groups)
	return &Module{
		Repo:    repo,
		Handler: handler.NewCommunityHandler(groupHandler, repo, groups, client, broadcaster),
	}
}

func (m *Module) RegisterRoutes(api *mux.Router) {
	api.HandleFunc("/communities", m.Handler.ListCommunities).Methods("GET")
	api.HandleFunc("/communities", m.Handler.CreateCommunity).Methods("POST", "OPTIONS")
	api.HandleFunc("/communities/{id}", m.Handler.GetCommunity).Methods("GET")
	api.HandleFunc("/communities/{id}/participants", m.Handler.CommunityParticipants).Methods("GET")
	api.HandleFunc("/communities/{id}/groups", m.Handler.AddGroup).Methods("POST", "OPTIONS")
	api.HandleFunc("/communities/{id}/groups/{groupId}", m.Handler.RemoveGroup).Methods("DELETE", "OPTIONS")
}

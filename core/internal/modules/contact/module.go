package contact

import (
	"github.com/gorilla/mux"

	chatrepo "wa-bot/internal/modules/chat/repository"
	chatsvc "wa-bot/internal/modules/chat/service"
	"wa-bot/internal/modules/contact/handler"
)

type Module struct {
	Handler *handler.Handler
}

func NewModule(repo *chatrepo.MessageStore, names *chatsvc.NameService) *Module {
	return &Module{Handler: handler.NewHandler(repo, names)}
}

func (m *Module) RegisterRoutes(api *mux.Router) {
	api.HandleFunc("/contacts", m.Handler.GetContacts).Methods("GET")
}

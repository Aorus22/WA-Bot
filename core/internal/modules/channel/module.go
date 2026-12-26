package channel

import (
	"github.com/gorilla/mux"

	"wa-bot/internal/modules/channel/handler"
	"wa-bot/internal/platform/whatsapp"
	"wa-bot/internal/platform/ws"
)

type Module struct {
	Handler *handler.Handler
}

func NewModule(client *whatsapp.WhatsAppClient, broadcaster ws.Broadcaster) *Module {
	return &Module{Handler: handler.NewHandler(client, broadcaster)}
}

func (m *Module) RegisterRoutes(api *mux.Router) {
	api.HandleFunc("/channels", m.Handler.List).Methods("GET")
	api.HandleFunc("/channels", m.Handler.Follow).Methods("POST", "OPTIONS")
	api.HandleFunc("/channels/preview", m.Handler.Preview).Methods("GET")
	api.HandleFunc("/channels/{id}", m.Handler.Unfollow).Methods("DELETE", "OPTIONS")
	api.HandleFunc("/channels/{id}/mute", m.Handler.Mute).Methods("POST", "OPTIONS")
	api.HandleFunc("/channels/{id}/messages", m.Handler.Messages).Methods("GET")
	api.HandleFunc("/channels/{id}/messages/{serverId}/react", m.Handler.React).Methods("POST", "OPTIONS")
}

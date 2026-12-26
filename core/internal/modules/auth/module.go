package auth

import (
	"github.com/gorilla/mux"

	"wa-bot/internal/modules/auth/handler"
	"wa-bot/internal/modules/auth/service"
	"wa-bot/internal/platform/whatsapp"
)

type Module struct {
	Manager *service.Manager
	Session *service.SessionService
	Handler *handler.Handler
}

func NewModule(client *whatsapp.WhatsAppClient, manager *service.Manager, session *service.SessionService, qr handler.QRCodeProvider) *Module {
	var accounts handler.AccountController
	if manager != nil {
		accounts = manager
	}
	return &Module{Manager: manager, Session: session, Handler: handler.NewHandler(client, accounts, qr)}
}

func (m *Module) RegisterRoutes(api *mux.Router) {
	api.HandleFunc("/qr-code", m.Handler.QRCode).Methods("GET")
	api.HandleFunc("/status", m.Handler.GetStatus).Methods("GET")
	api.HandleFunc("/logout", m.Handler.Logout).Methods("POST", "OPTIONS")
}

package backup

import (
	"github.com/gorilla/mux"

	"wa-bot/internal/modules/backup/handler"
	"wa-bot/internal/modules/backup/service"
	"wa-bot/internal/platform/objectstorage"
	"wa-bot/internal/platform/ws"
)

type Module struct {
	Service *service.Service
	Handler *handler.Handler
}

func NewModule(accountsRoot string, media objectstorage.Store, broadcaster ws.Broadcaster) *Module {
	svc := service.NewService(accountsRoot, media, broadcaster)
	return &Module{
		Service: svc,
		Handler: handler.NewHandler(svc),
	}
}

func (m *Module) RegisterRoutes(api *mux.Router) {
	api.HandleFunc("/backup/run", m.Handler.Run).Methods("POST", "OPTIONS")
	api.HandleFunc("/backup/status", m.Handler.Status).Methods("GET")
	api.HandleFunc("/backup/list", m.Handler.List).Methods("GET")
	api.HandleFunc("/backup/restore", m.Handler.Restore).Methods("POST", "OPTIONS")
	api.HandleFunc("/backup/restore/status", m.Handler.RestoreStatus).Methods("GET")
}

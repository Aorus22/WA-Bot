package media

import (
	"net/http"

	"github.com/gorilla/mux"

	"wa-bot/internal/modules/media/handler"
	"wa-bot/internal/platform/storage"
)

type Module struct{ Handler *handler.Handler }

func NewModule(storage storage.StorageRepository, onDemand handler.OnDemandMediaHandler) *Module {
	return &Module{Handler: handler.NewHandler(storage, onDemand)}
}

func (m *Module) RegisterRoutes(api *mux.Router, root *mux.Router) {
	api.PathPrefix("/media/").Handler(http.StripPrefix("/api/media/", http.HandlerFunc(m.Handler.MediaFile)))
	root.PathPrefix("/public/media/").Handler(http.StripPrefix("/public/media/", http.HandlerFunc(m.Handler.PublicMediaFile))).Methods("GET", "HEAD")
}

package settings

import (
	"database/sql"

	"github.com/gorilla/mux"

	"wa-bot/internal/modules/settings/handler"
	"wa-bot/internal/modules/settings/migration"
	"wa-bot/internal/modules/settings/repository"
	"wa-bot/internal/platform/database"
	"wa-bot/internal/platform/ws"
)

type Module struct {
	Repo    *repository.Store
	Handler *handler.Handler
}

func NewModule(appDB *database.AppDB, broadcaster ws.Broadcaster) *Module {
	repo := repository.NewStore(appDB)
	return &Module{
		Repo:    repo,
		Handler: handler.NewHandler(repo, broadcaster),
	}
}

func Migrate(db *sql.DB) error {
	return migration.Up(db)
}

func (m *Module) RegisterRoutes(api *mux.Router) {
	api.HandleFunc("/settings", m.Handler.Get).Methods("GET")
	api.HandleFunc("/settings", m.Handler.Update).Methods("PUT", "OPTIONS")
}

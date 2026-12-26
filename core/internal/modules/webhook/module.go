package webhook

import (
	"database/sql"

	"github.com/gorilla/mux"

	"wa-bot/internal/modules/webhook/handler"
	"wa-bot/internal/modules/webhook/migration"
	"wa-bot/internal/modules/webhook/repository"
	"wa-bot/internal/platform/database"
)

type Module struct {
	Repo    *repository.Store
	Handler *handler.Handler
}

func NewModule(appDB *database.AppDB, executor handler.ScriptExecutor) *Module {
	repo := repository.NewStore(appDB)
	return &Module{
		Repo:    repo,
		Handler: handler.NewHandler(repo, repo, executor),
	}
}

func Migrate(db *sql.DB) error {
	return migration.Up(db)
}

func (m *Module) RegisterRoutes(api *mux.Router, root *mux.Router) {
	api.HandleFunc("/webhooks", m.Handler.GetAll).Methods("GET")
	api.HandleFunc("/webhooks", m.Handler.Create).Methods("POST", "OPTIONS")
	api.HandleFunc("/webhooks/test", m.Handler.Test).Methods("POST", "OPTIONS")
	api.HandleFunc("/webhooks/logs", m.Handler.GetLogs).Methods("GET")
	api.HandleFunc("/webhooks/logs", m.Handler.DeleteAllLogs).Methods("DELETE", "OPTIONS")
	api.HandleFunc("/webhooks/{id}", m.Handler.Update).Methods("PUT", "OPTIONS")
	api.HandleFunc("/webhooks/{id}", m.Handler.Delete).Methods("DELETE", "OPTIONS")
	api.HandleFunc("/webhooks", m.Handler.DeleteAll).Methods("DELETE", "OPTIONS")
	root.HandleFunc("/webhook/{path:.+}", m.Handler.ExecuteWebhook)
}

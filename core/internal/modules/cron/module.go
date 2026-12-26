package cron

import (
	"database/sql"

	"github.com/gorilla/mux"

	"wa-bot/internal/modules/cron/handler"
	"wa-bot/internal/modules/cron/migration"
	"wa-bot/internal/modules/cron/repository"
	"wa-bot/internal/modules/cron/service"
	"wa-bot/internal/platform/database"
)

type Module struct {
	Repo      *repository.Store
	Scheduler *service.Scheduler
	Handler   *handler.Handler
}

func NewModule(appDB *database.AppDB, runner service.ScriptRunner) *Module {
	repo := repository.NewStore(appDB)
	scheduler := service.NewScheduler(repo, runner)
	return &Module{
		Repo:      repo,
		Scheduler: scheduler,
		Handler:   handler.NewHandler(repo, scheduler, runner),
	}
}

func Migrate(db *sql.DB) error {
	return migration.Up(db)
}

func (m *Module) RegisterRoutes(api *mux.Router) {
	api.HandleFunc("/cron", m.Handler.GetAll).Methods("GET")
	api.HandleFunc("/cron", m.Handler.Create).Methods("POST", "OPTIONS")
	api.HandleFunc("/cron", m.Handler.DeleteAll).Methods("DELETE", "OPTIONS")
	api.HandleFunc("/cron/test", m.Handler.Test).Methods("POST", "OPTIONS")
	api.HandleFunc("/cron/{id}", m.Handler.Update).Methods("PUT", "OPTIONS")
	api.HandleFunc("/cron/{id}", m.Handler.Delete).Methods("DELETE", "OPTIONS")
}

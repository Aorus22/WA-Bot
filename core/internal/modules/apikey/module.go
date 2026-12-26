package apikey

import (
	"database/sql"

	"github.com/gorilla/mux"

	"wa-bot/internal/modules/apikey/handler"
	"wa-bot/internal/modules/apikey/middleware"
	"wa-bot/internal/modules/apikey/migration"
	"wa-bot/internal/modules/apikey/repository"
	"wa-bot/internal/platform/database"
	"wa-bot/internal/platform/httpx"
)

type Module struct {
	Repo       *repository.Store
	Middleware *middleware.Middleware
	Handler    *handler.Handler
}

func NewModule(appDB *database.AppDB) *Module {
	repo := repository.NewStore(appDB)
	return &Module{
		Repo:       repo,
		Middleware: middleware.NewMiddleware(repo),
		Handler:    handler.NewHandler(repo),
	}
}

func Migrate(db *sql.DB) error {
	return migration.Up(db)
}

func (m *Module) RegisterRoutes(api *mux.Router) {
	api.HandleFunc("/api-keys", httpx.SecretAuth(m.Handler.List)).Methods("GET", "OPTIONS")
	api.HandleFunc("/api-keys", httpx.SecretAuth(m.Handler.Create)).Methods("POST", "OPTIONS")
	api.HandleFunc("/api-keys/{id}/revoke", httpx.SecretAuth(m.Handler.Revoke)).Methods("POST", "OPTIONS")
	api.HandleFunc("/api-keys/{id}", httpx.SecretAuth(m.Handler.Delete)).Methods("DELETE", "OPTIONS")
}

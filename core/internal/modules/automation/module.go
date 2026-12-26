package automation

import (
	"database/sql"

	"github.com/gorilla/mux"

	aiservice "wa-bot/internal/modules/ai/service"
	"wa-bot/internal/modules/automation/handler"
	"wa-bot/internal/modules/automation/migration"
	"wa-bot/internal/modules/automation/repository"
	"wa-bot/internal/modules/automation/service"
	"wa-bot/internal/platform/database"
	"wa-bot/internal/platform/media"
	"wa-bot/internal/platform/redis"
	"wa-bot/internal/platform/storage"
	"wa-bot/internal/platform/whatsapp"
)

type Module struct {
	Repo    *repository.Store
	Lua     *service.LuaService
	Handler *handler.Handler
}

func NewModule(
	appDB *database.AppDB,
	waClient *whatsapp.WhatsAppClient,
	stateRepo repository.UserStateRepository,
	storageRepo storage.StorageRepository,
	gemini *aiservice.GeminiService,
	textRouter *aiservice.TextRouter,
	downloader *media.MediaDownloader,
	redisSvc *redis.RedisService,
	luaDB *storage.LuaDB,
) *Module {
	repo := repository.NewStore(appDB)
	luaSvc := service.NewLuaService(waClient, repo, stateRepo, storageRepo, gemini, downloader, redisSvc)
	if luaDB != nil {
		luaSvc.SetLuaDB(luaDB)
	}
	if textRouter != nil {
		luaSvc.SetTextRouter(textRouter)
	}
	return &Module{
		Repo:    repo,
		Lua:     luaSvc,
		Handler: handler.NewHandler(repo, luaSvc),
	}
}

func Migrate(db *sql.DB) error {
	return migration.Up(db)
}

func (m *Module) RegisterRoutes(api *mux.Router) {
	api.HandleFunc("/triggers", m.Handler.GetTriggers).Methods("GET")
	api.HandleFunc("/triggers", m.Handler.CreateTrigger).Methods("POST", "OPTIONS")
	api.HandleFunc("/triggers/test", m.Handler.TestTrigger).Methods("POST", "OPTIONS")
	api.HandleFunc("/triggers/{id}", m.Handler.UpdateTrigger).Methods("PUT", "OPTIONS")
	api.HandleFunc("/triggers", m.Handler.DeleteAllTriggers).Methods("DELETE", "OPTIONS")
	api.HandleFunc("/triggers/{id}", m.Handler.DeleteTrigger).Methods("DELETE", "OPTIONS")
}

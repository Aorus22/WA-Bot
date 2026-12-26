package bootstrap

import (
	"fmt"

	"github.com/gorilla/mux"
	"github.com/joho/godotenv"
	waLog "go.mau.fi/whatsmeow/util/log"

	"wa-bot/internal/config"
	"wa-bot/internal/platform/whatsapp"
	"wa-bot/internal/platform/ws"
)

type App struct {
	Config   *config.EnvConfig
	WAClient *whatsapp.WhatsAppClient
	Modules  *Modules
	Server   *Server
}

// Boot loads configuration, initializes databases, storage, WhatsApp client,
// all feature modules, and HTTP/WebSocket routing.
func Boot() (*App, error) {
	_ = godotenv.Load()
	cfg := config.NewEnvConfig()

	mediaRT, err := SetupObjectStorage()
	if err != nil {
		return nil, err
	}
	mediaRT.CloseOnSignal()

	dbs, err := OpenDatabases()
	if err != nil {
		return nil, err
	}

	logLevel := cfg.Get("LOG_LEVEL")
	if logLevel == "" {
		logLevel = "INFO"
	}
	dbLog := waLog.Stdout("Database", "WARN", true)
	waClient, err := whatsapp.NewWhatsAppClient(config.SessionDBURL(), logLevel, dbLog)
	if err != nil {
		return nil, fmt.Errorf("failed to create WhatsApp client: %w", err)
	}

	hub := ws.NewHub()
	mods, err := initModules(cfg, dbs, mediaRT, waClient, hub)
	if err != nil {
		return nil, err
	}

	router := mux.NewRouter()
	mods.RegisterRoutes(router, hub)
	server := NewServer(cfg, router, hub)

	startBackgroundJobs(waClient, mods.Status.Repo)

	return &App{
		Config:   cfg,
		WAClient: waClient,
		Modules:  mods,
		Server:   server,
	}, nil
}

// Start binds the HTTP port early (for desktop port discovery), connects
// WhatsApp, starts cron jobs, and serves HTTP/WebSocket traffic.
func (a *App) Start() error {
	ln, actualPort, err := a.Server.BindPort()
	if err != nil {
		return err
	}
	fmt.Printf("BACKEND_PORT:%d\n", actualPort)
	fmt.Printf("Server listening on port %d, initializing WhatsApp...\n", actualPort)

	a.WAClient.AddEventHandler(func(evt interface{}) {
		a.Modules.EventHandler.HandleEvent(evt)
	})

	if err := a.Modules.Cron.Scheduler.Start(); err != nil {
		_ = ln.Close()
		return fmt.Errorf("failed to start cron scheduler: %w", err)
	}

	if a.WAClient.GetClient() == nil {
		_ = ln.Close()
		return fmt.Errorf("whatsapp client not initialized")
	}

	go a.Modules.Auth.Session.HandleSession()

	if err := a.Server.StartWithListener(ln); err != nil {
		return fmt.Errorf("failed to start HTTP server: %w", err)
	}
	return nil
}

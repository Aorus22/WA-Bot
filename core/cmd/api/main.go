package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/joho/godotenv"
	"github.com/mdp/qrterminal"
	waLog "go.mau.fi/whatsmeow/util/log"

	"wa-bot/internal/delivery/cron"
	"wa-bot/internal/delivery/http"
	"wa-bot/internal/delivery/whatsapp"
	"wa-bot/internal/domain/repository"
	"wa-bot/internal/infrastructure/account"
	"wa-bot/internal/infrastructure/ai"
	"wa-bot/internal/infrastructure/call"
	infrastructureConfig "wa-bot/internal/infrastructure/config"
	"wa-bot/internal/infrastructure/lua"
	"wa-bot/internal/infrastructure/media"
	"wa-bot/internal/infrastructure/storage"
	whatsappInfra "wa-bot/internal/infrastructure/whatsapp"
	"wa-bot/internal/usecase"
)

// accountsRoot holds one folder per linked phone number (message DB + media).
const accountsRoot = "accounts"

type App struct {
	waClient      *whatsappInfra.WhatsAppClient
	eventHandler  *whatsapp.WhatsAppEventHandler
	httpServer    *http.HTTPServer
	cronScheduler *cron.CronScheduler
	callSvc       *call.CallService
	accounts      *account.Manager
	config        *infrastructureConfig.EnvConfig
}

func (a *App) Run() error {
	// Bind port early so Electron can detect BACKEND_PORT immediately
	ln, actualPort, err := a.httpServer.BindPort()
	if err != nil {
		return fmt.Errorf("failed to bind port: %w", err)
	}
	fmt.Printf("BACKEND_PORT:%d\n", actualPort)
	fmt.Printf("Server listening on port %d, initializing WhatsApp...\n", actualPort)

	a.waClient.AddEventHandler(func(evt interface{}) {
		a.eventHandler.HandleEvent(evt)
	})

	if err := a.cronScheduler.Start(); err != nil {
		ln.Close()
		return fmt.Errorf("failed to start cron scheduler: %w", err)
	}

	if a.waClient.GetClient() == nil {
		ln.Close()
		return fmt.Errorf("whatsapp client not initialized")
	}

	// Start session management in background
	go a.HandleSession()

	// Start HTTP server using the pre-bound listener
	if err := a.httpServer.StartWithListener(ln); err != nil {
		return fmt.Errorf("failed to start HTTP server: %w", err)
	}

	return nil
}

func (a *App) HandleSession() {
	if !a.waClient.IsLoggedIn() {
		qrChan, err := a.waClient.GetQRChannel(context.Background())
		if err != nil {
			fmt.Printf("failed to get QR channel: %v\n", err)
			return
		}

		err = a.waClient.Connect()
		if err != nil {
			fmt.Printf("failed to connect to WhatsApp: %v\n", err)
			return
		}

		fmt.Println("Waiting for QR code scan (check frontend or terminal)...")
		for evt := range qrChan {
			if evt.Event == "code" {
				fmt.Println("\n=== SCAN QR CODE IN FRONTEND ===")
				qrterminal.GenerateHalfBlock(evt.Code, qrterminal.L, os.Stdout)

				a.httpServer.BroadcastMessage("qr_code", map[string]string{
					"code": evt.Code,
				})
			} else if evt.Event == "success" {
				fmt.Println("\n[AUTH] Successfully authenticated!")
				a.httpServer.BroadcastMessage("auth_success", map[string]string{"phone": a.waClient.Phone()})
				break
			} else {
				fmt.Println("Login event:", evt.Event)
				if strings.HasPrefix(evt.Event, "err-") {
					a.httpServer.BroadcastMessage("auth_error", map[string]string{"error": evt.Event})
				}
			}
		}
	} else {
		err := a.waClient.Connect()
		if err != nil {
			fmt.Printf("failed to connect to WhatsApp: %v\n", err)
			return
		}
		fmt.Println("[AUTH] Successfully authenticated!")
		a.httpServer.BroadcastMessage("auth_success", map[string]string{"phone": a.waClient.Phone()})
	}
}

func InitializeApp() (*App, error) {
	// Load .env if available; optional for desktop mode
	_ = godotenv.Load()

	// Ensure database directory exists (session DB). Message data and media
	// live per account under accounts/<phone>/.
	_ = os.MkdirAll("database", 0755)
	_ = os.MkdirAll(accountsRoot, 0755)

	cfg := infrastructureConfig.NewEnvConfig()
	mediaStorage, err := setupObjectStorage()
	if err != nil {
		return nil, err
	}
	mediaStorage.closeOnSignal()
	storageRepo := mediaStorage.media
	stateRepo := storage.NewInMemoryUserState()

	logLevel := cfg.Get("LOG_LEVEL")
	if logLevel == "" {
		logLevel = "INFO"
	}
	dbURL := "file:database/wa-bot-session.db?_foreign_keys=on&_journal_mode=WAL&_busy_timeout=5000&_synchronous=NORMAL"
	dbLog := waLog.Stdout("Database", "WARN", true)

	waClient, err := whatsappInfra.NewWhatsAppClient(dbURL, logLevel, dbLog)
	if err != nil {
		return nil, fmt.Errorf("failed to create WhatsApp client: %w", err)
	}

	mediaDownloader := media.NewMediaDownloader(storageRepo)
	redisService := storage.NewRedisService(cfg)

	handlerUC := usecase.NewHandlerUseCase(stateRepo, waClient)
	deliveryWaService := whatsapp.NewWhatsAppService(waClient, cfg)
	eventHandler := whatsapp.NewWhatsAppEventHandler(handlerUC, deliveryWaService, stateRepo, waClient, storageRepo)

	httpServer := http.NewHTTPServer(waClient, cfg, storageRepo)
	httpServer.SetBackupService(newBackupService(mediaStorage.wrapper.Store(), httpServer))

	// Opened on a throwaway path; the account manager switches it to the
	// linked account's folder (or an empty pending one) right below.
	_ = os.MkdirAll(filepath.Join(accountsRoot, "_pending", "database"), 0755)
	msgStore, err := repository.NewMessageStore("file:" + filepath.Join(accountsRoot, "_pending", "database", "wa-bot-messages.db") + "?_foreign_keys=on")
	if err != nil {
		return nil, fmt.Errorf("failed to create message store: %w", err)
	}
	httpServer.SetMessageRepo(msgStore)
	historySyncService := whatsapp.NewHistorySyncService(waClient, msgStore)
	historySyncService.SetBroadcaster(httpServer)
	httpServer.SetHistorySync(historySyncService)
	eventHandler.SetHistorySyncService(historySyncService)
	mediaRetries := whatsapp.NewMediaRetryHub()
	eventHandler.SetMediaRetryHub(mediaRetries)
	historyMediaService := whatsapp.NewHistoryMediaService(waClient, msgStore, storageRepo, mediaRetries)
	historyMediaService.SetBroadcaster(httpServer)
	httpServer.SetHistoryMedia(historyMediaService)

	appStore, err := repository.NewAppStore("file:database/wa-bot-app.db?_foreign_keys=on")
	if err != nil {
		return nil, fmt.Errorf("failed to create app store: %w", err)
	}

	// TTS + AI settings are DB-backed (env ya env, settings ya settings). On
	// first boot with an empty app_settings table, migrate the legacy env vars
	// into the DB so existing deployments keep working. After this one-time
	// migration the app reads these settings exclusively from the DB.
	settingsRepo := repository.NewAppSettingsRepository(appStore)
	seedCtx, seedCancel := context.WithTimeout(context.Background(), 10*time.Second)
	if err := repository.SeedSettings(seedCtx, settingsRepo, map[string]string{
		"gemini_api_key":               os.Getenv("GEMINI_API_KEY"),
		"ai_server_url":                os.Getenv("AI_SERVER_URL"),
		"call_tts_provider":            os.Getenv("CALL_TTS_PROVIDER"),
		"call_tts_default_voice":       os.Getenv("CALL_TTS_DEFAULT_VOICE"),
		"call_tts_fish_audio_key":      os.Getenv("CALL_TTS_FISH_AUDIO_KEY"),
		"call_tts_fish_audio_model":    os.Getenv("CALL_TTS_FISH_AUDIO_MODEL"),
		"call_tts_fish_audio_voice_id": os.Getenv("CALL_TTS_FISH_AUDIO_VOICE_ID"),
		// Read receipts default to on (WhatsApp default); "false" keeps the
		// legacy local-only behavior.
		"read_receipts": "true",
	}); err != nil {
		seedCancel()
		return nil, fmt.Errorf("failed to seed settings: %w", err)
	}
	seedCancel()
	httpServer.SetSettingsRepo(settingsRepo)
	eventHandler.SetSettingsRepo(settingsRepo)

	// Gemini service, gated by the DB-backed gemini_api_key setting.
	var geminiService *ai.GeminiService
	geminiAPIKey, _ := settingsRepo.Get(context.Background(), "gemini_api_key")
	if geminiAPIKey != "" {
		geminiService, err = ai.NewGeminiService(geminiAPIKey, storageRepo)
		if err != nil {
			fmt.Printf("Warning: Failed to create Gemini service: %v\n", err)
		}
	}
	httpServer.SetGeminiService(geminiService)
	textRouter := ai.NewTextRouter(settingsRepo, storageRepo)
	httpServer.SetTextRouter(textRouter)

	callSvc := call.NewCallService(waClient.GetCallClient(), waClient.IsConnected, appStore, httpServer)
	httpServer.SetCallService(callSvc)

	// Wire the API key repository (also the external-call auth store).
	httpServer.SetAPIKeyRepo(appStore)

	// Ring timeout (PRD §29), default 45s.
	if ringSeconds := cfg.GetInt("CALL_RING_TIMEOUT_SECONDS"); ringSeconds > 0 {
		callSvc.SetRingTimeout(time.Duration(ringSeconds) * time.Second)
	}

	// TTS provider, gated by the DB-backed call_tts_provider setting
	// (edge | fish). Unknown/empty values leave the provider nil (tts_unavailable).
	var ttsProvider call.TTSProvider
	switch ttsProviderSetting, _ := settingsRepo.Get(context.Background(), "call_tts_provider"); ttsProviderSetting {
	case "edge":
		voice, _ := settingsRepo.Get(context.Background(), "call_tts_default_voice")
		ttsProvider = call.NewEdgeTTSProvider(voice)
	case "fish":
		fishKey, _ := settingsRepo.Get(context.Background(), "call_tts_fish_audio_key")
		fishModel, _ := settingsRepo.Get(context.Background(), "call_tts_fish_audio_model")
		fishVoiceID, _ := settingsRepo.Get(context.Background(), "call_tts_fish_audio_voice_id")
		ttsProvider = call.NewFishAudioTTSProvider(call.FishAudioConfig{
			APIKey:         fishKey,
			DefaultModel:   fishModel,
			DefaultVoiceID: fishVoiceID,
		})
	}
	httpServer.SetTTSProvider(ttsProvider)

	callMediaHandler := http.NewCallMediaHandler(callSvc)
	httpServer.SetCallMediaHandler(callMediaHandler.ServeWS)
	if err := callSvc.MarkInterruptedOnStartup(context.Background()); err != nil {
		fmt.Printf("Warning: failed to mark interrupted calls: %v\n", err)
	}

	luaService := lua.NewLuaService(waClient, appStore, stateRepo, storageRepo, geminiService, mediaDownloader, redisService)
	luaDB, err := storage.NewLuaDB("file:database/wa-bot-lua.db?_foreign_keys=on")
	if err != nil {
		return nil, fmt.Errorf("failed to create lua database: %w", err)
	}
	luaService.SetLuaDB(luaDB)
	luaService.SetTextRouter(textRouter)
	eventHandler.SetLuaService(luaService)
	httpServer.SetLuaService(luaService)
	httpServer.SetTriggerRepo(appStore)
	httpServer.SetCronRepo(appStore)
	httpServer.SetWebhookRepo(appStore)
	httpServer.SetWebhookLogRepo(appStore)

	cronScheduler := cron.NewCronScheduler(appStore, luaService)
	httpServer.SetCronScheduler(cronScheduler)

	accounts := account.NewManager(accountsRoot, msgStore, storageRepo, waClient, httpServer, callSvc)
	accounts.OnSwitch(historySyncService.Reload)
	accounts.OnSwitch(historyMediaService.Reload)
	httpServer.SetAccountController(accounts)
	eventHandler.SetAccountEvents(accounts)
	if waClient.IsLoggedIn() {
		err = accounts.BindAccount(waClient.Phone())
	} else {
		err = accounts.BindPending()
	}
	if err != nil {
		return nil, fmt.Errorf("failed to bind account data: %w", err)
	}

	waClient.SetLogger(httpServer)
	eventHandler.SetMessageStore(msgStore)
	eventHandler.SetHTTPServer(httpServer)

	// Purge expired statuses (stories) hourly; they live for 24h.
	go func() {
		ticker := time.NewTicker(time.Hour)
		defer ticker.Stop()
		msgStore.ExpireStatuses()
		for range ticker.C {
			msgStore.ExpireStatuses()
		}
	}()

	// Renew channel (newsletter) live-update subscriptions every 15 minutes;
	// WhatsApp expires them server-side after the duration whatsmeow reports.
	go func() {
		ticker := time.NewTicker(15 * time.Minute)
		defer ticker.Stop()
		renew := func() {
			if !waClient.IsConnected() || !waClient.IsLoggedIn() {
				return
			}
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
			defer cancel()
			channels, err := waClient.ListChannels(ctx)
			if err != nil {
				return
			}
			for _, ch := range channels {
				subCtx, subCancel := context.WithTimeout(context.Background(), 30*time.Second)
				_, _ = waClient.SubscribeChannelLive(subCtx, ch.JID)
				subCancel()
			}
		}
		renew()
		for range ticker.C {
			renew()
		}
	}()

	// Wire up AI companion client (disabled if ai_server_url setting is empty)
	aiServerURL, _ := settingsRepo.Get(context.Background(), "ai_server_url")
	aiClient := ai.NewAIClient(aiServerURL)
	eventHandler.SetAIClient(aiClient)

	app := &App{
		waClient:      waClient,
		accounts:      accounts,
		eventHandler:  eventHandler,
		httpServer:    httpServer,
		cronScheduler: cronScheduler,
		callSvc:       callSvc,
		config:        cfg,
	}
	accounts.SetPairingStarter(app.HandleSession)
	return app, nil
}

func main() {
	if len(os.Args) > 1 && os.Args[1] == "storage" {
		os.Exit(runStorageCommand(os.Args[2:]))
	}
	if len(os.Args) > 1 && os.Args[1] == "backup" {
		os.Exit(runBackupCommand(os.Args[2:]))
	}
	teeOutputToFile()
	app, err := InitializeApp()
	if err != nil {
		panic(err)
	}

	if err := app.Run(); err != nil {
		panic(err)
	}

	fmt.Println("Application stopped gracefully")
}

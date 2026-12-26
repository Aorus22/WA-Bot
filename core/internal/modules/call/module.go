package call

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/gorilla/mux"

	appconfig "wa-bot/internal/config"
	apikeymw "wa-bot/internal/modules/apikey/middleware"
	"wa-bot/internal/modules/call/handler"
	"wa-bot/internal/modules/call/migration"
	"wa-bot/internal/modules/call/repository"
	"wa-bot/internal/modules/call/service"
	settingsrepo "wa-bot/internal/modules/settings/repository"
	"wa-bot/internal/platform/database"
	"wa-bot/internal/platform/whatsapp"
)

type Module struct {
	Repo            *repository.Store
	Service         *service.CallService
	TTS             service.TTSProvider
	Handler         *handler.CallHandler
	ExternalHandler *handler.ExternalCallHandler
	MediaHandler    *handler.CallMediaHandler
}

func NewModule(
	appDB *database.AppDB,
	waClient *whatsapp.WhatsAppClient,
	cfg appconfig.Reader,
	settingsRepo settingsrepo.Repository,
	hub service.EventPublisher,
) *Module {
	repo := repository.NewStore(appDB)
	svc := service.NewCallService(waClient.GetCallClient(), waClient.IsConnected, repo, hub)
	if ringSeconds := cfg.GetInt("CALL_RING_TIMEOUT_SECONDS"); ringSeconds > 0 {
		svc.SetRingTimeout(time.Duration(ringSeconds) * time.Second)
	}
	var ttsProvider service.TTSProvider
	switch provider, _ := settingsRepo.Get(context.Background(), "call_tts_provider"); provider {
	case "edge":
		voice, _ := settingsRepo.Get(context.Background(), "call_tts_default_voice")
		ttsProvider = service.NewEdgeTTSProvider(voice)
	case "fish":
		fishKey, _ := settingsRepo.Get(context.Background(), "call_tts_fish_audio_key")
		fishModel, _ := settingsRepo.Get(context.Background(), "call_tts_fish_audio_model")
		fishVoiceID, _ := settingsRepo.Get(context.Background(), "call_tts_fish_audio_voice_id")
		ttsProvider = service.NewFishAudioTTSProvider(service.FishAudioConfig{
			APIKey:         fishKey,
			DefaultModel:   fishModel,
			DefaultVoiceID: fishVoiceID,
		})
	}
	if err := svc.MarkInterruptedOnStartup(context.Background()); err != nil {
		fmt.Printf("Warning: failed to mark interrupted calls: %v\n", err)
	}
	return &Module{
		Repo:            repo,
		Service:         svc,
		TTS:             ttsProvider,
		Handler:         handler.NewCallHandler(svc, nil),
		ExternalHandler: handler.NewExternalCallHandler(svc, ttsProvider),
		MediaHandler:    handler.NewCallMediaHandler(svc),
	}
}

func Migrate(db *sql.DB) error {
	return migration.Up(db)
}

func (m *Module) RegisterRoutes(api *mux.Router, root *mux.Router, apiKeyMW *apikeymw.Middleware) {
	api.HandleFunc("/calls/active", m.Handler.GetActiveCall).Methods("GET")
	api.HandleFunc("/calls/history", m.Handler.GetHistory).Methods("GET")
	api.HandleFunc("/calls", m.Handler.CreateCall).Methods("POST", "OPTIONS")
	api.HandleFunc("/calls/group", m.Handler.CreateGroupCall).Methods("POST", "OPTIONS")
	api.HandleFunc("/calls/{id}/answer", m.Handler.AnswerCall).Methods("POST", "OPTIONS")
	api.HandleFunc("/calls/{id}/reject", m.Handler.RejectCall).Methods("POST", "OPTIONS")
	api.HandleFunc("/calls/{id}/hangup", m.Handler.HangupCall).Methods("POST", "OPTIONS")
	api.HandleFunc("/calls/{id}/video/start", m.Handler.StartVideo).Methods("POST", "OPTIONS")
	api.HandleFunc("/calls/{id}/video/accept", m.Handler.AcceptVideo).Methods("POST", "OPTIONS")
	api.HandleFunc("/calls/{id}/video/reject", m.Handler.RejectVideo).Methods("POST", "OPTIONS")
	api.HandleFunc("/calls/{id}/video/stop", m.Handler.StopVideo).Methods("POST", "OPTIONS")
	api.HandleFunc("/calls/{id}/participants", m.Handler.AddCallParticipants).Methods("POST", "OPTIONS")
	api.HandleFunc("/calls/{id}/ring", m.Handler.RingCallParticipant).Methods("POST", "OPTIONS")

	external := api.PathPrefix("/external/v1").Subrouter()
	external.HandleFunc("/calls", apiKeyMW.RequireScope("calls:write", m.ExternalHandler.CreateCall)).Methods("POST", "OPTIONS")
	external.HandleFunc("/calls/{id}/hangup", apiKeyMW.RequireScope("calls:write", m.ExternalHandler.HangupCall)).Methods("POST", "OPTIONS")
	external.HandleFunc("/calls/{id}", apiKeyMW.RequireScope("calls:read", m.ExternalHandler.GetCallStatus)).Methods("GET", "OPTIONS")

	root.HandleFunc("/ws/calls/{id}/media", m.MediaHandler.ServeWS)
}

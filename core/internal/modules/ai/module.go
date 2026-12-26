package ai

import (
	"context"
	"fmt"

	"github.com/gorilla/mux"

	"wa-bot/internal/modules/ai/handler"
	"wa-bot/internal/modules/ai/service"
	settingsrepo "wa-bot/internal/modules/settings/repository"
	"wa-bot/internal/platform/storage"
)

type Module struct {
	Gemini     *service.GeminiService
	TextRouter *service.TextRouter
	AIClient   *service.AIClient
	Handler    *handler.Handler
}

func NewModule(settingsRepo settingsrepo.Repository, storage storage.StorageRepository) *Module {
	var geminiService *service.GeminiService
	if key, _ := settingsRepo.Get(context.Background(), "gemini_api_key"); key != "" {
		var err error
		geminiService, err = service.NewGeminiService(key, storage)
		if err != nil {
			fmt.Printf("Warning: Failed to create Gemini service: %v\n", err)
		}
	}
	textRouter := service.NewTextRouter(settingsRepo, storage)
	aiServerURL, _ := settingsRepo.Get(context.Background(), "ai_server_url")
	aiClient := service.NewAIClient(aiServerURL)

	return &Module{
		Gemini:     geminiService,
		TextRouter: textRouter,
		AIClient:   aiClient,
		Handler:    handler.NewHandler(textRouter),
	}
}

func (m *Module) RegisterRoutes(api *mux.Router) {
	api.HandleFunc("/docs", m.Handler.GetDocs).Methods("GET")
	api.HandleFunc("/ai/assistant", m.Handler.ChatAssistant).Methods("POST", "OPTIONS")
}

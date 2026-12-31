package bootstrap

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"wa-bot/internal/config"
	"wa-bot/internal/modules/apikey"
	"wa-bot/internal/modules/automation"
	"wa-bot/internal/modules/call"
	"wa-bot/internal/modules/cron"
	"wa-bot/internal/modules/group"
	"wa-bot/internal/modules/settings"
	settingsrepo "wa-bot/internal/modules/settings/repository"
	"wa-bot/internal/modules/status"
	"wa-bot/internal/modules/webhook"
	"wa-bot/internal/platform/database"
	"wa-bot/internal/platform/msgstore"
	"wa-bot/internal/platform/storage"
)

type Databases struct {
	AppDB *database.AppDB
	MsgDB *msgstore.Store
	LuaDB *storage.LuaDB
}

// OpenDatabases initializes the SQLite databases and executes all module migrations.
func OpenDatabases() (*Databases, error) {
	_ = os.MkdirAll("database", 0755)
	_ = os.MkdirAll(config.AccountsRoot, 0755)
	_ = os.MkdirAll(config.PendingMessagesDBDir(), 0755)

	appDB, err := database.OpenAppDB(config.AppDBURL())
	if err != nil {
		return nil, err
	}
	if err := appDB.Migrate(
		settings.Migrate,
		apikey.Migrate,
		automation.Migrate,
		cron.Migrate,
		webhook.Migrate,
		call.Migrate,
	); err != nil {
		_ = appDB.Close()
		return nil, fmt.Errorf("failed to migrate app database: %w", err)
	}

	msgDB, err := msgstore.Open(
		filepath.Join(config.PendingMessagesDBDir(), "wa-bot-messages.db"),
		group.Migrate,
		status.Migrate,
	)
	if err != nil {
		_ = appDB.Close()
		return nil, fmt.Errorf("failed to create message store: %w", err)
	}

	luaDB, err := storage.NewLuaDB(config.LuaDBURL())
	if err != nil {
		_ = msgDB.Close()
		_ = appDB.Close()
		return nil, fmt.Errorf("failed to create lua database: %w", err)
	}

	return &Databases{AppDB: appDB, MsgDB: msgDB, LuaDB: luaDB}, nil
}

// SeedDefaultSettings migrates legacy env vars into app_settings on first boot.
func SeedDefaultSettings(mod *settings.Module) error {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return settingsrepo.Seed(ctx, mod.Repo, map[string]string{
		"gemini_api_key":               os.Getenv("GEMINI_API_KEY"),
		"ai_server_url":                os.Getenv("AI_SERVER_URL"),
		"call_tts_provider":            os.Getenv("CALL_TTS_PROVIDER"),
		"call_tts_default_voice":       os.Getenv("CALL_TTS_DEFAULT_VOICE"),
		"call_tts_fish_audio_key":      os.Getenv("CALL_TTS_FISH_AUDIO_KEY"),
		"call_tts_fish_audio_model":    os.Getenv("CALL_TTS_FISH_AUDIO_MODEL"),
		"call_tts_fish_audio_voice_id": os.Getenv("CALL_TTS_FISH_AUDIO_VOICE_ID"),
		"read_receipts":                "true",
		"muse_custom_identity":         "false",
		"muse_animate_avatar":          "false",
	})
}

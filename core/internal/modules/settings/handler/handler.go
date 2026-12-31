package handler

import (
	"encoding/json"
	"net/http"

	"wa-bot/internal/modules/settings/model"
	settingsrepo "wa-bot/internal/modules/settings/repository"
	"wa-bot/internal/platform/httpx"
	"wa-bot/internal/platform/ws"
)

// Handler manages DB-backed application settings (TTS + AI config).
type Handler struct {
	repo        settingsrepo.Repository
	broadcaster ws.Broadcaster
	onChange    func(changed map[string]string)
}

func NewHandler(repo settingsrepo.Repository, broadcaster ws.Broadcaster) *Handler {
	return &Handler{repo: repo, broadcaster: broadcaster}
}

// SetOnChange registers a hook called after settings updates are persisted.
func (h *Handler) SetOnChange(fn func(changed map[string]string)) {
	h.onChange = fn
}

func (h *Handler) maskedSettings(all map[string]string) map[string]interface{} {
	result := map[string]string{}
	hasGeminiKey := false
	hasFishKey := false
	hasAIKey := false
	for _, key := range model.ManagedKeys {
		val := all[key]
		if model.SecretKeys[key] {
			if val != "" {
				result[key] = "••••••••"
				switch key {
				case "gemini_api_key":
					hasGeminiKey = true
				case "ai_api_key":
					hasAIKey = true
				default:
					hasFishKey = true
				}
			} else {
				result[key] = ""
			}
		} else {
			result[key] = val
		}
	}
	return map[string]interface{}{
		"settings":     result,
		"hasGeminiKey": hasGeminiKey,
		"hasFishKey":   hasFishKey,
		"hasAiKey":     hasAIKey,
	}
}

func (h *Handler) Get(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	if r.Method == http.MethodOptions {
		w.WriteHeader(http.StatusOK)
		return
	}
	if h.repo == nil {
		httpx.WriteError(w, http.StatusInternalServerError, "Settings repository not configured")
		return
	}
	all, err := h.repo.List(r.Context())
	if err != nil {
		httpx.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}
	httpx.WriteJSON(w, h.maskedSettings(all))
}

func (h *Handler) Update(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	if r.Method == http.MethodOptions {
		w.WriteHeader(http.StatusOK)
		return
	}
	if h.repo == nil {
		httpx.WriteError(w, http.StatusInternalServerError, "Settings repository not configured")
		return
	}
	var updates map[string]string
	if err := json.NewDecoder(r.Body).Decode(&updates); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	allowed := make(map[string]bool, len(model.ManagedKeys))
	for _, k := range model.ManagedKeys {
		allowed[k] = true
	}
	for key := range updates {
		if !allowed[key] {
			httpx.WriteError(w, http.StatusBadRequest, "unknown setting key: "+key)
			return
		}
	}
	if provider, ok := updates["call_tts_provider"]; ok {
		switch provider {
		case "", "fish", "edge":
		default:
			httpx.WriteError(w, http.StatusBadRequest, "call_tts_provider must be one of: '', 'fish', 'edge'")
			return
		}
	}
	if provider, ok := updates["ai_provider"]; ok {
		switch provider {
		case "", "gemini", "openai", "claude":
		default:
			httpx.WriteError(w, http.StatusBadRequest, "ai_provider must be one of: 'gemini', 'openai', 'claude'")
			return
		}
	}
	if mode, ok := updates[model.SettingContactNameMode]; ok && mode != model.NameModeProfile && mode != model.NameModeSaved {
		httpx.WriteError(w, http.StatusBadRequest, "contact_name_mode must be one of: 'profile', 'saved'")
		return
	}
	if v, ok := updates[model.SettingMuseCustomIdentity]; ok && v != "true" && v != "false" {
		httpx.WriteError(w, http.StatusBadRequest, "muse_custom_identity must be 'true' or 'false'")
		return
	}
	if v, ok := updates[model.SettingMuseAnimateAvatar]; ok && v != "true" && v != "false" {
		httpx.WriteError(w, http.StatusBadRequest, "muse_animate_avatar must be 'true' or 'false'")
		return
	}
	for key, value := range updates {
		if err := h.repo.Set(r.Context(), key, value); err != nil {
			httpx.WriteError(w, http.StatusInternalServerError, err.Error())
			return
		}
	}
	if h.onChange != nil {
		h.onChange(updates)
	}
	_, namesChanged := updates[model.SettingContactNameMode]
	_, museIdentityChanged := updates[model.SettingMuseCustomIdentity]
	_, museAnimChanged := updates[model.SettingMuseAnimateAvatar]
	museChanged := museIdentityChanged || museAnimChanged
	if (namesChanged || museChanged) && h.broadcaster != nil {
		h.broadcaster.BroadcastMessage("chats_changed", map[string]string{"reason": "names"})
	}
	if museChanged && h.broadcaster != nil {
		h.broadcaster.BroadcastMessage("bots_changed", map[string]string{"reason": "setting"})
	}
	all, err := h.repo.List(r.Context())
	if err != nil {
		httpx.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}
	httpx.WriteJSON(w, h.maskedSettings(all))
}

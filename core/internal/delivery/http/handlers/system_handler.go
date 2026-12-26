package handlers

import (
	"context"
	"errors"
	"net/http"
	"sync"
	"time"

	"go.mau.fi/whatsmeow"
)

const (
	avatarCacheHitTTL  = 30 * time.Minute
	avatarCacheMissTTL = 5 * time.Minute
	avatarCacheMaxSize = 2000
)

type avatarCacheEntry struct {
	url       string
	expiresAt time.Time
}

type SystemHandler struct {
	handler     *Handler
	avatarMu    sync.RWMutex
	avatarCache map[string]avatarCacheEntry
}

func NewSystemHandler(h *Handler) *SystemHandler {
	return &SystemHandler{
		handler:     h,
		avatarCache: make(map[string]avatarCacheEntry),
	}
}

func (sh *SystemHandler) GetStatus(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")

	isLoggedIn := false
	if sh.handler.client != nil {
		isLoggedIn = sh.handler.client.IsLoggedIn()
	}

	phone := ""
	if isLoggedIn {
		phone = sh.handler.client.Phone()
	}

	sh.handler.sendJSON(w, map[string]interface{}{
		"isLoggedIn": isLoggedIn,
		"phone":      phone,
	})
}

func (sh *SystemHandler) Logout(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")

	if r.Method == "OPTIONS" {
		w.WriteHeader(http.StatusOK)
		return
	}

	if sh.handler.client == nil {
		sh.handler.sendError(w, http.StatusInternalServerError, "WhatsApp client not initialized")
		return
	}

	var err error
	if sh.handler.accounts != nil {
		err = sh.handler.accounts.Logout()
	} else {
		err = sh.handler.client.Logout()
	}
	if err != nil {
		sh.handler.sendError(w, http.StatusInternalServerError, err.Error())
		return
	}

	sh.handler.sendSuccess(w, nil)
}

func (sh *SystemHandler) AvatarProxy(w http.ResponseWriter, r *http.Request) {
	jid := sh.handler.getJID(r, "jid")
	now := time.Now()

	sh.avatarMu.RLock()
	entry, cached := sh.avatarCache[jid]
	sh.avatarMu.RUnlock()
	if cached && now.Before(entry.expiresAt) {
		if entry.url == "" {
			http.Error(w, "Avatar not found", http.StatusNotFound)
			return
		}
		http.Redirect(w, r, entry.url, http.StatusFound)
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	avatarURL, err := sh.handler.client.GetProfilePictureInfo(ctx, jid)
	ttl := avatarCacheHitTTL
	if err != nil || avatarURL == "" {
		avatarURL = ""
		ttl = avatarCacheMissTTL
	}

	// Don't poison the negative cache on caller cancellation or transient timeouts.
	if ctx.Err() == nil && cacheableAvatar(avatarURL, err) {
		sh.avatarMu.Lock()
		if len(sh.avatarCache) >= avatarCacheMaxSize {
			for k, v := range sh.avatarCache {
				if !now.Before(v.expiresAt) {
					delete(sh.avatarCache, k)
				}
			}
			if len(sh.avatarCache) >= avatarCacheMaxSize {
				sh.avatarCache = make(map[string]avatarCacheEntry)
			}
		}
		sh.avatarCache[jid] = avatarCacheEntry{
			url:       avatarURL,
			expiresAt: now.Add(ttl),
		}
		sh.avatarMu.Unlock()
	}

	if avatarURL == "" {
		http.Error(w, "Avatar not found", http.StatusNotFound)
		return
	}

	http.Redirect(w, r, avatarURL, http.StatusFound)
}

func (sh *SystemHandler) HealthCheck(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")

	health := map[string]interface{}{
		"status": "healthy",
	}

	if sh.handler.client != nil {
		health["whatsapp"] = map[string]interface{}{
			"connected": sh.handler.client.IsLoggedIn(),
		}
	} else {
		health["whatsapp"] = map[string]interface{}{
			"connected": false,
			"error":     "client not initialized",
		}
	}

	if sh.handler.msgRepo != nil {
		health["messages"] = map[string]interface{}{
			"available": true,
		}
	} else {
		health["messages"] = map[string]interface{}{
			"available": false,
		}
	}

	if sh.handler.triggerRepo != nil {
		health["triggers"] = map[string]interface{}{
			"available": true,
		}
	} else {
		health["triggers"] = map[string]interface{}{
			"available": false,
		}
	}

	sh.handler.sendJSON(w, health)
}

func cacheableAvatar(url string, err error) bool {
	return (err == nil && url != "") || errors.Is(err, whatsmeow.ErrProfilePictureNotSet)
}

package handler

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"sync"
	"time"

	"go.mau.fi/whatsmeow"

	"wa-bot/internal/platform/httpx"
	"wa-bot/internal/platform/whatsapp"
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

type Handler struct {
	client *whatsapp.WhatsAppClient

	hasMessages       bool
	hasTriggers       bool
	botAvatarResolver func(ctx context.Context, jid string) (localURL string, handled bool)
	avatarMu          sync.RWMutex
	avatarCache       map[string]avatarCacheEntry
}

func NewHandler(client *whatsapp.WhatsAppClient, hasMessages, hasTriggers bool) *Handler {
	return &Handler{
		client: client,

		hasMessages: hasMessages,
		hasTriggers: hasTriggers,
		avatarCache: make(map[string]avatarCacheEntry),
	}
}

// SetBotAvatarResolver overrides WhatsApp profile picture lookup for managed
// bot JIDs (such as Muse) so identity changes and setting toggles take effect
// immediately without hitting the in-memory avatar cache.
func (sh *Handler) SetBotAvatarResolver(fn func(ctx context.Context, jid string) (localURL string, handled bool)) {
	sh.avatarMu.Lock()
	sh.botAvatarResolver = fn
	sh.avatarMu.Unlock()
}

// InvalidateAvatar removes any cached avatar lookup for jid.
func (sh *Handler) InvalidateAvatar(jid string) {
	sh.avatarMu.Lock()
	delete(sh.avatarCache, jid)
	sh.avatarMu.Unlock()
}

func (sh *Handler) AvatarProxy(w http.ResponseWriter, r *http.Request) {
	jid := httpx.PathVar(r, "jid")
	now := time.Now()

	sh.avatarMu.RLock()
	resolver := sh.botAvatarResolver
	sh.avatarMu.RUnlock()
	if resolver != nil {
		if localURL, handled := resolver(r.Context(), jid); handled {
			w.Header().Set("Cache-Control", "no-store")
			if localURL == "" {
				http.Error(w, "Avatar not found", http.StatusNotFound)
				return
			}
			target := localURL
			if strings.HasPrefix(target, "/media/") {
				target = "/api" + target
			}
			http.Redirect(w, r, target, http.StatusFound)
			return
		}
	}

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

	avatarURL, err := sh.client.GetProfilePictureInfo(ctx, jid)
	ttl := avatarCacheHitTTL
	if err != nil || avatarURL == "" {
		avatarURL = ""
		ttl = avatarCacheMissTTL
	}

	if ctx.Err() == nil && CacheableAvatar(avatarURL, err) {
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

func (sh *Handler) HealthCheck(w http.ResponseWriter, r *http.Request) {
	health := map[string]interface{}{"status": "healthy"}
	if sh.client != nil {
		health["whatsapp"] = map[string]interface{}{"connected": sh.client.IsLoggedIn()}
	} else {
		health["whatsapp"] = map[string]interface{}{"connected": false, "error": "client not initialized"}
	}
	health["messages"] = map[string]interface{}{"available": sh.hasMessages}
	health["triggers"] = map[string]interface{}{"available": sh.hasTriggers}
	httpx.WriteJSON(w, health)
}

// CacheableAvatar reports whether an avatar lookup result should be cached.
func CacheableAvatar(url string, err error) bool {
	return (err == nil && url != "") || errors.Is(err, whatsmeow.ErrProfilePictureNotSet)
}

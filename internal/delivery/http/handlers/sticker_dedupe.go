package handlers

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net/http"
	"strings"
	"sync"
)

var (
	stickerHashMu    sync.RWMutex
	stickerHashCache = make(map[string]string)
)

func (sh *StickerHandler) stickerContentHash(ctx context.Context, mediaURL string) string {
	if mediaURL == "" || sh.handler.storage == nil {
		return mediaURL
	}
	stickerHashMu.RLock()
	if cached, ok := stickerHashCache[mediaURL]; ok {
		stickerHashMu.RUnlock()
		return cached
	}
	stickerHashMu.RUnlock()

	key := strings.TrimPrefix(mediaURL, "/media/")
	key = strings.TrimPrefix(key, "/")
	if key == "" {
		return mediaURL
	}
	reader, err := sh.handler.storage.Get(ctx, key)
	if err != nil {
		return mediaURL
	}
	defer reader.Close()

	h := sha256.New()
	if _, err := io.Copy(h, reader); err != nil {
		return mediaURL
	}
	digest := hex.EncodeToString(h.Sum(nil))
	stickerHashMu.Lock()
	stickerHashCache[mediaURL] = digest
	stickerHashMu.Unlock()
	return digest
}

func (sh *StickerHandler) dedupeStickers(ctx context.Context, stickers []map[string]interface{}, limit int) []map[string]interface{} {
	if len(stickers) <= 1 {
		return stickers
	}
	seen := make(map[string]int, len(stickers))
	out := make([]map[string]interface{}, 0, len(stickers))
	for _, entry := range stickers {
		mediaURL, _ := entry["mediaUrl"].(string)
		key := sh.stickerContentHash(ctx, mediaURL)
		if idx, exists := seen[key]; exists {
			if _, hasAudio := out[idx]["audioUrl"]; !hasAudio {
				if audioURL, ok := entry["audioUrl"].(string); ok && audioURL != "" {
					out[idx]["audioUrl"] = audioURL
				}
			}
			continue
		}
		seen[key] = len(out)
		out = append(out, entry)
		if limit > 0 && len(out) >= limit {
			break
		}
	}
	return out
}

// GetFavoritesDeduped returns favorite/starred stickers deduplicated by file content hash.
func (sh *StickerHandler) GetFavoritesDeduped(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")

	if sh.handler.msgRepo == nil {
		sh.handler.sendError(w, http.StatusInternalServerError, "Message repository not configured")
		return
	}

	stickers, err := sh.handler.msgRepo.GetFavoriteStickers()
	if err != nil {
		sh.handler.sendError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if stickers == nil {
		stickers = []map[string]interface{}{}
	} else {
		stickers = sh.dedupeStickers(r.Context(), stickers, 0)
		sh.warmStickerThumbs(stickers, 24)
	}
	sh.handler.sendJSON(w, stickers)
}

// GetRecentDeduped returns recently sent stickers deduplicated by file content hash.
func (sh *StickerHandler) GetRecentDeduped(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")

	if sh.handler.msgRepo == nil {
		sh.handler.sendError(w, http.StatusInternalServerError, "Message repository not configured")
		return
	}

	stickers, err := sh.handler.msgRepo.GetRecentStickers(240)
	if err != nil {
		sh.handler.sendError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if stickers == nil {
		stickers = []map[string]interface{}{}
	} else {
		stickers = sh.dedupeStickers(r.Context(), stickers, 60)
		sh.warmStickerThumbs(stickers, 24)
	}
	sh.handler.sendJSON(w, stickers)
}

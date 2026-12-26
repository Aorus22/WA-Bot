package handler

import (
	"net/http"
	"net/url"
	"strings"
	"time"

	platformmedia "wa-bot/internal/platform/media"
	"wa-bot/internal/platform/storage"
)

// OnDemandMediaHandler fetches historical media on demand for signed public URLs.
type OnDemandMediaHandler func(w http.ResponseWriter, r *http.Request, chatID, messageID string)

type Handler struct {
	storage  storage.StorageRepository
	onDemand OnDemandMediaHandler
}

func NewHandler(storage storage.StorageRepository, onDemand OnDemandMediaHandler) *Handler {
	return &Handler{storage: storage, onDemand: onDemand}
}

func ParseOnDemandMediaKey(key string) (chatID, messageID string, ok bool) {
	parts := strings.Split(strings.Trim(key, "/"), "/")
	if len(parts) == 5 && parts[0] == "chats" && parts[2] == "messages" && parts[4] == "media" && parts[1] != "" && parts[3] != "" {
		return parts[1], parts[3], true
	}
	return "", "", false
}

func (m *Handler) PublicMediaFile(w http.ResponseWriter, req *http.Request) {
	q := req.URL.Query()
	key, ok := platformmedia.VerifySignedMedia(req.URL.Path, q.Get("exp"), q.Get("sig"), time.Now())
	if !ok {
		http.Error(w, "invalid or expired media link", http.StatusForbidden)
		return
	}
	w.Header().Set("Cache-Control", "private, max-age=60")
	if chatID, messageID, isOnDemand := ParseOnDemandMediaKey(key); isOnDemand && m.onDemand != nil {
		m.onDemand(w, req, chatID, messageID)
		return
	}
	m.storage.ServeMedia(w, req, key)
}

func (m *Handler) MediaFile(w http.ResponseWriter, req *http.Request) {
	filename := req.URL.Path
	decodedFilename, err := url.QueryUnescape(filename)
	if err != nil {
		decodedFilename = filename
	}
	m.storage.ServeMedia(w, req, decodedFilename)
}

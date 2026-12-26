package handler

import (
	"net/http"

	"wa-bot/internal/platform/httpx"
	"wa-bot/internal/platform/msgstore"
	"wa-bot/internal/platform/storage"
)

type StorageUsageHandler struct {
	ms      *msgstore.Store
	storage storage.StorageRepository
}

func NewStorageUsageHandler(ms *msgstore.Store, storage storage.StorageRepository) *StorageUsageHandler {
	return &StorageUsageHandler{ms: ms, storage: storage}
}

type storageUsage struct {
	ChatBytes  *int64 `json:"chatBytes"`
	MediaBytes *int64 `json:"mediaBytes"`
}

func (h *StorageUsageHandler) Get(w http.ResponseWriter, r *http.Request) {
	var usage storageUsage
	if h.ms != nil {
		if size, err := h.ms.DatabaseSize(); err == nil {
			usage.ChatBytes = &size
		}
	}
	if sizer, ok := h.storage.(storage.MediaSizer); ok {
		if size, known, err := sizer.MediaSize(r.Context()); err == nil && known {
			usage.MediaBytes = &size
		}
	}
	httpx.WriteJSON(w, usage)
}

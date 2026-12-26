package handler

import (
	"encoding/json"
	"io"
	"net/http"
	"time"

	chatrepo "wa-bot/internal/modules/chat/repository"
	"wa-bot/internal/platform/httpx"
)

type HistorySyncService interface {
	Start(opts chatrepo.HistorySyncOptions) (chatrepo.HistorySyncStatus, error)
	Resume() (chatrepo.HistorySyncStatus, error)
	Cancel() (chatrepo.HistorySyncStatus, error)
	Status() chatrepo.HistorySyncStatus
}

type HistorySyncHandler struct{ svc HistorySyncService }

func NewHistorySyncHandler(svc HistorySyncService) *HistorySyncHandler {
	return &HistorySyncHandler{svc: svc}
}

// historySyncRequest is the optional body of POST /api/history-sync. An empty
// body keeps the original behaviour: up to 50 older messages per chat.
type historySyncRequest struct {
	// PerChat caps the older messages added per chat (0 = no cap).
	PerChat int `json:"perChat"`
	// SinceDays only goes back this many days (0 = no time limit).
	SinceDays int `json:"sinceDays"`
	// All syncs everything the phone will give: no cap and no time limit.
	All bool `json:"all"`
	// RetryFinished also asks again for chats an earlier sync found to be at
	// the start of their history (or that the phone never answered for).
	RetryFinished bool `json:"retryFinished"`
	// Resume continues the stopped or interrupted sync instead of starting
	// one; the other fields are then ignored.
	Resume bool `json:"resume"`
}

const maxHistoryPerChat = 100000
const maxHistorySinceDays = 36500

func (h *HistorySyncHandler) Start(w http.ResponseWriter, r *http.Request) {
	if h.svc == nil {
		httpx.WriteError(w, http.StatusServiceUnavailable, "history sync is not configured")
		return
	}
	var req historySyncRequest
	if r.Body != nil {
		if err := json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&req); err != nil && err != io.EOF {
			httpx.WriteError(w, http.StatusBadRequest, "invalid request body")
			return
		}
	}
	if req.Resume {
		h.resume(w)
		return
	}
	if req.PerChat < 0 || req.PerChat > maxHistoryPerChat || req.SinceDays < 0 || req.SinceDays > maxHistorySinceDays {
		httpx.WriteError(w, http.StatusBadRequest, "perChat or sinceDays out of range")
		return
	}
	opts := chatrepo.HistorySyncOptions{PerChat: req.PerChat, All: req.All, IncludeExhausted: req.RetryFinished}
	if req.SinceDays > 0 {
		opts.SinceMs = time.Now().Add(-time.Duration(req.SinceDays) * 24 * time.Hour).UnixMilli()
	}
	status, err := h.svc.Start(opts)
	if err != nil {
		if status.State == "running" || status.State == "cancelling" {
			httpx.WriteJSONStatus(w, http.StatusConflict, status)
		} else {
			httpx.WriteJSONStatus(w, http.StatusServiceUnavailable, map[string]interface{}{
				"error":  err.Error(),
				"status": status,
			})
		}
		return
	}
	httpx.WriteJSONStatus(w, http.StatusAccepted, status)
}

func (h *HistorySyncHandler) resume(w http.ResponseWriter) {
	status, err := h.svc.Resume()
	switch {
	case err == nil:
		httpx.WriteJSONStatus(w, http.StatusAccepted, status)
	case status.State == "running" || status.State == "cancelling":
		httpx.WriteJSONStatus(w, http.StatusConflict, status)
	case status.Resumable:
		// There is something to resume but it cannot run now (e.g. not connected).
		httpx.WriteJSONStatus(w, http.StatusServiceUnavailable, map[string]interface{}{"error": err.Error(), "status": status})
	default:
		httpx.WriteJSONStatus(w, http.StatusBadRequest, map[string]interface{}{"error": err.Error(), "status": status})
	}
}

// Cancel stops the running sync after the batch it is importing.
func (h *HistorySyncHandler) Cancel(w http.ResponseWriter, _ *http.Request) {
	if h.svc == nil {
		httpx.WriteError(w, http.StatusServiceUnavailable, "history sync is not configured")
		return
	}
	status, err := h.svc.Cancel()
	if err != nil {
		httpx.WriteJSONStatus(w, http.StatusConflict, status)
		return
	}
	httpx.WriteJSONStatus(w, http.StatusAccepted, status)
}

func (h *HistorySyncHandler) Status(w http.ResponseWriter, _ *http.Request) {
	if h.svc == nil {
		httpx.WriteError(w, http.StatusServiceUnavailable, "history sync is not configured")
		return
	}
	httpx.WriteJSON(w, h.svc.Status())
}

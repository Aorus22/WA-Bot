package handler

import (
	"encoding/json"
	"io"
	"net/http"

	chatrepo "wa-bot/internal/modules/chat/repository"
	"wa-bot/internal/platform/httpx"
)

type HistoryMediaService interface {
	Start(opts chatrepo.HistoryMediaOptions) (chatrepo.HistoryMediaStatus, error)
	Resume() (chatrepo.HistoryMediaStatus, error)
	Cancel() (chatrepo.HistoryMediaStatus, error)
	Status() chatrepo.HistoryMediaStatus
}

type HistoryMediaHandler struct{ svc HistoryMediaService }

func NewHistoryMediaHandler(svc HistoryMediaService) *HistoryMediaHandler {
	return &HistoryMediaHandler{svc: svc}
}

type historyMediaRequest struct {
	// Types are the kinds of media to download: image, sticker, audio, video, document.
	Types []string `json:"types"`
	// RetryUnavailable also tries media an earlier download found to be gone.
	RetryUnavailable bool `json:"retryUnavailable"`
	// AskPhone asks the phone to upload media again when WhatsApp's servers no
	// longer have it.
	AskPhone bool `json:"askPhone"`
	// Resume continues the stopped or interrupted download instead of starting
	// one; the other fields are then ignored.
	Resume bool `json:"resume"`
}

func (h *HistoryMediaHandler) Start(w http.ResponseWriter, r *http.Request) {
	if h.svc == nil {
		httpx.WriteError(w, http.StatusServiceUnavailable, "media download is not configured")
		return
	}
	var req historyMediaRequest
	if r.Body != nil {
		if err := json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&req); err != nil && err != io.EOF {
			httpx.WriteError(w, http.StatusBadRequest, "invalid request body")
			return
		}
	}
	var (
		status chatrepo.HistoryMediaStatus
		err    error
	)
	if req.Resume {
		status, err = h.svc.Resume()
	} else {
		status, err = h.svc.Start(chatrepo.HistoryMediaOptions{Types: req.Types, RetryUnavailable: req.RetryUnavailable, AskPhone: req.AskPhone})
	}
	switch {
	case err == nil:
		httpx.WriteJSONStatus(w, http.StatusAccepted, status)
	case status.State == "running" || status.State == "cancelling":
		httpx.WriteJSONStatus(w, http.StatusConflict, status)
	case req.Resume && !status.Resumable:
		httpx.WriteJSONStatus(w, http.StatusBadRequest, map[string]interface{}{"error": err.Error(), "status": status})
	case !req.Resume && h.historyMediaOptionsInvalid(req.Types):
		httpx.WriteJSONStatus(w, http.StatusBadRequest, map[string]interface{}{"error": err.Error(), "status": status})
	default:
		// Something that cannot run now, e.g. WhatsApp is not connected.
		httpx.WriteJSONStatus(w, http.StatusServiceUnavailable, map[string]interface{}{"error": err.Error(), "status": status})
	}
}

// historyMediaOptionsInvalid: the request names no kind of media, or one that does not exist.
func (h *HistoryMediaHandler) historyMediaOptionsInvalid(types []string) bool {
	if len(types) == 0 {
		return true
	}
	for _, kind := range types {
		if _, ok := chatrepo.HistoryMediaGroups[kind]; !ok {
			return true
		}
	}
	return false
}

// Cancel stops the download after the files being fetched.
func (h *HistoryMediaHandler) Cancel(w http.ResponseWriter, _ *http.Request) {
	if h.svc == nil {
		httpx.WriteError(w, http.StatusServiceUnavailable, "media download is not configured")
		return
	}
	status, err := h.svc.Cancel()
	if err != nil {
		httpx.WriteJSONStatus(w, http.StatusConflict, status)
		return
	}
	httpx.WriteJSONStatus(w, http.StatusAccepted, status)
}

func (h *HistoryMediaHandler) Status(w http.ResponseWriter, _ *http.Request) {
	if h.svc == nil {
		httpx.WriteError(w, http.StatusServiceUnavailable, "media download is not configured")
		return
	}
	httpx.WriteJSON(w, h.svc.Status())
}

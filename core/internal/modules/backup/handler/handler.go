package handler

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"wa-bot/internal/modules/backup/service"
	"wa-bot/internal/platform/httpx"
)

type Handler struct {
	svc *service.Service
}

func NewHandler(svc *service.Service) *Handler {
	return &Handler{svc: svc}
}

func (bh *Handler) requireService(w http.ResponseWriter) *service.Service {
	if bh.svc == nil {
		httpx.WriteError(w, http.StatusNotImplemented, "backup is not available")
		return nil
	}
	return bh.svc
}

func (bh *Handler) Run(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodOptions {
		w.WriteHeader(http.StatusOK)
		return
	}
	svc := bh.requireService(w)
	if svc == nil {
		return
	}
	var req struct {
		Target string `json:"target"`
		Keep   int    `json:"keep"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := svc.Start(strings.TrimSpace(req.Target), req.Keep); err != nil {
		httpx.WriteError(w, http.StatusConflict, err.Error())
		return
	}
	httpx.WriteSuccess(w, nil)
}

func (bh *Handler) Status(w http.ResponseWriter, r *http.Request) {
	if svc := bh.requireService(w); svc != nil {
		httpx.WriteJSON(w, svc.Status())
	}
}

func (bh *Handler) List(w http.ResponseWriter, r *http.Request) {
	svc := bh.requireService(w)
	if svc == nil {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	list, err := svc.List(ctx, strings.TrimSpace(r.URL.Query().Get("target")))
	if err != nil {
		httpx.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	if list == nil {
		list = []service.Entry{}
	}
	httpx.WriteJSON(w, list)
}

func (bh *Handler) Restore(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodOptions {
		w.WriteHeader(http.StatusOK)
		return
	}
	svc := bh.requireService(w)
	if svc == nil {
		return
	}
	var req struct {
		Target  string `json:"target"`
		Account string `json:"account"`
		ID      string `json:"id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := svc.StartRestore(strings.TrimSpace(req.Target), strings.TrimSpace(req.Account), strings.TrimSpace(req.ID)); err != nil {
		httpx.WriteError(w, http.StatusConflict, err.Error())
		return
	}
	httpx.WriteSuccess(w, nil)
}

func (bh *Handler) RestoreStatus(w http.ResponseWriter, r *http.Request) {
	if svc := bh.requireService(w); svc != nil {
		httpx.WriteJSON(w, svc.RestoreStatus())
	}
}

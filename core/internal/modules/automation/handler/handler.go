package handler

import (
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"wa-bot/internal/modules/automation/dto"
	"wa-bot/internal/modules/automation/model"
	"wa-bot/internal/modules/automation/repository"
	"wa-bot/internal/platform/httpx"
)

type Handler struct {
	repo repository.Repository
	lua  LuaRunner
}

func NewHandler(repo repository.Repository, lua LuaRunner) *Handler {
	return &Handler{repo: repo, lua: lua}
}

func (h *Handler) GetTriggers(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	if h.repo == nil {
		httpx.WriteError(w, http.StatusInternalServerError, "Repository not configured")
		return
	}
	triggers, err := h.repo.GetAll(r.Context())
	if err != nil {
		httpx.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if triggers == nil {
		triggers = []*model.Trigger{}
	}
	httpx.WriteJSON(w, triggers)
}

func (h *Handler) CreateTrigger(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	if r.Method == http.MethodOptions {
		w.WriteHeader(http.StatusOK)
		return
	}
	var t model.Trigger
	if err := json.NewDecoder(r.Body).Decode(&t); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	if t.ID == "" {
		t.ID = fmt.Sprintf("%d", time.Now().UnixMilli())
	}
	if err := h.repo.Create(r.Context(), &t); err != nil {
		httpx.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}
	httpx.WriteJSONStatus(w, http.StatusCreated, t)
}

func (h *Handler) UpdateTrigger(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	if r.Method == http.MethodOptions {
		w.WriteHeader(http.StatusOK)
		return
	}
	id := httpx.PathVar(r, "id")
	var t model.Trigger
	if err := json.NewDecoder(r.Body).Decode(&t); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	t.ID = id
	if err := h.repo.Update(r.Context(), &t); err != nil {
		httpx.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}
	httpx.WriteJSON(w, t)
}

func (h *Handler) DeleteTrigger(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	if r.Method == http.MethodOptions {
		w.WriteHeader(http.StatusOK)
		return
	}
	id := httpx.PathVar(r, "id")
	if err := h.repo.Delete(r.Context(), id); err != nil {
		httpx.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}
	httpx.WriteSuccess(w, nil)
}

func (h *Handler) DeleteAllTriggers(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	if r.Method == http.MethodOptions {
		w.WriteHeader(http.StatusOK)
		return
	}
	if err := h.repo.DeleteAll(r.Context()); err != nil {
		httpx.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}
	httpx.WriteSuccess(w, nil)
}

func (h *Handler) TestTrigger(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	if r.Method == http.MethodOptions {
		w.WriteHeader(http.StatusOK)
		return
	}
	if h.lua == nil {
		httpx.WriteError(w, http.StatusInternalServerError, "Lua service not initialized")
		return
	}
	var req dto.TestTriggerRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	result, err := h.lua.TestTrigger(r.Context(), req.Pattern, req.Script, req.Message)
	if err != nil {
		httpx.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}
	httpx.WriteJSON(w, result)
}

package handler

import (
	"net/http"

	"github.com/google/uuid"
	"github.com/gorilla/mux"

	"wa-bot/internal/modules/cron/model"
	"wa-bot/internal/modules/cron/repository"
	"wa-bot/internal/modules/cron/service"
	"wa-bot/internal/platform/httpx"
)

type Handler struct {
	repo      repository.Repository
	scheduler *service.Scheduler
	runner    service.ScriptRunner
}

func NewHandler(repo repository.Repository, scheduler *service.Scheduler, runner service.ScriptRunner) *Handler {
	return &Handler{
		repo:      repo,
		scheduler: scheduler,
		runner:    runner,
	}
}

func (h *Handler) GetAll(w http.ResponseWriter, r *http.Request) {
	jobs, err := h.repo.GetAllCron(r.Context())
	if err != nil {
		httpx.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}
	httpx.WriteJSON(w, jobs)
}

func (h *Handler) Create(w http.ResponseWriter, r *http.Request) {
	var job model.CronJob
	if err := httpx.ReadJSON(r, &job); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	job.ID = uuid.New().String()
	if err := h.repo.CreateCron(r.Context(), &job); err != nil {
		httpx.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}
	_ = h.scheduler.Reload()
	httpx.WriteJSONStatus(w, http.StatusCreated, job)
}

func (h *Handler) Update(w http.ResponseWriter, r *http.Request) {
	id := mux.Vars(r)["id"]
	var job model.CronJob
	if err := httpx.ReadJSON(r, &job); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	job.ID = id
	if err := h.repo.UpdateCron(r.Context(), &job); err != nil {
		httpx.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}
	_ = h.scheduler.Reload()
	httpx.WriteJSON(w, job)
}

func (h *Handler) Delete(w http.ResponseWriter, r *http.Request) {
	id := mux.Vars(r)["id"]
	if err := h.repo.DeleteCron(r.Context(), id); err != nil {
		httpx.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}
	_ = h.scheduler.Reload()
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) DeleteAll(w http.ResponseWriter, r *http.Request) {
	if err := h.repo.DeleteAllCron(r.Context()); err != nil {
		httpx.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}
	_ = h.scheduler.Reload()
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) Test(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Script string `json:"script"`
	}
	if err := httpx.ReadJSON(r, &req); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	go h.runner.RunCronScript(r.Context(), req.Script)
	httpx.WriteJSON(w, map[string]string{"status": "started"})
}

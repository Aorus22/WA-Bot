package handler

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/mux"

	autmodel "wa-bot/internal/modules/automation/model"
	"wa-bot/internal/modules/webhook/model"
	"wa-bot/internal/modules/webhook/repository"
	"wa-bot/internal/platform/httpx"
)

type ScriptExecutor interface {
	ExecuteWebhook(ctx context.Context, webhook *autmodel.WebhookScript, r *http.Request) (int, map[string]interface{})
}

type Handler struct {
	repo     repository.Repository
	logRepo  repository.LogRepository
	executor ScriptExecutor
}

func NewHandler(repo repository.Repository, logRepo repository.LogRepository, executor ScriptExecutor) *Handler {
	return &Handler{repo: repo, logRepo: logRepo, executor: executor}
}

var validPathRegex = regexp.MustCompile(`^[a-zA-Z0-9._-]+$`)

func (h *Handler) GetAll(w http.ResponseWriter, r *http.Request) {
	webhooks, err := h.repo.GetAllWebhooks(r.Context())
	if err != nil {
		httpx.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}
	httpx.WriteJSON(w, webhooks)
}

func (h *Handler) Create(w http.ResponseWriter, r *http.Request) {
	var webhook model.Webhook
	if err := httpx.ReadJSON(r, &webhook); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	if webhook.Path == "" {
		httpx.WriteError(w, http.StatusBadRequest, "path is required")
		return
	}
	if !validPathRegex.MatchString(webhook.Path) {
		httpx.WriteError(w, http.StatusBadRequest, "path must only contain alphanumeric characters, dots, hyphens, and underscores")
		return
	}
	webhook.ID = uuid.New().String()
	if err := h.repo.CreateWebhook(r.Context(), &webhook); err != nil {
		httpx.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}
	httpx.WriteJSONStatus(w, http.StatusCreated, webhook)
}

func (h *Handler) Update(w http.ResponseWriter, r *http.Request) {
	id := mux.Vars(r)["id"]
	var webhook model.Webhook
	if err := httpx.ReadJSON(r, &webhook); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	if webhook.Path != "" && !validPathRegex.MatchString(webhook.Path) {
		httpx.WriteError(w, http.StatusBadRequest, "path must only contain alphanumeric characters, dots, hyphens, and underscores")
		return
	}
	webhook.ID = id
	if err := h.repo.UpdateWebhook(r.Context(), &webhook); err != nil {
		httpx.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}
	httpx.WriteJSON(w, webhook)
}

func (h *Handler) Delete(w http.ResponseWriter, r *http.Request) {
	id := mux.Vars(r)["id"]
	if err := h.repo.DeleteWebhook(r.Context(), id); err != nil {
		httpx.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) DeleteAll(w http.ResponseWriter, r *http.Request) {
	if err := h.repo.DeleteAllWebhooks(r.Context()); err != nil {
		httpx.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) Test(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Path   string `json:"path"`
		Script string `json:"script"`
		Method string `json:"method"`
		Body   string `json:"body"`
	}
	if err := httpx.ReadJSON(r, &req); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	if req.Method == "" {
		req.Method = http.MethodPost
	}
	mockReq, _ := http.NewRequest(req.Method, "/webhook/"+req.Path, strings.NewReader(req.Body))
	mockReq.Header.Set("Content-Type", "application/json")
	status, result := h.executor.ExecuteWebhook(r.Context(), &autmodel.WebhookScript{Path: req.Path, Script: req.Script}, mockReq)
	httpx.WriteJSONStatus(w, status, result)
}

func (h *Handler) ExecuteWebhook(w http.ResponseWriter, r *http.Request) {
	path := mux.Vars(r)["path"]
	webhook, err := h.repo.GetWebhookByPath(r.Context(), path)
	if err != nil {
		httpx.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if webhook == nil {
		httpx.WriteJSONStatus(w, http.StatusNotFound, map[string]string{"error": "webhook not found"})
		return
	}
	if !webhook.IsActive {
		httpx.WriteJSONStatus(w, http.StatusGone, map[string]string{"error": "webhook is disabled"})
		return
	}
	if webhook.Secret != "" {
		secret := r.Header.Get("X-Webhook-Secret")
		if secret == "" {
			secret = r.URL.Query().Get("secret")
		}
		if secret != webhook.Secret {
			httpx.WriteJSONStatus(w, http.StatusUnauthorized, map[string]string{"error": "invalid secret"})
			return
		}
	}

	bodyBytes, _ := io.ReadAll(r.Body)
	if strings.HasPrefix(r.Header.Get("Content-Type"), "application/x-www-form-urlencoded") {
		if form, err := url.ParseQuery(string(bodyBytes)); err == nil {
			if payload := form.Get("payload"); payload != "" {
				bodyBytes = []byte(payload)
			}
		}
	}
	r.Body = io.NopCloser(bytes.NewReader(bodyBytes))

	status, result := h.executor.ExecuteWebhook(r.Context(), &autmodel.WebhookScript{Path: webhook.Path, Script: webhook.Script}, r)

	headersMap := make(map[string]string)
	for k, vals := range r.Header {
		if len(vals) > 0 {
			headersMap[k] = vals[0]
		}
	}
	headersJSON, _ := json.Marshal(headersMap)
	sourceIP := r.RemoteAddr
	if idx := strings.LastIndex(sourceIP, ":"); idx != -1 {
		sourceIP = sourceIP[:idx]
	}
	_ = h.logRepo.CreateWebhookLog(r.Context(), &model.WebhookLog{
		ID:          uuid.New().String(),
		WebhookID:   webhook.ID,
		WebhookPath: webhook.Path,
		SourceIP:    sourceIP,
		Method:      r.Method,
		Headers:     string(headersJSON),
		Body:        string(bodyBytes),
		QueryParams: r.URL.RawQuery,
		StatusCode:  status,
		CreatedAt:   time.Now().Unix(),
	})

	httpx.WriteJSONStatus(w, status, result)
}

func (h *Handler) GetLogs(w http.ResponseWriter, r *http.Request) {
	webhookID := r.URL.Query().Get("webhook_id")
	limit := 50
	offset := 0
	if l, err := strconv.Atoi(r.URL.Query().Get("limit")); err == nil && l > 0 {
		limit = l
	}
	if o, err := strconv.Atoi(r.URL.Query().Get("offset")); err == nil && o >= 0 {
		offset = o
	}
	logs, err := h.logRepo.GetAllWebhookLogs(r.Context(), webhookID, limit, offset)
	if err != nil {
		httpx.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}
	total, _ := h.logRepo.GetWebhookLogCount(r.Context(), webhookID)
	httpx.WriteJSON(w, map[string]interface{}{
		"logs":   logs,
		"total":  total,
		"limit":  limit,
		"offset": offset,
	})
}

func (h *Handler) DeleteAllLogs(w http.ResponseWriter, r *http.Request) {
	if err := h.logRepo.DeleteAllWebhookLogs(r.Context()); err != nil {
		httpx.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

package handler

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"net/http"
	"time"

	"wa-bot/internal/modules/apikey/middleware"
	"wa-bot/internal/modules/apikey/model"
	"wa-bot/internal/modules/apikey/repository"
	"wa-bot/internal/platform/httpx"
)

const maxAPIKeyBodyBytes = 64 << 10

type Handler struct {
	repo repository.Repository
}

func NewHandler(repo repository.Repository) *Handler {
	return &Handler{repo: repo}
}

func (h *Handler) List(w http.ResponseWriter, r *http.Request) {
	keys, err := h.repo.GetAPIKeys(r.Context())
	if err != nil {
		httpx.WriteError(w, http.StatusInternalServerError, "failed_to_list_api_keys")
		return
	}
	type keyView struct {
		ID         string   `json:"id"`
		Name       string   `json:"name"`
		Prefix     string   `json:"prefix"`
		Scopes     []string `json:"scopes"`
		IsActive   bool     `json:"is_active"`
		CreatedAt  int64    `json:"created_at"`
		LastUsedAt *int64   `json:"last_used_at,omitempty"`
		RevokedAt  *int64   `json:"revoked_at,omitempty"`
	}
	out := make([]keyView, 0, len(keys))
	for _, k := range keys {
		out = append(out, keyView{
			ID:         k.ID,
			Name:       k.Name,
			Prefix:     k.Prefix,
			Scopes:     k.Scopes,
			IsActive:   k.IsActive,
			CreatedAt:  k.CreatedAt,
			LastUsedAt: k.LastUsedAt,
			RevokedAt:  k.RevokedAt,
		})
	}
	httpx.WriteJSON(w, map[string]interface{}{"api_keys": out})
}

func (h *Handler) Create(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxAPIKeyBodyBytes)
	var req model.CreateAPIKeyRequest
	if err := httpx.ReadJSON(r, &req); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if req.Name == "" {
		httpx.WriteError(w, http.StatusBadRequest, "name_required")
		return
	}
	scopes := req.Scopes
	if len(scopes) == 0 {
		scopes = []string{"calls:read", "calls:write"}
	}
	token, err := generateAPIKey()
	if err != nil {
		httpx.WriteError(w, http.StatusInternalServerError, "failed_to_generate_key")
		return
	}
	keyID, err := generateAPIKeyID()
	if err != nil {
		httpx.WriteError(w, http.StatusInternalServerError, "failed_to_generate_key")
		return
	}
	apiKey := &model.APIKey{
		ID:        keyID,
		Name:      req.Name,
		Prefix:    token[:len("wab_")+4],
		KeyHash:   middleware.HashAPIKey(token),
		Scopes:    scopes,
		IsActive:  true,
		CreatedAt: time.Now().UnixMilli(),
	}
	if err := h.repo.CreateAPIKey(r.Context(), apiKey); err != nil {
		httpx.WriteError(w, http.StatusInternalServerError, "failed_to_create_api_key")
		return
	}
	httpx.WriteJSONStatus(w, http.StatusCreated, model.CreateAPIKeyResponse{
		ID:     apiKey.ID,
		Name:   apiKey.Name,
		Prefix: apiKey.Prefix,
		Key:    token,
	})
}

func (h *Handler) Revoke(w http.ResponseWriter, r *http.Request) {
	id := httpx.PathVar(r, "id")
	if err := h.repo.RevokeAPIKey(r.Context(), id, time.Now().UnixMilli()); err != nil {
		httpx.WriteError(w, http.StatusInternalServerError, "failed_to_revoke_api_key")
		return
	}
	httpx.WriteJSON(w, map[string]string{"status": "revoked"})
}

func (h *Handler) Delete(w http.ResponseWriter, r *http.Request) {
	id := httpx.PathVar(r, "id")
	if err := h.repo.DeleteAPIKey(r.Context(), id); err != nil {
		httpx.WriteError(w, http.StatusInternalServerError, "failed_to_delete_api_key")
		return
	}
	httpx.WriteJSON(w, map[string]string{"status": "deleted"})
}

func generateAPIKey() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return "wab_" + base64.RawURLEncoding.EncodeToString(b), nil
}

func generateAPIKeyID() (string, error) {
	b := make([]byte, 8)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return fmt.Sprintf("key_%d_%s", time.Now().UnixMilli(), hex.EncodeToString(b)), nil
}

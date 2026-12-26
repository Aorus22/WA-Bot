package middleware

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"strings"
	"time"

	"wa-bot/internal/modules/apikey/model"
	"wa-bot/internal/modules/apikey/repository"
)

type apiKeyCtxKey struct{}

// HashAPIKey returns the SHA-256 hex digest of a key token.
func HashAPIKey(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// Middleware authenticates requests with a bearer API key and enforces scopes.
type Middleware struct {
	repo repository.Repository
}

func NewMiddleware(repo repository.Repository) *Middleware {
	return &Middleware{repo: repo}
}

func (m *Middleware) RequireScope(scope string, next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodOptions {
			next(w, r)
			return
		}
		key, ok := m.authenticate(w, r)
		if !ok {
			return
		}
		if !hasScope(key.Scopes, scope) {
			writeAPIError(w, http.StatusForbidden, "api_scope_denied")
			return
		}
		ctx := context.WithValue(r.Context(), apiKeyCtxKey{}, key)
		next(w, r.WithContext(ctx))
	}
}

func (m *Middleware) authenticate(w http.ResponseWriter, r *http.Request) (*model.APIKey, bool) {
	token, ok := bearerToken(r)
	if !ok {
		writeAPIError(w, http.StatusUnauthorized, "api_key_invalid")
		return nil, false
	}
	key, err := m.repo.FindAPIKeyByHash(r.Context(), HashAPIKey(token))
	if err != nil {
		writeAPIError(w, http.StatusInternalServerError, "internal_error")
		return nil, false
	}
	if key == nil || !key.IsActive {
		writeAPIError(w, http.StatusUnauthorized, "api_key_invalid")
		return nil, false
	}
	if key.RevokedAt != nil {
		writeAPIError(w, http.StatusUnauthorized, "api_key_revoked")
		return nil, false
	}
	_ = m.repo.TouchAPIKey(r.Context(), key.ID, time.Now().UnixMilli())
	return key, true
}

func bearerToken(r *http.Request) (string, bool) {
	auth := r.Header.Get("Authorization")
	parts := strings.SplitN(auth, " ", 2)
	if len(parts) != 2 || !strings.EqualFold(parts[0], "Bearer") || parts[1] == "" {
		return "", false
	}
	return parts[1], true
}

func hasScope(scopes []string, required string) bool {
	for _, s := range scopes {
		if s == required {
			return true
		}
	}
	return false
}

func APIKeyFromContext(ctx context.Context) (*model.APIKey, bool) {
	key, ok := ctx.Value(apiKeyCtxKey{}).(*model.APIKey)
	return key, ok
}

func APIKeyIDFromContext(ctx context.Context) string {
	if key, ok := APIKeyFromContext(ctx); ok && key != nil {
		return key.ID
	}
	return ""
}

func HasScopeFromContext(ctx context.Context, scope string) bool {
	key, ok := APIKeyFromContext(ctx)
	if !ok || key == nil {
		return false
	}
	return hasScope(key.Scopes, scope)
}

func writeAPIError(w http.ResponseWriter, code int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_, _ = w.Write([]byte(`{"error":"` + msg + `"}`))
}

package apikey_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/gorilla/mux"

	"wa-bot/internal/modules/apikey"
	"wa-bot/internal/modules/apikey/model"
	"wa-bot/internal/platform/database"
)

func TestAPIKeyLifecycleAndFailClosedAuth(t *testing.T) {
	t.Setenv("API_SECRET", "")
	appDB, err := database.OpenAppDB(filepath.Join(t.TempDir(), "app.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = appDB.Close() })
	if err := appDB.Migrate(apikey.Migrate); err != nil {
		t.Fatal(err)
	}

	mod := apikey.NewModule(appDB)
	r := mux.NewRouter()
	api := r.PathPrefix("/api").Subrouter()
	mod.RegisterRoutes(api)
	api.HandleFunc("/protected", mod.Middleware.RequireScope("calls:write", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	})).Methods("POST")

	// Missing API_SECRET fails closed.
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/api-keys", nil))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("missing API_SECRET = %d, want 401", rec.Code)
	}

	t.Setenv("API_SECRET", "top-secret")
	req := httptest.NewRequest(http.MethodPost, "/api/api-keys", bytes.NewBufferString(`{"name":"ci","scopes":["calls:read"]}`))
	req.Header.Set("X-API-Secret", "top-secret")
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create = %d %s", rec.Code, rec.Body.String())
	}
	var created model.CreateAPIKeyResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}

	// Read-only key denied write scope.
	req = httptest.NewRequest(http.MethodPost, "/api/protected", nil)
	req.Header.Set("Authorization", "Bearer "+created.Key)
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("scope denied = %d, want 403", rec.Code)
	}

	// Revoke key -> unauthorized on subsequent call.
	req = httptest.NewRequest(http.MethodPost, "/api/api-keys/"+created.ID+"/revoke", nil)
	req.Header.Set("X-API-Secret", "top-secret")
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("revoke = %d", rec.Code)
	}
	req = httptest.NewRequest(http.MethodPost, "/api/protected", nil)
	req.Header.Set("Authorization", "Bearer "+created.Key)
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("revoked key = %d, want 401", rec.Code)
	}
}

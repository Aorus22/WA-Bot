package settings_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/gorilla/mux"

	"wa-bot/internal/modules/settings"
	"wa-bot/internal/platform/database"
)

type spyBroadcaster struct{ events []string }

func (s *spyBroadcaster) BroadcastMessage(msgType string, _ interface{}) {
	s.events = append(s.events, msgType)
}

func TestSettingsMasksSecretsAndValidatesKeys(t *testing.T) {
	appDB, err := database.OpenAppDB(filepath.Join(t.TempDir(), "app.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = appDB.Close() })
	if err := appDB.Migrate(settings.Migrate); err != nil {
		t.Fatal(err)
	}

	spy := &spyBroadcaster{}
	mod := settings.NewModule(appDB, spy)
	r := mux.NewRouter()
	mod.RegisterRoutes(r.PathPrefix("/api").Subrouter())

	// Reject unknown key.
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest(http.MethodPut, "/api/settings", bytes.NewBufferString(`{"unknown_key":"x"}`)))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("unknown key = %d, want 400", rec.Code)
	}

	// Update secret and contact name mode.
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest(http.MethodPut, "/api/settings", bytes.NewBufferString(`{"gemini_api_key":"secret-123","contact_name_mode":"saved"}`)))
	if rec.Code != http.StatusOK {
		t.Fatalf("update = %d %s", rec.Code, rec.Body.String())
	}
	var body struct {
		Settings     map[string]string `json:"settings"`
		HasGeminiKey bool              `json:"hasGeminiKey"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.Settings["gemini_api_key"] == "secret-123" || !body.HasGeminiKey {
		t.Fatalf("secret leaked or flag wrong: %+v", body)
	}
	if len(spy.events) != 1 || spy.events[0] != "chats_changed" {
		t.Fatalf("expected chats_changed broadcast, got %v", spy.events)
	}
}

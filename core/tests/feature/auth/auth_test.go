package auth_test

import (
	"encoding/json"
	"net/http/httptest"
	"reflect"
	"testing"

	"github.com/gorilla/mux"
	"wa-bot/internal/modules/auth"
	"wa-bot/internal/modules/system"
)

type qrSource struct{}

func (qrSource) LatestQRCode() string { return "pairing-code" }

func TestAuthEndpoints(t *testing.T) {
	router := mux.NewRouter()
	auth.NewModule(nil, nil, nil, qrSource{}).RegisterRoutes(router.PathPrefix("/api").Subrouter())
	other := mux.NewRouter()
	(&system.Module{}).RegisterRoutes(other.PathPrefix("/api").Subrouter())
	for _, tc := range []struct {
		method, path string
		status       int
		body         map[string]any
	}{
		{"GET", "/api/qr-code", 200, map[string]any{"code": "pairing-code"}},
		{"GET", "/api/status", 200, map[string]any{"isLoggedIn": false, "phone": ""}},
		{"OPTIONS", "/api/logout", 200, nil},
		{"POST", "/api/logout", 500, map[string]any{"error": "WhatsApp client not initialized"}},
	} {
		t.Run(tc.method+tc.path, func(t *testing.T) {
			req := httptest.NewRequest(tc.method, tc.path, nil)
			if other.Match(req, &mux.RouteMatch{}) {
				t.Fatal("duplicate system route")
			}
			w := httptest.NewRecorder()
			router.ServeHTTP(w, req)
			if w.Code != tc.status {
				t.Fatalf("status %d, expected %d", w.Code, tc.status)
			}
			if tc.body == nil {
				if w.Body.Len() != 0 {
					t.Fatal("expected empty preflight response")
				}
				return
			}
			var got map[string]any
			if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil || !reflect.DeepEqual(got, tc.body) {
				t.Fatalf("body %s, err %v", w.Body.String(), err)
			}
		})
	}
}

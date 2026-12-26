package routes_test

import (
	"net/http"
	"testing"

	"github.com/gorilla/mux"

	"wa-bot/internal/modules/ai"
	"wa-bot/internal/modules/apikey"
	"wa-bot/internal/modules/auth"
	"wa-bot/internal/modules/automation"
	"wa-bot/internal/modules/backup"
	"wa-bot/internal/modules/call"
	"wa-bot/internal/modules/channel"
	"wa-bot/internal/modules/chat"
	"wa-bot/internal/modules/community"
	"wa-bot/internal/modules/contact"
	"wa-bot/internal/modules/cron"
	"wa-bot/internal/modules/group"
	"wa-bot/internal/modules/history"
	"wa-bot/internal/modules/media"
	"wa-bot/internal/modules/settings"
	"wa-bot/internal/modules/status"
	"wa-bot/internal/modules/system"
	"wa-bot/internal/modules/webhook"
)

// Verifies critical legacy REST & WebSocket route paths stay registered with
// matching HTTP methods after the modular monolith refactor.
func TestLegacyRouteContractsRegistered(t *testing.T) {
	r := mux.NewRouter()
	api := r.PathPrefix("/api").Subrouter()

	(&chat.Module{}).RegisterRoutes(api)
	(&contact.Module{}).RegisterRoutes(api)
	(&history.Module{}).RegisterRoutes(api)
	(&group.Module{}).RegisterRoutes(api)
	(&community.Module{}).RegisterRoutes(api)
	(&channel.Module{}).RegisterRoutes(api)
	(&status.Module{}).RegisterRoutes(api)
	(&auth.Module{}).RegisterRoutes(api)
	(&system.Module{}).RegisterRoutes(api)
	(&settings.Module{}).RegisterRoutes(api)
	(&automation.Module{}).RegisterRoutes(api)
	(&cron.Module{}).RegisterRoutes(api)
	(&webhook.Module{}).RegisterRoutes(api, r)
	(&ai.Module{}).RegisterRoutes(api)
	(&backup.Module{}).RegisterRoutes(api)
	ak := &apikey.Module{}
	ak.RegisterRoutes(api)
	(&call.Module{}).RegisterRoutes(api, r, ak.Middleware)
	(&media.Module{}).RegisterRoutes(api, r)
	r.HandleFunc("/ws", func(http.ResponseWriter, *http.Request) {})

	required := []struct {
		method string
		path   string
	}{
		{"GET", "/api/chats"},
		{"GET", "/api/chats/123@g.us/messages"},
		{"GET", "/api/contacts"},
		{"POST", "/api/send-message"},
		{"GET", "/api/groups/123@g.us"},
		{"GET", "/api/communities"},
		{"GET", "/api/channels"},
		{"GET", "/api/statuses"},
		{"GET", "/api/qr-code"},
		{"GET", "/api/status"},
		{"POST", "/api/logout"},
		{"GET", "/api/health"},
		{"GET", "/api/storage/usage"},
		{"GET", "/api/settings"},
		{"PUT", "/api/settings"},
		{"GET", "/api/triggers"},
		{"GET", "/api/cron"},
		{"GET", "/api/webhooks"},
		{"POST", "/webhook/my-hook"},
		{"GET", "/api/docs"},
		{"POST", "/api/ai/assistant"},
		{"GET", "/api/backup/status"},
		{"GET", "/api/api-keys"},
		{"GET", "/api/calls/active"},
		{"GET", "/api/calls/history"},
		{"POST", "/api/external/v1/calls"},
		{"GET", "/ws/calls/c1/media"},
		{"GET", "/ws"},
		{"GET", "/api/media/foo.jpg"},
		{"GET", "/public/media/foo.jpg"},
	}

	for _, tc := range required {
		req, _ := http.NewRequest(tc.method, tc.path, nil)
		var match mux.RouteMatch
		if !r.Match(req, &match) {
			t.Errorf("missing route: %s %s (matchErr=%v)", tc.method, tc.path, match.MatchErr)
		}
	}
}

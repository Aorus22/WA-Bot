package system_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"wa-bot/internal/modules/system/handler"
	"wa-bot/internal/platform/storage"
	"wa-bot/tests/testkit"
)

type sizedStorage struct {
	storage.StorageRepository
	size  int64
	known bool
}

func (s sizedStorage) MediaSize(context.Context) (int64, bool, error) { return s.size, s.known, nil }

func getUsage(h *handler.StorageUsageHandler) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	h.Get(rec, httptest.NewRequest(http.MethodGet, "/api/storage/usage", nil))
	return rec
}

func TestStorageUsageReportsBothDatabases(t *testing.T) {
	stores := testkit.NewMessageStore(t)
	h := handler.NewStorageUsageHandler(stores.Messages.SharedDB(), sizedStorage{size: 123456, known: true})
	rec := getUsage(h)
	body := rec.Body.String()
	if rec.Code != http.StatusOK || !strings.Contains(body, `"mediaBytes":123456`) || strings.Contains(body, `"chatBytes":null`) || !strings.Contains(body, `"chatBytes":`) {
		t.Fatalf("usage: %d %s", rec.Code, body)
	}
}

func TestStorageUsageIsNullWhenNotKnown(t *testing.T) {
	h := handler.NewStorageUsageHandler(nil, sizedStorage{known: false})
	body := getUsage(h).Body.String()
	if !strings.Contains(body, `"chatBytes":null`) || !strings.Contains(body, `"mediaBytes":null`) {
		t.Fatalf("unknown sizes should be null, got %s", body)
	}
	h = handler.NewStorageUsageHandler(nil, nil)
	if body := getUsage(h).Body.String(); !strings.Contains(body, `"mediaBytes":null`) {
		t.Fatalf("no storage: %s", body)
	}
}

package routes

import (
	"net/url"
	"testing"
	"time"

	"wa-bot/internal/infrastructure/media"
)

func TestParseOnDemandMediaKey(t *testing.T) {
	t.Setenv("API_SECRET", "test-secret")
	t.Setenv("MEDIA_SIGN_SECRET", "")
	t.Setenv("PUBLIC_BASE_URL", "https://wa.alyza.my.id")

	now := time.Unix(1797585441, 0)
	rawPath := "/chats/120363435547750442%40g.us/messages/3EB0EB7965B7F1D3D35ADB/media"
	signed, err := media.SignMediaPathAt(rawPath, 10*time.Minute, now)
	if err != nil {
		t.Fatalf("SignMediaPathAt: %v", err)
	}
	u, err := url.Parse(signed)
	if err != nil {
		t.Fatalf("url.Parse: %v", err)
	}
	key, ok := media.VerifySignedMedia(u.Path, u.Query().Get("exp"), u.Query().Get("sig"), now.Add(time.Minute))
	if !ok {
		t.Fatal("VerifySignedMedia failed")
	}
	chatID, msgID, isOnDemand := parseOnDemandMediaKey(key)
	if !isOnDemand || chatID != "120363435547750442@g.us" || msgID != "3EB0EB7965B7F1D3D35ADB" {
		t.Fatalf("unexpected parse result: ok=%v chatID=%q msgID=%q", isOnDemand, chatID, msgID)
	}

	if _, _, ok := parseOnDemandMediaKey("images/photo_123.jpg"); ok {
		t.Fatal("regular media key should not match on-demand pattern")
	}
	if _, _, ok := parseOnDemandMediaKey("chats//messages/abc/media"); ok {
		t.Fatal("empty chatID should not match")
	}
}

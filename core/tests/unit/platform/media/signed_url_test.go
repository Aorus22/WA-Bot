package media_test

import (
	media "wa-bot/internal/platform/media"
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestSignAndVerifyMediaURL(t *testing.T) {
	t.Setenv("API_SECRET", "test-secret-123")
	t.Setenv("MEDIA_SIGN_SECRET", "")
	t.Setenv("PUBLIC_BASE_URL", "https://wa.alyza.my.id/")

	now := time.Unix(1797500000, 0)
	signed, err := media.SignMediaPathAt("/media/doc_123_report final.pdf", 10*time.Minute, now)
	if err != nil {
		t.Fatalf("SignMediaPathAt: %v", err)
	}
	if !strings.HasPrefix(signed, "https://wa.alyza.my.id/public/media/") {
		t.Fatalf("unexpected signed url: %s", signed)
	}
	u, err := url.Parse(signed)
	if err != nil {
		t.Fatalf("url.Parse: %v", err)
	}
	exp := u.Query().Get("exp")
	sig := u.Query().Get("sig")

	// Valid before expiry
	key, ok := media.VerifySignedMedia(u.Path, exp, sig, now.Add(5*time.Minute))
	if !ok || key != "doc_123_report final.pdf" {
		t.Fatalf("expected valid key, got ok=%v key=%q", ok, key)
	}

	// Expired after 10 minutes
	if _, ok := media.VerifySignedMedia(u.Path, exp, sig, now.Add(10*time.Minute+time.Second)); ok {
		t.Fatal("expected expired signature to fail")
	}

	// Tampered path fails
	if _, ok := media.VerifySignedMedia("/public/media/other.pdf", exp, sig, now.Add(1*time.Minute)); ok {
		t.Fatal("expected tampered path to fail")
	}

	// Path traversal fails
	if _, err := media.NormalizeMediaKey("/media/../etc/passwd"); err == nil {
		t.Fatal("expected traversal to fail")
	}
}

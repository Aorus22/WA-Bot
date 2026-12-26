package system_test

import (
	"errors"
	"fmt"
	"testing"

	"go.mau.fi/whatsmeow"

	"wa-bot/internal/modules/system/handler"
)

func TestAvatarCachePolicy(t *testing.T) {
	if !handler.CacheableAvatar("url", nil) || !handler.CacheableAvatar("", fmt.Errorf("lookup: %w", whatsmeow.ErrProfilePictureNotSet)) {
		t.Fatal("expected cacheable result")
	}
	for _, err := range []error{nil, errors.New("offline"), whatsmeow.ErrProfilePictureUnauthorized} {
		if handler.CacheableAvatar("", err) {
			t.Fatalf("cached ambiguous result: %v", err)
		}
	}
}

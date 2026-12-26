package handlers

import (
	"errors"
	"fmt"
	"testing"

	"go.mau.fi/whatsmeow"
)

func TestAvatarCachePolicy(t *testing.T) {
	if !cacheableAvatar("url", nil) || !cacheableAvatar("", fmt.Errorf("lookup: %w", whatsmeow.ErrProfilePictureNotSet)) {
		t.Fatal("expected cacheable result")
	}
	for _, err := range []error{nil, errors.New("offline"), whatsmeow.ErrProfilePictureUnauthorized} {
		if cacheableAvatar("", err) {
			t.Fatalf("cached ambiguous result: %v", err)
		}
	}
}

package routes_test

import (
	"testing"

	"wa-bot/internal/modules/media/handler"
)

func TestParseOnDemandMediaKey(t *testing.T) {
	chatID, messageID, ok := handler.ParseOnDemandMediaKey("chats/628123@s.whatsapp.net/messages/MSG-1/media")
	if !ok || chatID != "628123@s.whatsapp.net" || messageID != "MSG-1" {
		t.Fatalf("got (%q, %q, %v)", chatID, messageID, ok)
	}
	if _, _, ok := handler.ParseOnDemandMediaKey("history/628123/file.jpg"); ok {
		t.Fatal("expected non-on-demand key to return false")
	}
	if _, _, ok := handler.ParseOnDemandMediaKey("chats//messages/MSG-1/media"); ok {
		t.Fatal("expected empty chatID to return false")
	}
}

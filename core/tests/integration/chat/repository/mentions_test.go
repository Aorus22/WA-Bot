package repository_test

import (
	"testing"
	chatrepo "wa-bot/internal/modules/chat/repository"
)

func TestUnreadMentionTracksUnreadIncomingWindowAndAliases(t *testing.T) {
	store := newTestMessageStore(t)
	phone, lid, chatID := "628111@s.whatsapp.net", "242622887161958@lid", "123@g.us"
	if err := store.SaveLIDMapping(lid, phone); err != nil {
		t.Fatal(err)
	}
	write := func(id, status string, timestamp int64, mentions ...string) {
		t.Helper()
		msg := &chatrepo.Message{ID: id, ChatID: chatID, From: "peer", Content: "message", Timestamp: timestamp, Status: status, Type: "text"}
		if len(mentions) > 0 {
			msg.Extra = &chatrepo.MessageExtra{Mentions: mentions}
		}
		if err := store.SaveMessage(msg); err != nil {
			t.Fatal(err)
		}
	}
	want := func(mentioned bool) {
		t.Helper()
		chats, err := store.UnreadMentionChats([]string{phone})
		if err != nil || chats[chatID] != mentioned {
			t.Fatalf("unread mention = %v, want %v, err=%v", chats[chatID], mentioned, err)
		}
	}
	write("mention", "received", 1, lid)
	previews, err := store.PreviewMessages([]string{"missing", "mention"})
	if err != nil || len(previews) != 1 || previews["mention"] == nil || len(previews["mention"].Extra.Mentions) != 1 || previews["mention"].Extra.Mentions[0] != lid {
		t.Fatalf("preview metadata: %v, err=%v", previews, err)
	}
	want(true)
	write("plain", "received", 2)
	write("outgoing", "sent", 3, phone)
	want(true)
	if err := store.MarkAsRead(chatID); err != nil {
		t.Fatal(err)
	}
	want(false)
	write("after-read", "received", 4)
	want(false)
	write("other-member", "received", 5, "other@s.whatsapp.net")
	want(false)
	write("own-phone", "received", 6, phone)
	want(true)
	if _, _, err := store.MarkMessageDeleted("own-phone", 7); err != nil {
		t.Fatal(err)
	}
	want(false)
}

func TestMentionDisplayNameUsesContactAliasesBeforePushNames(t *testing.T) {
	store := newTestMessageStore(t)
	phone, lid := "628111@s.whatsapp.net", "242622887161958@lid"
	if err := store.SaveLIDMapping(lid, phone); err != nil {
		t.Fatal(err)
	}
	if err := store.SaveContact(&chatrepo.Contact{ID: phone, JID: phone, Name: "Saved name"}); err != nil {
		t.Fatal(err)
	}
	if err := store.SaveMessage(&chatrepo.Message{ID: "push", ChatID: "123@g.us", From: lid, SenderName: "Push name", Content: "hello", Type: "text"}); err != nil {
		t.Fatal(err)
	}
	name, err := store.GetContactName(lid)
	if err != nil || name != "Saved name" {
		t.Fatalf("name = %q, err=%v", name, err)
	}
}

func TestMessagePageTimestampTie(t *testing.T) {
	store := newTestMessageStore(t)
	const chat = "123@g.us"
	for _, id := range []string{"first", "middle", "last"} {
		if err := store.SaveMessage(&chatrepo.Message{ID: id, ChatID: chat, From: "peer", Timestamp: 50, Status: "received", Type: "text", Content: id}); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct {
		before, after int64
		want          string
	}{{50, 0, "first"}, {0, 50, "last"}} {
		page, err := store.GetMessagePage(chat, 1, tc.before, tc.after, "middle")
		if err != nil || len(page) != 1 || page[0].ID != tc.want {
			t.Fatalf("want %s, got %v, err=%v", tc.want, page, err)
		}
	}
}

package chat_test

import (
	"fmt"
	"path/filepath"
	"testing"

	chatrepo "wa-bot/internal/modules/chat/repository"
	chatsvc "wa-bot/internal/modules/chat/service"
	groupmodule "wa-bot/internal/modules/group"
	statusmodule "wa-bot/internal/modules/status"
)

func seedChatBenchStore(b *testing.B, numChats, msgsPerChat int) (*chatrepo.MessageStore, []string) {
	b.Helper()
	store, err := chatrepo.NewMessageStore(filepath.Join(b.TempDir(), "bench.db"))
	if err != nil {
		b.Fatal(err)
	}
	_ = store.SharedDB().OnInit(groupmodule.Migrate)
	_ = store.SharedDB().OnInit(statusmodule.Migrate)
	b.Cleanup(func() { _ = store.Close() })

	own := "628000000@s.whatsapp.net"
	chatIDs := make([]string, 0, numChats)
	for c := 0; c < numChats; c++ {
		chatID := fmt.Sprintf("120363%06d@g.us", c)
		chatIDs = append(chatIDs, chatID)
		for m := 0; m < msgsPerChat; m++ {
			msg := &chatrepo.Message{
				ID:        fmt.Sprintf("c%d-m%d", c, m),
				ChatID:    chatID,
				From:      "628111111@s.whatsapp.net",
				To:        chatID,
				Content:   fmt.Sprintf("hello @628000000 message %d", m),
				Timestamp: int64(1700000000000 + c*10000 + m),
				Status:    "received",
				Type:      "text",
			}
			if m == msgsPerChat-1 && c%3 == 0 {
				msg.Extra = &chatrepo.MessageExtra{Mentions: []string{own}}
			}
			if err := store.SaveMessage(msg); err != nil {
				b.Fatal(err)
			}
		}
	}
	return store, chatIDs
}

func BenchmarkGetChats(b *testing.B) {
	store, _ := seedChatBenchStore(b, 50, 20)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := store.GetChats(); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkGetMessagePage(b *testing.B) {
	store, chatIDs := seedChatBenchStore(b, 5, 100)
	target := chatIDs[0]
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := store.GetMessagePage(target, 50, 0, 0, ""); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkUnreadMentionChats(b *testing.B) {
	store, _ := seedChatBenchStore(b, 50, 20)
	own := []string{"628000000@s.whatsapp.net"}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := store.UnreadMentionChats(own); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkChatPreviewMentions(b *testing.B) {
	store, _ := seedChatBenchStore(b, 50, 20)
	names := chatsvc.NewNameService(nil, store, nil, nil)
	baseChats, err := store.GetChats()
	if err != nil {
		b.Fatal(err)
	}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		chats := append([]chatrepo.Chat(nil), baseChats...)
		resolver := names.NewResolver()
		resolver.ApplyChatNames(chats)
		names.ApplyChatPreviewMentions(chats, resolver)
	}
}

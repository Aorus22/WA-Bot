package repository_test

import (
	"fmt"
	"path/filepath"
	"testing"

	chatrepo "wa-bot/internal/modules/chat/repository"
)

// Regression tests for commit cc7ecec SQLite pragmas and timestamp-tie cursor pagination.
func TestMessageStoreWALAndPaginationCursor(t *testing.T) {
	store, err := openTestStore(filepath.Join(t.TempDir(), "messages.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })

	var mode string
	if err := store.SharedDB().DB().QueryRow("PRAGMA journal_mode").Scan(&mode); err != nil {
		t.Fatal(err)
	}
	if mode != "wal" {
		t.Fatalf("journal_mode = %q, want wal", mode)
	}

	chatID := "628111@s.whatsapp.net"
	const sameTS int64 = 1700000000000
	for i := 1; i <= 5; i++ {
		if err := store.SaveMessage(&chatrepo.Message{
			ID:        fmt.Sprintf("tie-%d", i),
			ChatID:    chatID,
			From:      chatID,
			To:        "me",
			Content:   fmt.Sprintf("msg %d", i),
			Timestamp: sameTS,
			Status:    "received",
			Type:      "text",
		}); err != nil {
			t.Fatal(err)
		}
	}

	page1, err := store.GetMessagePage(chatID, 2, 0, 0, "")
	if err != nil || len(page1) != 2 {
		t.Fatalf("page1 len=%d err=%v", len(page1), err)
	}
	seen := map[string]bool{}
	for _, m := range page1 {
		seen[m.ID] = true
	}
	page2, err := store.GetMessagePage(chatID, 2, page1[0].Timestamp, 0, page1[0].ID)
	if err != nil || len(page2) != 2 {
		t.Fatalf("page2 len=%d err=%v", len(page2), err)
	}
	for _, m := range page2 {
		if seen[m.ID] {
			t.Fatalf("duplicate message %s returned across cursor page boundary", m.ID)
		}
	}
}

package database_test

import (
	"strings"
	"testing"

	"wa-bot/internal/platform/database"
)

func TestRelativeSQLitePath(t *testing.T) {
	dsn := database.SQLiteDSN("accounts/_pending/database/messages.db", false)
	if !strings.HasPrefix(dsn, "file:accounts/_pending/database/messages.db?") {
		t.Fatalf("unexpected relative URI %q", dsn)
	}
}

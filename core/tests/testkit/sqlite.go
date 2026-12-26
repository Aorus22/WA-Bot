package testkit

import (
	"path/filepath"
	"testing"

	chatrepo "wa-bot/internal/modules/chat/repository"
	comrepo "wa-bot/internal/modules/community/repository"
	groupmodule "wa-bot/internal/modules/group"
	grouprepo "wa-bot/internal/modules/group/repository"
	statusmodule "wa-bot/internal/modules/status"
	statusrepo "wa-bot/internal/modules/status/repository"
	"wa-bot/internal/platform/database"
)

// Stores bundles a temporary per-account message DB and its sibling module stores.
type Stores struct {
	Messages    *chatrepo.MessageStore
	Groups      *grouprepo.Store
	Communities *comrepo.Store
	Statuses    *statusrepo.Store
	Path        string
}

// NewMessageStore opens a temporary per-account SQLite DB with chat, group, and status schemas.
func NewMessageStore(t *testing.T) *Stores {
	t.Helper()
	path := filepath.Join(t.TempDir(), "wa-bot-messages.db")
	ms, err := chatrepo.NewMessageStore(path)
	if err != nil {
		t.Fatalf("open message store: %v", err)
	}
	shared := ms.SharedDB()
	if err := shared.OnInit(groupmodule.Migrate); err != nil {
		t.Fatalf("migrate group schema: %v", err)
	}
	if err := shared.OnInit(statusmodule.Migrate); err != nil {
		t.Fatalf("migrate status schema: %v", err)
	}
	t.Cleanup(func() { _ = ms.Close() })
	groups := grouprepo.NewStore(shared)
	return &Stores{
		Messages:    ms,
		Groups:      groups,
		Communities: comrepo.NewStore(shared, groups),
		Statuses:    statusrepo.NewStore(shared),
		Path:        path,
	}
}

// NewAppDB opens a temporary wa-bot-app.db and runs the provided module migrations.
func NewAppDB(t *testing.T, migrations ...func(*database.AppDB) error) *database.AppDB {
	t.Helper()
	path := filepath.Join(t.TempDir(), "wa-bot-app.db")
	appDB, err := database.OpenAppDB(path)
	if err != nil {
		t.Fatalf("open app db: %v", err)
	}
	t.Cleanup(func() { _ = appDB.Close() })
	for _, fn := range migrations {
		if err := fn(appDB); err != nil {
			t.Fatalf("migrate app db: %v", err)
		}
	}
	return appDB
}

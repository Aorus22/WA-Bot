package config

import "path/filepath"

// AccountsRoot holds one folder per linked phone number (message DB + media).
const AccountsRoot = "accounts"

const (
	SessionDBPath = "database/wa-bot-session.db"
	AppDBPath     = "database/wa-bot-app.db"
	LuaDBPath     = "database/wa-bot-lua.db"
)

func SessionDBURL() string {
	return "file:" + SessionDBPath + "?_foreign_keys=on&_journal_mode=WAL&_busy_timeout=5000&_synchronous=NORMAL"
}

func AppDBURL() string {
	return "file:" + AppDBPath + "?_foreign_keys=on"
}

func LuaDBURL() string {
	return "file:" + LuaDBPath + "?_foreign_keys=on"
}

func PendingMessagesDBDir() string {
	return filepath.Join(AccountsRoot, "_pending", "database")
}

func PendingMessagesDBURL() string {
	return "file:" + filepath.Join(PendingMessagesDBDir(), "wa-bot-messages.db") + "?_foreign_keys=on"
}

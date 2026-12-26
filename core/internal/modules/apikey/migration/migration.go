package migration

import (
	"database/sql"
	"fmt"
)

func Up(db *sql.DB) error {
	queries := []string{
		`CREATE TABLE IF NOT EXISTS api_keys (
			id TEXT PRIMARY KEY,
			name TEXT,
			key_prefix TEXT,
			key_hash TEXT UNIQUE,
			scopes TEXT DEFAULT '[]',
			is_active INTEGER DEFAULT 1,
			created_at INTEGER DEFAULT (strftime('%s', 'now')),
			last_used_at INTEGER,
			revoked_at INTEGER
		)`,
		`CREATE INDEX IF NOT EXISTS idx_api_keys_hash ON api_keys(key_hash)`,
	}
	for _, q := range queries {
		if _, err := db.Exec(q); err != nil {
			return fmt.Errorf("failed to migrate api_keys: %w", err)
		}
	}
	return nil
}

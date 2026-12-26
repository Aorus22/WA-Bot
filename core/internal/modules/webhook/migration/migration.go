package migration

import (
	"database/sql"
	"fmt"
)

func Up(db *sql.DB) error {
	queries := []string{
		`CREATE TABLE IF NOT EXISTS webhooks (
			id TEXT PRIMARY KEY,
			name TEXT,
			path TEXT UNIQUE,
			script TEXT,
			description TEXT DEFAULT '',
			secret TEXT DEFAULT '',
			is_active INTEGER DEFAULT 1,
			created_at INTEGER DEFAULT (strftime('%s', 'now')),
			updated_at INTEGER DEFAULT (strftime('%s', 'now'))
		)`,
		`CREATE TABLE IF NOT EXISTS webhook_logs (
			id TEXT PRIMARY KEY,
			webhook_id TEXT,
			webhook_path TEXT,
			source_ip TEXT,
			method TEXT,
			headers TEXT,
			body TEXT,
			query_params TEXT,
			status_code INTEGER,
			created_at INTEGER DEFAULT (strftime('%s', 'now'))
		)`,
		`CREATE INDEX IF NOT EXISTS idx_webhook_logs_created_at ON webhook_logs(created_at DESC)`,
		`CREATE INDEX IF NOT EXISTS idx_webhook_logs_webhook_id ON webhook_logs(webhook_id)`,
	}
	for _, q := range queries {
		if _, err := db.Exec(q); err != nil {
			return fmt.Errorf("failed to migrate webhooks: %w", err)
		}
	}
	_, _ = db.Exec("ALTER TABLE webhooks ADD COLUMN description TEXT DEFAULT ''")
	return nil
}

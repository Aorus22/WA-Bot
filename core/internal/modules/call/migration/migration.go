package migration

import (
	"database/sql"
	"fmt"
)

func Up(db *sql.DB) error {
	queries := []string{
		`CREATE TABLE IF NOT EXISTS call_logs (
			id TEXT PRIMARY KEY,
			meow_call_id TEXT DEFAULT '',
			direction TEXT,
			call_type TEXT,
			target TEXT,
			group_jid TEXT DEFAULT '',
			participants TEXT DEFAULT '[]',
			source TEXT,
			media_mode TEXT,
			status TEXT,
			error_message TEXT DEFAULT '',
			api_key_id TEXT DEFAULT '',
			started_at INTEGER,
			answered_at INTEGER,
			ended_at INTEGER,
			duration_ms INTEGER,
			created_at INTEGER DEFAULT (strftime('%s', 'now'))
		)`,
		`CREATE INDEX IF NOT EXISTS idx_call_logs_started ON call_logs(started_at DESC)`,
		`CREATE INDEX IF NOT EXISTS idx_call_logs_target ON call_logs(target)`,
		`CREATE INDEX IF NOT EXISTS idx_call_logs_status ON call_logs(status)`,
	}
	for _, q := range queries {
		if _, err := db.Exec(q); err != nil {
			return fmt.Errorf("failed to migrate call_logs: %w", err)
		}
	}
	return nil
}

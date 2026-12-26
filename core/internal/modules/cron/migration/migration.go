package migration

import (
	"database/sql"
	"fmt"
)

func Up(db *sql.DB) error {
	_, err := db.Exec(`CREATE TABLE IF NOT EXISTS cron_jobs (
		id TEXT PRIMARY KEY,
		name TEXT,
		schedule TEXT,
		script TEXT,
		description TEXT DEFAULT '',
		is_active INTEGER DEFAULT 1,
		created_at INTEGER DEFAULT (strftime('%s', 'now')),
		updated_at INTEGER DEFAULT (strftime('%s', 'now'))
	)`)
	if err != nil {
		return fmt.Errorf("failed to create cron_jobs table: %w", err)
	}
	_, _ = db.Exec("ALTER TABLE cron_jobs ADD COLUMN description TEXT DEFAULT ''")
	return nil
}

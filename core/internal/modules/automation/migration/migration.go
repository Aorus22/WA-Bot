package migration

import (
	"database/sql"
	"fmt"
)

func Up(db *sql.DB) error {
	_, err := db.Exec(`CREATE TABLE IF NOT EXISTS triggers (
		id TEXT PRIMARY KEY,
		name TEXT,
		pattern TEXT,
		script TEXT,
		description TEXT DEFAULT '',
		priority INTEGER DEFAULT 0,
		is_active INTEGER DEFAULT 1,
		created_at INTEGER DEFAULT (strftime('%s', 'now')),
		updated_at INTEGER DEFAULT (strftime('%s', 'now'))
	)`)
	if err != nil {
		return fmt.Errorf("failed to create triggers table: %w", err)
	}
	_, _ = db.Exec("ALTER TABLE triggers ADD COLUMN priority INTEGER DEFAULT 0")
	_, _ = db.Exec("ALTER TABLE triggers ADD COLUMN description TEXT DEFAULT ''")
	return nil
}

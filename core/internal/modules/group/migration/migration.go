package migration

import "database/sql"

func Up(db *sql.DB) error {
	_, err := db.Exec(`
		CREATE TABLE IF NOT EXISTS group_cache (
			jid TEXT PRIMARY KEY,
			name TEXT,
			description TEXT,
			owner TEXT,
			locked INTEGER DEFAULT 0,
			announce INTEGER DEFAULT 0,
			join_approval INTEGER DEFAULT 0,
			member_add_mode TEXT,
			own_role TEXT DEFAULT '',
			participants TEXT DEFAULT '[]',
			updated_at INTEGER
		)
	`)
	if err != nil {
		return err
	}
	_, _ = db.Exec("ALTER TABLE group_cache ADD COLUMN is_community INTEGER DEFAULT 0")
	_, _ = db.Exec("ALTER TABLE group_cache ADD COLUMN is_announcement INTEGER DEFAULT 0")
	_, _ = db.Exec("ALTER TABLE group_cache ADD COLUMN community_jid TEXT DEFAULT ''")
	return nil
}

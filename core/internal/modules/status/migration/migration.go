package migration

import "database/sql"

func Up(db *sql.DB) error {
	_, err := db.Exec(`
		CREATE TABLE IF NOT EXISTS statuses (
			id TEXT PRIMARY KEY,
			sender TEXT NOT NULL,
			content TEXT,
			media_url TEXT,
			msg_type TEXT DEFAULT 'text',
			timestamp INTEGER NOT NULL,
			expires_at INTEGER NOT NULL,
			viewed INTEGER DEFAULT 0,
			raw_proto BLOB
		)
	`)
	if err != nil {
		return err
	}
	_, _ = db.Exec("CREATE INDEX IF NOT EXISTS idx_statuses_sender ON statuses(sender, timestamp)")
	return nil
}

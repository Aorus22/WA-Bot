package migration

import (
	"database/sql"
	"fmt"
)

// Up creates and migrates the core chat, message, contact, receipt, sticker,
// mention, flag and history tables in wa-bot-messages.db.
func Up(db *sql.DB) error {
	for _, pragma := range []string{
		`PRAGMA journal_mode=WAL;`,
		`PRAGMA synchronous=NORMAL;`,
		`PRAGMA busy_timeout=5000;`,
	} {
		_, _ = db.Exec(pragma)
	}
	queries := []string{
		`CREATE TABLE IF NOT EXISTS contacts (
                        id TEXT PRIMARY KEY,
                        name TEXT,
                        jid TEXT UNIQUE,
                        avatar TEXT,
                        created_at INTEGER DEFAULT (strftime('%s', 'now')),
                        updated_at INTEGER DEFAULT (strftime('%s', 'now'))
                )`,
		`CREATE TABLE IF NOT EXISTS chats (
                        id TEXT PRIMARY KEY,
                        name TEXT,
                        avatar TEXT,
                        last_msg TEXT,
                        last_time INTEGER,
                        unread INTEGER DEFAULT 0,
                        is_active INTEGER DEFAULT 0,
                        is_group INTEGER DEFAULT 0,
			archived INTEGER DEFAULT 0,
			pinned_at INTEGER,
			mute_mode TEXT DEFAULT 'off',
			muted_until INTEGER,
                        created_at INTEGER DEFAULT (strftime('%s', 'now')),
                        updated_at INTEGER DEFAULT (strftime('%s', 'now'))
                )`,
		`CREATE TABLE IF NOT EXISTS messages (
                        id TEXT PRIMARY KEY,
                        chat_id TEXT,
                        sender_id TEXT,
                        receiver_id TEXT,
                        content TEXT,
                        timestamp INTEGER,
                        status TEXT DEFAULT 'sent',
                        msg_type TEXT DEFAULT 'text',
                        media_url TEXT,
                        is_automatic INTEGER DEFAULT 0,
                        metadata TEXT,
			raw_message BLOB,
                        forwarded INTEGER DEFAULT 0,
                        reactions TEXT,
                        extra_meta TEXT,
                        fwd_proto BLOB,
                        created_at INTEGER DEFAULT (strftime('%s', 'now')),
                        FOREIGN KEY (chat_id) REFERENCES chats(id) ON DELETE CASCADE
                )`,
		`CREATE TABLE IF NOT EXISTS message_read_receipts (
			message_id TEXT NOT NULL,
			chat_id TEXT NOT NULL,
			participant_jid TEXT NOT NULL,
			read_at INTEGER NOT NULL,
			PRIMARY KEY (message_id, participant_jid)
		)`,
		`CREATE INDEX IF NOT EXISTS idx_message_read_receipts_chat ON message_read_receipts(chat_id, message_id)`,
		// Starred and pinned messages live outside the messages row: history
		// sync rewrites that row (INSERT OR REPLACE) and must not drop them.
		// Rows are flagged, never deleted.
		`CREATE TABLE IF NOT EXISTS message_stars (
			message_id TEXT PRIMARY KEY,
			chat_id TEXT NOT NULL,
			starred INTEGER NOT NULL DEFAULT 1,
			starred_at INTEGER NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS message_revocations (
			message_id TEXT PRIMARY KEY,
			revoked_at INTEGER NOT NULL
		)`,
		`CREATE INDEX IF NOT EXISTS idx_message_stars_chat ON message_stars(chat_id, starred, starred_at DESC)`,
		`CREATE TABLE IF NOT EXISTS chat_pins (
			message_id TEXT PRIMARY KEY,
			chat_id TEXT NOT NULL,
			pinned_by TEXT,
			pinned_at INTEGER NOT NULL,
			expires_at INTEGER NOT NULL DEFAULT 0,
			unpinned_at INTEGER
		)`,
		`CREATE INDEX IF NOT EXISTS idx_chat_pins_chat ON chat_pins(chat_id, unpinned_at)`,
		`CREATE TABLE IF NOT EXISTS favorite_stickers (
                        id TEXT PRIMARY KEY,
                        media_url TEXT,
                        is_animated INTEGER DEFAULT 0,
                        created_at INTEGER DEFAULT (strftime('%s', 'now'))
                )`,
		`CREATE TABLE IF NOT EXISTS lid_mapping (
                        lid TEXT PRIMARY KEY,
                        pn_jid TEXT
                )`,
		`CREATE TABLE IF NOT EXISTS history_staged_conversations (
			chat_id TEXT PRIMARY KEY,
			name TEXT,
			unread_count INTEGER DEFAULT 0,
			archived INTEGER DEFAULT 0,
			pinned_at INTEGER,
			mute_end INTEGER,
			updated_at INTEGER DEFAULT (strftime('%s', 'now'))
		)`,
		`CREATE TABLE IF NOT EXISTS history_staged_messages (
			chat_id TEXT NOT NULL,
			message_id TEXT NOT NULL,
			timestamp INTEGER NOT NULL,
			raw_message BLOB NOT NULL,
			imported INTEGER DEFAULT 0,
			staged_at INTEGER DEFAULT (strftime('%s', 'now')),
			PRIMARY KEY (chat_id, message_id)
		)`,
		`CREATE TABLE IF NOT EXISTS db_repairs (
			name TEXT PRIMARY KEY,
			ran_at INTEGER NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS bot_identities (
			bot_jid TEXT PRIMARY KEY,
			custom_name TEXT NOT NULL DEFAULT '',
			custom_avatar TEXT NOT NULL DEFAULT '',
			custom_avatar_animated TEXT NOT NULL DEFAULT '',
			default_name TEXT NOT NULL DEFAULT '',
			default_avatar TEXT NOT NULL DEFAULT '',
			version INTEGER NOT NULL DEFAULT 1,
			updated_at INTEGER NOT NULL DEFAULT 0
		)`,
		`CREATE TABLE IF NOT EXISTS bot_metadata_state (
			bot_jid TEXT NOT NULL,
			event_name TEXT NOT NULL,
			last_ts_ms INTEGER NOT NULL DEFAULT 0,
			last_seq INTEGER NOT NULL DEFAULT 0,
			PRIMARY KEY (bot_jid, event_name)
		)`,
		`CREATE TABLE IF NOT EXISTS history_sync_notifications (
			id TEXT PRIMARY KEY,
			processed_at INTEGER NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS history_sync_runs (
			id INTEGER PRIMARY KEY CHECK (id = 1),
			state TEXT NOT NULL DEFAULT 'idle',
			chats_total INTEGER DEFAULT 0,
			chats_processed INTEGER DEFAULT 0,
			messages_added INTEGER DEFAULT 0,
			errors_json TEXT DEFAULT '[]',
			started_at INTEGER,
			finished_at INTEGER,
			last_run_at INTEGER
		)`,
		`INSERT OR IGNORE INTO history_sync_runs (id, state) VALUES (1, 'idle')`,
		`CREATE TABLE IF NOT EXISTS history_chat_progress (
			chat_id TEXT PRIMARY KEY,
			exhausted_at INTEGER
		)`,
		// The chats of the current history sync job and how far each got. This is
		// what lets an interrupted job continue where it stopped.
		`CREATE TABLE IF NOT EXISTS history_sync_job_chats (
			chat_id TEXT PRIMARY KEY,
			position INTEGER NOT NULL,
			done INTEGER NOT NULL DEFAULT 0,
			added INTEGER NOT NULL DEFAULT 0,
			outcome TEXT NOT NULL DEFAULT ''
		)`,
		// The media download job of history messages (one row) and the messages it
		// could not download. A message that did download needs no row: its
		// media_url no longer is the history placeholder.
		`CREATE TABLE IF NOT EXISTS history_media_runs (
			id INTEGER PRIMARY KEY CHECK (id = 1),
			state TEXT NOT NULL DEFAULT 'idle',
			options_json TEXT DEFAULT '',
			done INTEGER DEFAULT 0,
			recovered INTEGER DEFAULT 0,
			bytes INTEGER DEFAULT 0,
			errors_json TEXT DEFAULT '[]',
			started_at INTEGER,
			finished_at INTEGER,
			active_ms INTEGER DEFAULT 0
		)`,
		`INSERT OR IGNORE INTO history_media_runs (id, state) VALUES (1, 'idle')`,
		`CREATE TABLE IF NOT EXISTS history_media_state (
			message_id TEXT PRIMARY KEY,
			state TEXT NOT NULL,
			reason TEXT DEFAULT '',
			run_id INTEGER NOT NULL
		)`,
		`CREATE INDEX IF NOT EXISTS idx_messages_timestamp ON messages(timestamp DESC)`,
		`CREATE INDEX IF NOT EXISTS idx_messages_chat_timestamp ON messages(chat_id, timestamp DESC)`,
		`CREATE INDEX IF NOT EXISTS idx_lid_mapping_pn ON lid_mapping(pn_jid)`,
		`CREATE INDEX IF NOT EXISTS idx_history_staged_pending ON history_staged_messages(chat_id, imported, timestamp DESC)`,
		// Redundant with idx_messages_chat_timestamp; dropping it keeps SQLite
		// from picking chat_id-only scans plus temp B-tree sorts in GetMessages.
		`DROP INDEX IF EXISTS idx_messages_chat_id`,
		`CREATE TRIGGER IF NOT EXISTS update_chat_timestamp
                        AFTER INSERT ON messages
                        BEGIN
                                UPDATE chats SET last_msg = NEW.content, last_time = NEW.timestamp, updated_at = strftime('%s', 'now')
				WHERE id = NEW.chat_id AND COALESCE(last_time, 0) <= NEW.timestamp;
                        END`,
	}

	for _, query := range queries {
		if _, err := db.Exec(query); err != nil {
			return fmt.Errorf("failed to create table: %w", err)
		}
	}

	// Migration: Add is_automatic column if it doesn't exist
	_, _ = db.Exec("ALTER TABLE history_media_runs ADD COLUMN recovered INTEGER DEFAULT 0")
	_, _ = db.Exec("ALTER TABLE history_sync_runs ADD COLUMN options_json TEXT DEFAULT ''")
	_, _ = db.Exec("ALTER TABLE history_sync_runs ADD COLUMN chats_skipped INTEGER DEFAULT 0")
	_, _ = db.Exec("ALTER TABLE history_sync_runs ADD COLUMN active_ms INTEGER DEFAULT 0")
	_, _ = db.Exec("ALTER TABLE history_staged_messages ADD COLUMN import_attempts INTEGER DEFAULT 0")
	_, _ = db.Exec("ALTER TABLE history_staged_messages ADD COLUMN import_error TEXT DEFAULT ''")
	_, _ = db.Exec("ALTER TABLE message_read_receipts ADD COLUMN delivered_at INTEGER NOT NULL DEFAULT 0")
	_, _ = db.Exec("ALTER TABLE messages ADD COLUMN is_automatic INTEGER DEFAULT 0")
	_, _ = db.Exec("ALTER TABLE messages ADD COLUMN sender_name TEXT")
	// Create only after older databases have acquired sender_name.
	if _, err := db.Exec(`CREATE INDEX IF NOT EXISTS idx_messages_sender_timestamp
		ON messages(sender_id, timestamp DESC) WHERE trim(ifnull(sender_name, '')) <> ''`); err != nil {
		return fmt.Errorf("index sender names: %w", err)
	}

	_, _ = db.Exec("ALTER TABLE chats ADD COLUMN unread INTEGER DEFAULT 0")
	_, _ = db.Exec("ALTER TABLE chats ADD COLUMN archived INTEGER DEFAULT 0")
	_, _ = db.Exec("ALTER TABLE chats ADD COLUMN pinned_at INTEGER")
	_, _ = db.Exec("ALTER TABLE chats ADD COLUMN mute_mode TEXT DEFAULT 'off'")
	_, _ = db.Exec("ALTER TABLE chats ADD COLUMN muted_until INTEGER")
	_, _ = db.Exec("ALTER TABLE messages ADD COLUMN raw_message BLOB")
	_, _ = db.Exec("ALTER TABLE messages ADD COLUMN forwarded INTEGER DEFAULT 0")
	_, _ = db.Exec("ALTER TABLE messages ADD COLUMN reactions TEXT")
	_, _ = db.Exec("ALTER TABLE messages ADD COLUMN extra_meta TEXT")
	_, _ = db.Exec("ALTER TABLE messages ADD COLUMN fwd_proto BLOB")
	// Soft-delete markers (ms epoch). Deleting a chat/message on the phone only
	// flags the row here; the data is kept.
	_, _ = db.Exec("ALTER TABLE messages ADD COLUMN deleted_at INTEGER")
	_, _ = db.Exec("ALTER TABLE chats ADD COLUMN deleted_at INTEGER")
	_, _ = db.Exec("ALTER TABLE contacts ADD COLUMN about TEXT")
	_, _ = db.Exec("ALTER TABLE chats ADD COLUMN ephemeral_secs INTEGER DEFAULT 0")
	_, _ = db.Exec("ALTER TABLE bot_identities ADD COLUMN custom_avatar_animated TEXT NOT NULL DEFAULT ''")
	// Partial indexes rely on migrated columns (deleted_at, raw_message, fwd_proto).
	_, _ = db.Exec(`CREATE INDEX IF NOT EXISTS idx_messages_live_media_repair
		ON messages(id)
		WHERE msg_type IN ('image','video','gif','sticker','document','audio','ptt')
		AND ifnull(media_url, '') = '' AND raw_message IS NULL AND fwd_proto IS NOT NULL AND deleted_at IS NULL`)
	_, _ = db.Exec(`CREATE INDEX IF NOT EXISTS idx_messages_history_media_pending
		ON messages(msg_type, timestamp DESC)
		WHERE raw_message IS NOT NULL AND deleted_at IS NULL AND media_url LIKE '` + "/chats/%/messages/%/media" + `'`)
	_, _ = db.Exec("UPDATE chats SET unread = 0 WHERE unread IS NULL")
	_, _ = db.Exec("UPDATE chats SET archived = 0 WHERE archived IS NULL")
	_, _ = db.Exec("UPDATE chats SET mute_mode = 'off' WHERE mute_mode IS NULL OR mute_mode = ''")
	// Older databases already have the unconditional version of this trigger.
	// Recreate it so importing old history can never move a chat preview backwards.
	_, _ = db.Exec("DROP TRIGGER IF EXISTS update_chat_timestamp")
	_, _ = db.Exec(`CREATE TRIGGER update_chat_timestamp
		AFTER INSERT ON messages
		BEGIN
			UPDATE chats SET last_msg = NEW.content, last_time = NEW.timestamp, updated_at = strftime('%s', 'now')
			WHERE id = NEW.chat_id AND COALESCE(last_time, 0) <= NEW.timestamp;
		END`)

	// Starred stickers synced from the phone are tagged source='wa'; the
	// ones saved from this app keep the default 'custom'.
	_, _ = db.Exec(`ALTER TABLE favorite_stickers ADD COLUMN source TEXT DEFAULT 'custom'`)
	_, _ = db.Exec(`ALTER TABLE favorite_stickers ADD COLUMN audio_url TEXT DEFAULT ''`)

	// Migration: Ensure favorite_stickers has the 'id' column (handling old implementation)
	var tableExists bool
	err := db.QueryRow("SELECT count(*) FROM sqlite_master WHERE type='table' AND name='favorite_stickers'").Scan(&tableExists)
	if err == nil && tableExists {
		// Check if 'id' column exists
		var idExists bool
		rows, err := db.Query("PRAGMA table_info(favorite_stickers)")
		if err == nil {
			for rows.Next() {
				var cid int
				var name, dtype string
				var notnull, pk int
				var dflt_value interface{}
				if err := rows.Scan(&cid, &name, &dtype, &notnull, &dflt_value, &pk); err == nil {
					if name == "id" {
						idExists = true
						break
					}
				}
			}
			rows.Close()
		}

		if !idExists {
			// Easiest fix: drop and recreate since it's a new feature and data is transient
			_, _ = db.Exec("DROP TABLE favorite_stickers")
			_, _ = db.Exec(`CREATE TABLE favorite_stickers (
                                id TEXT PRIMARY KEY,
                                media_url TEXT,
                                is_animated INTEGER DEFAULT 0,
                                created_at INTEGER DEFAULT (strftime('%s', 'now'))
                        )`)
		}
	}

	return nil
}

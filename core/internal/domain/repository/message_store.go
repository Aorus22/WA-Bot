package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	_ "github.com/mattn/go-sqlite3"
	waWeb "go.mau.fi/whatsmeow/proto/waWeb"
	"google.golang.org/protobuf/proto"
)

type MessageStore struct {
	db swapDB
	mu sync.RWMutex
}

// swapDB forwards to a *sql.DB that can be replaced at runtime, so one
// MessageStore pointer can follow the logged-in WhatsApp account while every
// holder of that pointer stays valid.
type swapDB struct {
	mu sync.RWMutex
	db *sql.DB
}

func (d *swapDB) cur() *sql.DB {
	d.mu.RLock()
	defer d.mu.RUnlock()
	return d.db
}

func (d *swapDB) swap(next *sql.DB) *sql.DB {
	d.mu.Lock()
	defer d.mu.Unlock()
	prev := d.db
	d.db = next
	return prev
}

func (d *swapDB) Exec(q string, args ...any) (sql.Result, error) { return d.cur().Exec(q, args...) }
func (d *swapDB) ExecContext(ctx context.Context, q string, args ...any) (sql.Result, error) {
	return d.cur().ExecContext(ctx, q, args...)
}
func (d *swapDB) Query(q string, args ...any) (*sql.Rows, error) { return d.cur().Query(q, args...) }
func (d *swapDB) QueryContext(ctx context.Context, q string, args ...any) (*sql.Rows, error) {
	return d.cur().QueryContext(ctx, q, args...)
}
func (d *swapDB) QueryRow(q string, args ...any) *sql.Row { return d.cur().QueryRow(q, args...) }
func (d *swapDB) QueryRowContext(ctx context.Context, q string, args ...any) *sql.Row {
	return d.cur().QueryRowContext(ctx, q, args...)
}
func (d *swapDB) Begin() (*sql.Tx, error) { return d.cur().Begin() }
func (d *swapDB) Close() error            { return d.cur().Close() }

// ReactionEntry aggregates everyone who reacted with one emoji.
type ReactionEntry struct {
	Emoji   string   `json:"emoji"`
	Senders []string `json:"senders"`
}

type PollOption struct {
	Name string `json:"name"`
}

type PollMeta struct {
	Question    string       `json:"question"`
	Options     []PollOption `json:"options"`
	MultiSelect bool         `json:"multiSelect"`
	// Votes maps sender JID -> option names they voted for.
	Votes map[string][]string `json:"votes,omitempty"`
}

type LocationMeta struct {
	Latitude     float64 `json:"latitude"`
	Longitude    float64 `json:"longitude"`
	Name         string  `json:"name,omitempty"`
	Address      string  `json:"address,omitempty"`
	Live         bool    `json:"live,omitempty"`
	ThumbnailURL string  `json:"thumbnailUrl,omitempty"`
}

type ContactEntry struct {
	DisplayName string `json:"displayName"`
	VCard       string `json:"vcard,omitempty"`
}

type ContactMeta struct {
	DisplayName string         `json:"displayName,omitempty"`
	Contacts    []ContactEntry `json:"contacts,omitempty"`
}

type ViewOnceMeta struct {
	MediaType string `json:"mediaType"`
	Viewed    bool   `json:"viewed"`
}

type LinkPreviewMeta struct {
	URL          string `json:"url"`
	Title        string `json:"title,omitempty"`
	Description  string `json:"description,omitempty"`
	ThumbnailURL string `json:"thumbnailUrl,omitempty"`
}

type AlbumItemMeta struct {
	MsgID     string `json:"msgId"`
	MediaURL  string `json:"mediaUrl"`
	MediaType string `json:"mediaType"` // "image" | "video"
	Thumbnail string `json:"thumbnail,omitempty"`
	Caption   string `json:"caption,omitempty"`
}

type AlbumMeta struct {
	Items []AlbumItemMeta `json:"items"`
}

type InteractiveRowMeta struct {
	ID          string `json:"id"`
	Title       string `json:"title"`
	Description string `json:"description,omitempty"`
}

type InteractiveSectionMeta struct {
	Title string               `json:"title,omitempty"`
	Rows  []InteractiveRowMeta `json:"rows"`
}

type InteractiveButtonMeta struct {
	Type     string                   `json:"type"` // "quick_reply" | "cta_url" | "cta_copy" | "single_select"
	ID       string                   `json:"id,omitempty"`
	Text     string                   `json:"text"`
	URL      string                   `json:"url,omitempty"`
	CopyCode string                   `json:"copyCode,omitempty"`
	Sections []InteractiveSectionMeta `json:"sections,omitempty"`
}

type InteractiveCardMeta struct {
	HeaderMediaURL  string                  `json:"headerMediaUrl,omitempty"`
	HeaderMediaType string                  `json:"headerMediaType,omitempty"` // "image" | "video"
	Title           string                  `json:"title,omitempty"`
	Body            string                  `json:"body,omitempty"`
	Footer          string                  `json:"footer,omitempty"`
	Buttons         []InteractiveButtonMeta `json:"buttons"`
}

type InteractiveMeta struct {
	Kind            string                  `json:"kind"` // "buttons" | "list" | "carousel"
	HeaderTitle     string                  `json:"headerTitle,omitempty"`
	HeaderMediaURL  string                  `json:"headerMediaUrl,omitempty"`
	HeaderMediaType string                  `json:"headerMediaType,omitempty"`
	Body            string                  `json:"body"`
	Footer          string                  `json:"footer,omitempty"`
	Buttons         []InteractiveButtonMeta `json:"buttons,omitempty"`
	Cards           []InteractiveCardMeta   `json:"cards,omitempty"`
}

// MessageExtra carries type-specific metadata for poll/location/contact/
// view-once/gif/link-preview messages.
// MessageEdit is one earlier version of an edited message.
type MessageEdit struct {
	Content string `json:"content"`
	// Timestamp is when this version was written, in milliseconds.
	Timestamp int64 `json:"timestamp"`
}

type MessageExtra struct {
	// Edits holds the versions before the current one, oldest first; the
	// message's content is always the latest. EditedAt is when it was last edited.
	Edits        []MessageEdit     `json:"edits,omitempty"`
	EditedAt     int64             `json:"editedAt,omitempty"`
	Poll         *PollMeta         `json:"poll,omitempty"`
	Location     *LocationMeta     `json:"location,omitempty"`
	Contact      *ContactMeta      `json:"contact,omitempty"`
	ViewOnce     *ViewOnceMeta     `json:"viewOnce,omitempty"`
	GIF          bool              `json:"gif,omitempty"`
	LinkPreview  *LinkPreviewMeta  `json:"linkPreview,omitempty"`
	Mentions     []string          `json:"mentions,omitempty"`
	MentionNames map[string]string `json:"mentionNames,omitempty"`
	// MentionChats maps each mentioned JID to the one-to-one chat JID to open
	// for it (a LID resolved to its phone number when known).
	MentionChats map[string]string `json:"mentionChats,omitempty"`
	MentionsMe   bool              `json:"mentionsMe,omitempty"`
	// Disappearing is set on messages sent inside a chat with a disappearing
	// timer. The message is kept here even after WhatsApp removes it on phones.
	Disappearing *DisappearingMeta `json:"disappearing,omitempty"`
	// StatusReply is set on messages that reply to a status (story).
	StatusReply *StatusReplyMeta `json:"statusReply,omitempty"`
	// Thumbnail is the media URL of a video's preview picture (the JPEG
	// WhatsApp sends inside the message).
	Thumbnail string `json:"thumbnail,omitempty"`
	// StickerAudioURL and StickerAudioDuration are set on sound stickers
	// (AudioStickerMessage / StickerMessage with embedded AudioMessage).
	StickerAudioURL      string           `json:"stickerAudioUrl,omitempty"`
	StickerAudioDuration uint32           `json:"stickerAudioDuration,omitempty"`
	Album                *AlbumMeta       `json:"album,omitempty"`
	Interactive          *InteractiveMeta `json:"interactive,omitempty"`
}

// DisappearingMeta records the disappearing timer a message was sent under.
// ExpiresAt is Unix milliseconds.
type DisappearingMeta struct {
	Seconds   uint32 `json:"seconds"`
	ExpiresAt int64  `json:"expiresAt"`
}

// StatusReplyMeta is a snapshot of the status a message replied to, so the
// quote survives after the status itself expires.
type StatusReplyMeta struct {
	StatusID string `json:"statusId"`
	Sender   string `json:"sender,omitempty"`
	Type     string `json:"type,omitempty"`
	Content  string `json:"content,omitempty"`
	MediaURL string `json:"mediaUrl,omitempty"`
}

// MessageReceipt records what WhatsApp reported about one recipient (a group
// member, or the contact in a private chat) and an outgoing message. Timestamps are Unix milliseconds; 0 means the event
// has not been reported. A read implies a delivery, so DeliveredAt is never 0
// when ReadAt is set.
type MessageReceipt struct {
	MessageID   string `json:"messageId"`
	ChatID      string `json:"chatId"`
	JID         string `json:"jid"`
	DeliveredAt int64  `json:"deliveredAt"`
	ReadAt      int64  `json:"readAt"`
}

type Message struct {
	ID          string          `json:"id"`
	ChatID      string          `json:"chatId"`
	From        string          `json:"from"`
	To          string          `json:"to"`
	Content     string          `json:"content"`
	Timestamp   int64           `json:"timestamp"`
	Status      string          `json:"status"`
	Type        string          `json:"type"`
	MediaURL    string          `json:"mediaUrl,omitempty"`
	IsAutomatic bool            `json:"isAutomatic"`
	SenderName  string          `json:"senderName,omitempty"`
	ChatName    string          `json:"chatName,omitempty"`
	ReplyToID   string          `json:"replyToId,omitempty"`
	Forwarded   bool            `json:"forwarded,omitempty"`
	Reactions   []ReactionEntry `json:"reactions,omitempty"`
	Extra       *MessageExtra   `json:"extra,omitempty"`
	// Starred is derived from message_stars, never written through SaveMessage.
	Starred bool `json:"starred,omitempty"`
	// RevokedAt (Unix ms) is set when the sender deleted the message for
	// everyone. The message stays stored and readable here; it is derived from
	// message_revocations, never written through SaveMessage.
	RevokedAt int64 `json:"revokedAt,omitempty"`
	// RawProto is the serialized waE2E.Message of incoming messages; kept for
	// lossless forwarding. Not exposed over JSON.
	RawProto []byte `json:"-"`
	// RawWeb is the serialized waWeb.WebMessageInfo of a media message: what
	// downloading its file later needs (the same as history messages keep).
	RawWeb []byte `json:"-"`
}

type Chat struct {
	ID                string `json:"id"`
	Name              string `json:"name"`
	Avatar            string `json:"avatar"`
	LastMsg           string `json:"lastMsg"`
	LastTime          int64  `json:"lastTime"`
	LastMessageID     string `json:"lastMessageId,omitempty"`
	LastMessageStatus string `json:"lastMessageStatus,omitempty"`
	LastMessageFromMe bool   `json:"lastMessageFromMe,omitempty"`
	Unread            int    `json:"unread"`
	IsActive          bool   `json:"isActive"`
	IsGroup           bool   `json:"isGroup"`
	Archived          bool   `json:"archived"`
	PinnedAt          *int64 `json:"pinnedAt"`
	MuteMode          string `json:"muteMode"`
	MutedUntil        *int64 `json:"mutedUntil"`
	HasUnreadMention  bool   `json:"hasUnreadMention"`
	// DisappearingSecs is the chat's disappearing-messages timer (0 = off).
	DisappearingSecs uint32 `json:"disappearingSecs,omitempty"`
	// CommunityJID and CommunityName are the community a group is linked to.
	CommunityJID  string `json:"communityJid,omitempty"`
	CommunityName string `json:"communityName,omitempty"`
	// IsAnnouncement marks a community's announcement group.
	IsAnnouncement bool `json:"isAnnouncement,omitempty"`
	// ReadOnly is set when only admins may post and this account is not one.
	ReadOnly bool `json:"readOnly,omitempty"`
}

type Contact struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	JID    string `json:"jid"`
	Avatar string `json:"avatar"`
	About  string `json:"about,omitempty"`
}

func messageStoreDSN(dbPath string, foreignKeys bool) string {
	if dbPath == ":memory:" || strings.HasPrefix(dbPath, "file:") {
		return dbPath
	}
	u := &url.URL{
		Scheme: "file",
		Path:   filepath.ToSlash(dbPath),
	}
	q := u.Query()
	q.Set("_journal_mode", "WAL")
	q.Set("_busy_timeout", "5000")
	q.Set("_synchronous", "NORMAL")
	if foreignKeys {
		q.Set("_foreign_keys", "on")
	}
	u.RawQuery = q.Encode()
	return u.String()
}

func NewMessageStore(dbPath string) (*MessageStore, error) {
	db, err := sql.Open("sqlite3", messageStoreDSN(dbPath, false))
	if err != nil {
		return nil, fmt.Errorf("failed to open database: %w", err)
	}

	store := &MessageStore{}
	store.db.db = db

	if err := store.init(); err != nil {
		return nil, fmt.Errorf("failed to initialize database: %w", err)
	}

	return store, nil
}

// Switch points the store at another database file (one per WhatsApp account),
// creating its parent directory and schema when needed. Callers keep using the
// same *MessageStore. On error the current database stays active.
func (s *MessageStore) Switch(dbPath string) error {
	if dir := filepath.Dir(dbPath); dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return fmt.Errorf("failed to create database directory: %w", err)
		}
	}
	next, err := sql.Open("sqlite3", messageStoreDSN(dbPath, true))
	if err != nil {
		return fmt.Errorf("failed to open database: %w", err)
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	prev := s.db.swap(next)
	if err := s.initLocked(); err != nil {
		s.db.swap(prev)
		_ = next.Close()
		return fmt.Errorf("failed to initialize database: %w", err)
	}
	if prev != nil {
		_ = prev.Close()
	}
	return nil
}

func (s *MessageStore) init() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.initLocked()
}

// initLocked creates/migrates the schema; the caller holds s.mu.
func (s *MessageStore) initLocked() error {
	for _, pragma := range []string{
		`PRAGMA journal_mode=WAL;`,
		`PRAGMA synchronous=NORMAL;`,
		`PRAGMA busy_timeout=5000;`,
	} {
		_, _ = s.db.Exec(pragma)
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
		if _, err := s.db.Exec(query); err != nil {
			return fmt.Errorf("failed to create table: %w", err)
		}
	}

	if err := s.initGroupTables(); err != nil {
		return fmt.Errorf("failed to create group tables: %w", err)
	}

	// Migration: Add is_automatic column if it doesn't exist
	_, _ = s.db.Exec("ALTER TABLE history_media_runs ADD COLUMN recovered INTEGER DEFAULT 0")
	_, _ = s.db.Exec("ALTER TABLE history_sync_runs ADD COLUMN options_json TEXT DEFAULT ''")
	_, _ = s.db.Exec("ALTER TABLE history_sync_runs ADD COLUMN chats_skipped INTEGER DEFAULT 0")
	_, _ = s.db.Exec("ALTER TABLE history_sync_runs ADD COLUMN active_ms INTEGER DEFAULT 0")
	_, _ = s.db.Exec("ALTER TABLE message_read_receipts ADD COLUMN delivered_at INTEGER NOT NULL DEFAULT 0")
	_, _ = s.db.Exec("ALTER TABLE messages ADD COLUMN is_automatic INTEGER DEFAULT 0")
	_, _ = s.db.Exec("ALTER TABLE messages ADD COLUMN sender_name TEXT")
	_, _ = s.db.Exec("ALTER TABLE chats ADD COLUMN unread INTEGER DEFAULT 0")
	_, _ = s.db.Exec("ALTER TABLE chats ADD COLUMN archived INTEGER DEFAULT 0")
	_, _ = s.db.Exec("ALTER TABLE chats ADD COLUMN pinned_at INTEGER")
	_, _ = s.db.Exec("ALTER TABLE chats ADD COLUMN mute_mode TEXT DEFAULT 'off'")
	_, _ = s.db.Exec("ALTER TABLE chats ADD COLUMN muted_until INTEGER")
	_, _ = s.db.Exec("ALTER TABLE messages ADD COLUMN raw_message BLOB")
	_, _ = s.db.Exec("ALTER TABLE messages ADD COLUMN forwarded INTEGER DEFAULT 0")
	_, _ = s.db.Exec("ALTER TABLE messages ADD COLUMN reactions TEXT")
	_, _ = s.db.Exec("ALTER TABLE messages ADD COLUMN extra_meta TEXT")
	_, _ = s.db.Exec("ALTER TABLE messages ADD COLUMN fwd_proto BLOB")
	// Soft-delete markers (ms epoch). Deleting a chat/message on the phone only
	// flags the row here; the data is kept.
	_, _ = s.db.Exec("ALTER TABLE messages ADD COLUMN deleted_at INTEGER")
	_, _ = s.db.Exec("ALTER TABLE chats ADD COLUMN deleted_at INTEGER")
	_, _ = s.db.Exec("ALTER TABLE contacts ADD COLUMN about TEXT")
	_, _ = s.db.Exec("ALTER TABLE chats ADD COLUMN ephemeral_secs INTEGER DEFAULT 0")
	// Partial indexes rely on migrated columns (deleted_at, raw_message, fwd_proto).
	_, _ = s.db.Exec(`CREATE INDEX IF NOT EXISTS idx_messages_live_media_repair
		ON messages(id)
		WHERE msg_type IN ('image','video','gif','sticker','document','audio','ptt')
		AND ifnull(media_url, '') = '' AND raw_message IS NULL AND fwd_proto IS NOT NULL AND deleted_at IS NULL`)
	_, _ = s.db.Exec(`CREATE INDEX IF NOT EXISTS idx_messages_history_media_pending
		ON messages(msg_type, timestamp DESC)
		WHERE raw_message IS NOT NULL AND deleted_at IS NULL AND media_url LIKE '` + historyMediaPlaceholder + `'`)
	_, _ = s.db.Exec("UPDATE chats SET unread = 0 WHERE unread IS NULL")
	_, _ = s.db.Exec("UPDATE chats SET archived = 0 WHERE archived IS NULL")
	_, _ = s.db.Exec("UPDATE chats SET mute_mode = 'off' WHERE mute_mode IS NULL OR mute_mode = ''")
	// Older databases already have the unconditional version of this trigger.
	// Recreate it so importing old history can never move a chat preview backwards.
	_, _ = s.db.Exec("DROP TRIGGER IF EXISTS update_chat_timestamp")
	_, _ = s.db.Exec(`CREATE TRIGGER update_chat_timestamp
		AFTER INSERT ON messages
		BEGIN
			UPDATE chats SET last_msg = NEW.content, last_time = NEW.timestamp, updated_at = strftime('%s', 'now')
			WHERE id = NEW.chat_id AND COALESCE(last_time, 0) <= NEW.timestamp;
		END`)

	// Starred stickers synced from the phone are tagged source='wa'; the
	// ones saved from this app keep the default 'custom'.
	_, _ = s.db.Exec(`ALTER TABLE favorite_stickers ADD COLUMN source TEXT DEFAULT 'custom'`)
	_, _ = s.db.Exec(`ALTER TABLE favorite_stickers ADD COLUMN audio_url TEXT DEFAULT ''`)

	// Migration: Ensure favorite_stickers has the 'id' column (handling old implementation)
	var tableExists bool
	err := s.db.QueryRow("SELECT count(*) FROM sqlite_master WHERE type='table' AND name='favorite_stickers'").Scan(&tableExists)
	if err == nil && tableExists {
		// Check if 'id' column exists
		var idExists bool
		rows, err := s.db.Query("PRAGMA table_info(favorite_stickers)")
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
			_, _ = s.db.Exec("DROP TABLE favorite_stickers")
			_, _ = s.db.Exec(`CREATE TABLE favorite_stickers (
                                id TEXT PRIMARY KEY,
                                media_url TEXT,
                                is_animated INTEGER DEFAULT 0,
                                created_at INTEGER DEFAULT (strftime('%s', 'now'))
                        )`)
		}
	}

	s.backfillStickerAudioMeta()

	return nil
}

// backfillStickerAudioMeta scans previously stored sticker messages whose
// raw_message protobuf carries an embedded StickerMessage.AudioMessage
// (saved before extra_meta persisted stickerAudioUrl) and attaches an on-demand
// sticker-audio endpoint URL so existing sound stickers become playable immediately.
func (s *MessageStore) backfillStickerAudioMeta() {
	rows, err := s.db.Query(`
		SELECT id, chat_id, raw_message, ifnull(extra_meta, '')
		FROM messages
		WHERE msg_type = 'sticker'
		  AND raw_message IS NOT NULL
		  AND length(raw_message) > 0
		  AND (extra_meta IS NULL OR extra_meta NOT LIKE '%stickerAudioUrl%')
	`)
	if err != nil {
		return
	}
	type pending struct {
		id       string
		chatID   string
		extraRaw string
		duration uint32
	}
	var updates []pending
	for rows.Next() {
		var id, chatID, extraRaw string
		var raw []byte
		if err := rows.Scan(&id, &chatID, &raw, &extraRaw); err != nil || len(raw) == 0 {
			continue
		}
		var webMsg waWeb.WebMessageInfo
		if proto.Unmarshal(raw, &webMsg) != nil || webMsg.GetMessage() == nil {
			continue
		}
		inner := webMsg.GetMessage()
		if unwrapped := inner.GetAudioStickerMessage().GetMessage(); unwrapped != nil {
			inner = unwrapped
		}
		audio := inner.GetStickerMessage().GetAudioMessage()
		if audio == nil {
			continue
		}
		updates = append(updates, pending{
			id:       id,
			chatID:   chatID,
			extraRaw: extraRaw,
			duration: audio.GetSeconds(),
		})
	}
	rows.Close()

	for _, u := range updates {
		var extra MessageExtra
		if u.extraRaw != "" {
			_ = json.Unmarshal([]byte(u.extraRaw), &extra)
		}
		if extra.StickerAudioURL != "" {
			continue
		}
		extra.StickerAudioURL = fmt.Sprintf("/chats/%s/messages/%s/sticker-audio", url.PathEscape(u.chatID), url.PathEscape(u.id))
		extra.StickerAudioDuration = u.duration
		if encoded, err := json.Marshal(&extra); err == nil {
			_, _ = s.db.Exec("UPDATE messages SET extra_meta = ? WHERE id = ?", string(encoded), u.id)
		}
	}
}

func (s *MessageStore) SaveLIDMapping(lid, pnJID string) error {
	s.mu.RLock()
	var existing string
	err := s.db.QueryRow(`SELECT pn_jid FROM lid_mapping WHERE lid = ?`, lid).Scan(&existing)
	s.mu.RUnlock()
	if err == nil && existing == pnJID {
		return nil
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	fmt.Printf("[DB] Saving LID mapping: %s -> %s\n", lid, pnJID)
	_, err = s.db.Exec(`
                INSERT OR REPLACE INTO lid_mapping (lid, pn_jid)
                VALUES (?, ?)
        `, lid, pnJID)

	return err
}

func (s *MessageStore) ResolveChatID(chatID string) string {
	s.mu.RLock()
	defer s.mu.RUnlock()

	if strings.HasSuffix(chatID, "@lid") {
		var pnJID string
		err := s.db.QueryRow("SELECT pn_jid FROM lid_mapping WHERE lid = ?", chatID).Scan(&pnJID)
		if err == nil && pnJID != "" {
			return pnJID
		}
	} else if strings.HasSuffix(chatID, "@s.whatsapp.net") || strings.HasSuffix(chatID, "@g.us") {
		var lid string
		err := s.db.QueryRow("SELECT lid FROM lid_mapping WHERE pn_jid = ?", chatID).Scan(&lid)
		if err == nil && lid != "" {
			return chatID
		}
	}

	return chatID
}

// GetAllLIDMappings returns the full lid -> pn_jid map in a single query.
func (s *MessageStore) GetAllLIDMappings() (map[string]string, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	rows, err := s.db.Query(`SELECT lid, pn_jid FROM lid_mapping`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	mappings := make(map[string]string)
	for rows.Next() {
		var lid, pn string
		if err := rows.Scan(&lid, &pn); err != nil {
			return nil, err
		}
		if lid != "" && pn != "" {
			mappings[lid] = pn
		}
	}
	return mappings, rows.Err()
}

// messageColumns is the shared SELECT list for the messages table. Every
// query that returns message rows must use it so scans stay in sync.
const messageColumns = `id, chat_id,
	CASE WHEN sender_id LIKE '%@lid' THEN COALESCE((SELECT pn_jid FROM lid_mapping WHERE lid = sender_id), sender_id) ELSE sender_id END as sender_id,
	receiver_id, content, timestamp, status, msg_type, ifnull(media_url, '') as media_url,
	is_automatic, ifnull(sender_name, '') as sender_name, ifnull(metadata, '') as reply_to_id,
	ifnull(forwarded, 0) as forwarded, ifnull(reactions, '') as reactions, ifnull(extra_meta, '') as extra_meta,
	EXISTS(SELECT 1 FROM message_stars WHERE message_id = messages.id AND starred = 1) as starred,
	COALESCE((SELECT revoked_at FROM message_revocations WHERE message_id = messages.id), 0) as revoked_at`

func decodeMessageMeta(msg *Message, forwarded int, reactionsJSON, extraJSON string) {
	msg.Forwarded = forwarded == 1
	if reactionsJSON != "" {
		var reactions []ReactionEntry
		if json.Unmarshal([]byte(reactionsJSON), &reactions) == nil {
			msg.Reactions = reactions
		}
	}
	if extraJSON != "" {
		var extra MessageExtra
		if json.Unmarshal([]byte(extraJSON), &extra) == nil && (extra.Poll != nil || extra.Location != nil || extra.Contact != nil || extra.ViewOnce != nil || extra.GIF || extra.LinkPreview != nil || len(extra.Mentions) > 0 || len(extra.Edits) > 0 || extra.Disappearing != nil || extra.StatusReply != nil || extra.Thumbnail != "" || extra.StickerAudioURL != "" || extra.Album != nil || extra.Interactive != nil) {
			msg.Extra = &extra
		}
	}
}

// rowScanner is satisfied by *sql.Row and *sql.Rows.
type rowScanner interface {
	Scan(dest ...any) error
}

// scanMessageRow reads one messageColumns row; extra receives any columns
// appended after them.
func scanMessageRow(sc rowScanner, extra ...any) (Message, error) {
	var msg Message
	var isAuto, forwarded, starred int
	var reactionsJSON, extraJSON string
	dest := []any{
		&msg.ID, &msg.ChatID, &msg.From, &msg.To, &msg.Content, &msg.Timestamp,
		&msg.Status, &msg.Type, &msg.MediaURL, &isAuto, &msg.SenderName,
		&msg.ReplyToID, &forwarded, &reactionsJSON, &extraJSON, &starred, &msg.RevokedAt,
	}
	if err := sc.Scan(append(dest, extra...)...); err != nil {
		return msg, err
	}
	msg.IsAutomatic = isAuto == 1
	msg.Starred = starred == 1
	decodeMessageMeta(&msg, forwarded, reactionsJSON, extraJSON)
	return msg, nil
}

// scanMessages reads rows produced by a messageColumns query.
func scanMessages(rows *sql.Rows) ([]Message, error) {
	defer rows.Close()

	var messages []Message
	for rows.Next() {
		msg, err := scanMessageRow(rows)
		if err != nil {
			return nil, err
		}
		messages = append(messages, msg)
	}
	return messages, rows.Err()
}

func (s *MessageStore) SaveMessage(msg *Message) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	// Insert or update chat
	var chatExists bool
	err = tx.QueryRow("SELECT COUNT(*) > 0 FROM chats WHERE id = ?", msg.ChatID).Scan(&chatExists)
	if err != nil {
		return err
	}

	if !chatExists {
		name := msg.ChatName
		if name == "" {
			name = msg.SenderName
		}
		if name == "" {
			name = msg.ChatID
		}
		isGroup := 0
		if strings.HasSuffix(msg.ChatID, "@g.us") {
			isGroup = 1
		}
		unread := 0
		if msg.Status == "received" {
			unread = 1
		}
		_, err = tx.Exec(`
                        INSERT INTO chats (id, name, last_msg, last_time, unread, is_active, is_group)
                        VALUES (?, ?, ?, ?, ?, 1, ?)
                `, msg.ChatID, name, msg.Content, msg.Timestamp, unread, isGroup)
	} else {
		// Update chat name if provided
		if msg.ChatName != "" {
			if msg.Status == "received" {
				_, err = tx.Exec(`
                                        UPDATE chats SET name = ?, last_msg = ?, last_time = ?, unread = ifnull(unread, 0) + 1, updated_at = ?
                                        WHERE id = ?
                                `, msg.ChatName, msg.Content, msg.Timestamp, time.Now().Unix(), msg.ChatID)
			} else {
				_, err = tx.Exec(`
                                        UPDATE chats SET name = ?, last_msg = ?, last_time = ?, updated_at = ?
                                        WHERE id = ?
                                `, msg.ChatName, msg.Content, msg.Timestamp, time.Now().Unix(), msg.ChatID)
			}
		} else {
			if msg.Status == "received" {
				_, err = tx.Exec(`
                                        UPDATE chats SET last_msg = ?, last_time = ?, unread = ifnull(unread, 0) + 1, updated_at = ?
                                        WHERE id = ?
                                `, msg.Content, msg.Timestamp, time.Now().Unix(), msg.ChatID)
			} else {
				_, err = tx.Exec(`
                                        UPDATE chats SET last_msg = ?, last_time = ?, updated_at = ?
                                        WHERE id = ?
                                `, msg.Content, msg.Timestamp, time.Now().Unix(), msg.ChatID)
			}
		}
	}
	if err != nil {
		return err
	}

	// A message newer than a phone-side delete brings the chat back.
	if _, err = tx.Exec(`UPDATE chats SET deleted_at = NULL WHERE id = ? AND deleted_at IS NOT NULL AND deleted_at < ?`, msg.ChatID, msg.Timestamp); err != nil {
		return err
	}

	// Insert message
	var reactionsJSON any
	if msg.Reactions != nil {
		b, _ := json.Marshal(msg.Reactions)
		reactionsJSON = string(b)
	}
	var extraJSON any
	if msg.Extra != nil {
		b, _ := json.Marshal(msg.Extra)
		extraJSON = string(b)
	}
	_, err = tx.Exec(`
                INSERT OR REPLACE INTO messages (id, chat_id, sender_id, receiver_id, content, timestamp, status, msg_type, media_url, is_automatic, sender_name, metadata, forwarded, reactions, extra_meta, fwd_proto, raw_message)
                VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, COALESCE(?, (SELECT raw_message FROM messages WHERE id = ?)))
        `, msg.ID, msg.ChatID, msg.From, msg.To, msg.Content, msg.Timestamp, msg.Status, msg.Type, msg.MediaURL, func() int {
		if msg.IsAutomatic {
			return 1
		}
		return 0
	}(), msg.SenderName, msg.ReplyToID, func() int {
		if msg.Forwarded {
			return 1
		}
		return 0
	}(), reactionsJSON, extraJSON, msg.RawProto, msg.RawWeb, msg.ID)
	if err != nil {
		return err
	}

	return tx.Commit()
}

// HasMessage reports whether a message ID has already been persisted. WhatsApp
// may echo a message sent from another linked device after the send request has
// already been logged locally.
func (s *MessageStore) HasMessage(messageID string) bool {
	s.mu.RLock()
	defer s.mu.RUnlock()

	var exists bool
	if err := s.db.QueryRow(`SELECT EXISTS(SELECT 1 FROM messages WHERE id = ?)`, messageID).Scan(&exists); err != nil {
		return false
	}
	return exists
}
func (s *MessageStore) GetMessages(chatID string, limit int, before int64, after int64) ([]Message, error) {
	return s.GetMessagePage(chatID, limit, before, after, "")
}

// GetMessagePage breaks timestamp ties with the boundary row's ID. Older
// clients without a cursor retain strict timestamp-only pagination.
func (s *MessageStore) GetMessagePage(chatID string, limit int, before, after int64, cursor string) ([]Message, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	var query string
	var args []interface{}

	baseQuery := `
		WITH linked_chats AS (
			SELECT ? as id
			UNION
			SELECT lid FROM lid_mapping WHERE pn_jid = ?
			UNION
			SELECT pn_jid FROM lid_mapping WHERE lid = ?
		)
		SELECT ` + messageColumns + `
		FROM messages
		WHERE chat_id IN (SELECT id FROM linked_chats WHERE id IS NOT NULL)
		AND deleted_at IS NULL`

	if before > 0 && cursor != "" {
		query = baseQuery + ` AND (timestamp, rowid) < (?, COALESCE((SELECT rowid FROM messages WHERE id = ?), 0)) ORDER BY timestamp DESC, rowid DESC LIMIT ?`
		args = []interface{}{chatID, chatID, chatID, before, cursor, limit}
	} else if after > 0 && cursor != "" {
		query = baseQuery + ` AND (timestamp, rowid) > (?, COALESCE((SELECT rowid FROM messages WHERE id = ?), 9223372036854775807)) ORDER BY timestamp ASC, rowid ASC LIMIT ?`
		args = []interface{}{chatID, chatID, chatID, after, cursor, limit}
	} else if before > 0 {
		query = baseQuery + ` AND timestamp < ? ORDER BY timestamp DESC, rowid DESC LIMIT ?`
		args = []interface{}{chatID, chatID, chatID, before, limit}
	} else if after > 0 {
		query = baseQuery + ` AND timestamp > ? ORDER BY timestamp ASC, rowid ASC LIMIT ?`
		args = []interface{}{chatID, chatID, chatID, after, limit}
	} else {
		query = baseQuery + ` ORDER BY timestamp DESC, rowid DESC LIMIT ?`
		args = []interface{}{chatID, chatID, chatID, limit}
	}

	rows, err := s.db.Query(query, args...)
	if err != nil {
		return nil, err
	}

	messages, err := scanMessages(rows)
	if err != nil {
		return nil, err
	}

	// Reverse to get chronological order if we were fetching "before" or the latest
	if after == 0 {
		for i, j := 0, len(messages)-1; i < j; i, j = i+1, j-1 {
			messages[i], messages[j] = messages[j], messages[i]
		}
	}

	return messages, nil
}

func (s *MessageStore) SearchMessages(chatID string, query string, limit int) ([]Message, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	sql := `
		WITH linked_chats AS (
			SELECT ? as id
			UNION
			SELECT lid FROM lid_mapping WHERE pn_jid = ?
			UNION
			SELECT pn_jid FROM lid_mapping WHERE lid = ?
		)
		SELECT ` + messageColumns + `
		FROM messages
		WHERE chat_id IN (SELECT id FROM linked_chats WHERE id IS NOT NULL)
		AND deleted_at IS NULL
		AND content LIKE ?
		ORDER BY timestamp DESC
		LIMIT ?
	`
	args := []interface{}{chatID, chatID, chatID, "%" + query + "%", limit}

	rows, err := s.db.Query(sql, args...)
	if err != nil {
		return nil, err
	}
	return scanMessages(rows)
}

func (s *MessageStore) GetMessageContext(chatID string, messageID string, limit int) ([]Message, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	var targetTimestamp int64
	err := s.db.QueryRow("SELECT timestamp FROM messages WHERE id = ?", messageID).Scan(&targetTimestamp)
	if err != nil {
		return nil, err
	}

	half := limit / 2

	// Get messages before
	before, err := s.GetMessages(chatID, half, targetTimestamp, 0)
	if err != nil {
		return nil, err
	}

	// Get target message
	targetMsg, err := scanMessageRow(s.db.QueryRow(`
		SELECT `+messageColumns+`
		FROM messages WHERE id = ?
	`, messageID))
	if err != nil {
		return nil, err
	}

	// Get messages after
	after, err := s.GetMessages(chatID, half, 0, targetTimestamp)
	if err != nil {
		return nil, err
	}

	result := append(before, targetMsg)
	result = append(result, after...)

	return result, nil
}

func (s *MessageStore) GetChats() ([]Chat, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	query := `
                WITH normalized_chats AS (
                    SELECT 
                        CASE 
                            WHEN c.id LIKE '%@lid' THEN COALESCE((SELECT pn_jid FROM lid_mapping WHERE lid = c.id), c.id)
                            WHEN c.id LIKE '%@s.whatsapp.net' THEN c.id
                            ELSE c.id
                        END as target_id,
                        c.name,
                        c.avatar,
                        c.last_msg,
                        c.last_time,
                        c.unread,
                        c.is_active,
                        c.is_group,
			c.archived,
			c.pinned_at,
			c.mute_mode,
			c.muted_until,
			COALESCE(c.ephemeral_secs, 0) as ephemeral_secs,
                        c.id as original_id
                    FROM chats c
                    WHERE c.deleted_at IS NULL
                ),
                grouped_chats AS (
                    SELECT 
                        target_id, 
						COALESCE(MAX(CASE WHEN name != target_id AND name != '' AND name NOT LIKE '%@%' THEN name END), MAX(name), target_id) as name,
                        COALESCE(MAX(CASE WHEN avatar != '' THEN avatar END), '') as avatar,
                        MAX(last_time) as last_time,
                        SUM(unread) as unread,
                        MAX(is_active) as is_active,
			MAX(is_group) as is_group,
			MAX(archived) as archived,
			MAX(pinned_at) as pinned_at,
			COALESCE(MAX(CASE WHEN mute_mode != 'off' THEN mute_mode END), 'off') as mute_mode,
			MAX(muted_until) as muted_until,
			MAX(ephemeral_secs) as ephemeral_secs
                    FROM normalized_chats
                    GROUP BY target_id
                ),
                per_raw_last_message AS (
                    SELECT
                        c.id AS chat_id,
                        (
                            SELECT m.id
                            FROM messages m
                            WHERE m.chat_id = c.id AND m.deleted_at IS NULL
                            ORDER BY m.timestamp DESC, m.rowid DESC
                            LIMIT 1
                        ) AS message_id
                    FROM chats c
                    WHERE c.deleted_at IS NULL
                ),
                chat_last_messages AS (
                    SELECT
                        nc.target_id,
                        m.id,
                        m.status,
                        m.sender_id,
                        ROW_NUMBER() OVER (PARTITION BY nc.target_id ORDER BY m.timestamp DESC, m.rowid DESC) AS rn
                    FROM normalized_chats nc
                    JOIN per_raw_last_message pr ON pr.chat_id = nc.original_id
                    JOIN messages m ON m.id = pr.message_id
                ),
                chat_last_previews AS (
                    SELECT
                        target_id,
                        last_msg,
                        ROW_NUMBER() OVER (PARTITION BY target_id ORDER BY last_time DESC) AS rn
                    FROM normalized_chats
                )
                SELECT 
                    g.target_id, 
                    g.name, 
                    g.avatar, 
                    COALESCE(lp.last_msg, '') as last_msg,
                    g.last_time,
                    COALESCE(last_message.id, ''),
                    COALESCE(last_message.status, ''),
                    COALESCE(last_message.sender_id = 'me', 0),
                    g.unread,
                    g.is_active,
			g.is_group,
			g.archived,
			g.pinned_at,
			g.mute_mode,
			g.muted_until,
			g.ephemeral_secs,
			COALESCE(gc.community_jid, ''),
			COALESCE(parent.name, ''),
			COALESCE(gc.is_announcement, 0),
			COALESCE(gc.announce, 0),
			COALESCE(gc.own_role, '')
                FROM grouped_chats g
                LEFT JOIN chat_last_messages last_message ON last_message.target_id = g.target_id AND last_message.rn = 1
                LEFT JOIN chat_last_previews lp ON lp.target_id = g.target_id AND lp.rn = 1
                LEFT JOIN group_cache gc ON gc.jid = g.target_id
                LEFT JOIN group_cache parent ON parent.jid = gc.community_jid AND gc.community_jid <> ''
                WHERE COALESCE(gc.is_community, 0) = 0
                ORDER BY g.last_time DESC
        `

	rows, err := s.db.Query(query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var chats []Chat
	for rows.Next() {
		var chat Chat
		var isActive, isGroup, archived, isAnnouncement, announce int
		var ownRole string
		var pinnedAt, mutedUntil sql.NullInt64
		err := rows.Scan(
			&chat.ID,
			&chat.Name,
			&chat.Avatar,
			&chat.LastMsg,
			&chat.LastTime,
			&chat.LastMessageID,
			&chat.LastMessageStatus,
			&chat.LastMessageFromMe,
			&chat.Unread,
			&isActive,
			&isGroup,
			&archived,
			&pinnedAt,
			&chat.MuteMode,
			&mutedUntil,
			&chat.DisappearingSecs,
			&chat.CommunityJID,
			&chat.CommunityName,
			&isAnnouncement,
			&announce,
			&ownRole,
		)
		if err != nil {
			return nil, err
		}
		chat.IsActive = isActive == 1
		chat.IsGroup = isGroup == 1
		chat.Archived = archived == 1
		chat.IsAnnouncement = isAnnouncement == 1
		chat.ReadOnly = readOnlyRole(announce == 1, ownRole)
		if pinnedAt.Valid && pinnedAt.Int64 > 0 {
			v := pinnedAt.Int64
			chat.PinnedAt = &v
		}
		if chat.MuteMode == "until" && mutedUntil.Valid && mutedUntil.Int64 > time.Now().UnixMilli() {
			v := mutedUntil.Int64
			chat.MutedUntil = &v
		} else if chat.MuteMode == "until" {
			chat.MuteMode = "off"
		}
		chats = append(chats, chat)
	}

	return chats, nil
}

func (s *MessageStore) GetContacts() ([]Contact, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	query := `
                SELECT id, name, jid, ifnull(avatar, '') as avatar, ifnull(about, '') as about
                FROM contacts
                ORDER BY name ASC
        `

	rows, err := s.db.Query(query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var contacts []Contact
	for rows.Next() {
		var contact Contact
		err := rows.Scan(
			&contact.ID,
			&contact.Name,
			&contact.JID,
			&contact.Avatar,
			&contact.About,
		)
		if err != nil {
			return nil, err
		}
		contacts = append(contacts, contact)
	}

	return contacts, nil
}

func (s *MessageStore) SaveContact(contact *Contact) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	_, err := s.db.Exec(`
                INSERT INTO contacts (id, name, jid, avatar, updated_at)
                VALUES (?, ?, ?, ?, ?)
                ON CONFLICT(id) DO UPDATE SET name = excluded.name, jid = excluded.jid, avatar = excluded.avatar, updated_at = excluded.updated_at
        `, contact.ID, contact.Name, contact.JID, contact.Avatar, time.Now().Unix())

	return err
}

// UpdateContactName refreshes a contact's local display name without erasing a
// previously cached profile-picture URL.
func (s *MessageStore) UpdateContactName(jid, name string) error {
	jid = strings.TrimSpace(jid)
	name = strings.TrimSpace(name)
	if jid == "" || name == "" {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	result, err := s.db.Exec(`UPDATE contacts SET name = ?, updated_at = ? WHERE jid = ?`, name, time.Now().Unix(), jid)
	if err != nil {
		return err
	}
	updated, err := result.RowsAffected()
	if err != nil || updated > 0 {
		return err
	}
	_, err = s.db.Exec(`INSERT OR IGNORE INTO contacts (id, name, jid, avatar, updated_at) VALUES (?, ?, ?, '', ?)`, jid, name, jid, time.Now().Unix())
	return err
}

func (s *MessageStore) UpdateChatLastMessage(chatID, content string, timestamp int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	_, err := s.db.Exec(`
                UPDATE chats
                SET last_msg = ?, last_time = ?, updated_at = ?
                WHERE id = ?
        `, content, timestamp, time.Now().Unix(), chatID)

	return err
}

func (s *MessageStore) MarkAsRead(chatID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	// Update all linked chat IDs (handle @lid and @s.whatsapp.net duality)
	_, err := s.db.Exec(`
		UPDATE chats SET unread = 0, updated_at = ?
		WHERE id = ?
		   OR id IN (SELECT lid FROM lid_mapping WHERE pn_jid = ?)
		   OR id IN (SELECT pn_jid FROM lid_mapping WHERE lid = ?)
	`, time.Now().Unix(), chatID, chatID, chatID)

	return err
}

// MarkChatDeleted soft-deletes a chat that was deleted on another device: the
// chat is hidden and its messages up to tsMs are flagged, but nothing is
// removed. It returns false when the chat has newer activity than the delete
// (e.g. a replayed old event), in which case nothing changes.
func (s *MessageStore) MarkChatDeleted(chatID string, tsMs int64) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	var last sql.NullInt64
	if err := s.db.QueryRow(`
		SELECT MAX(last_time) FROM chats
		WHERE id = ?
		   OR id IN (SELECT lid FROM lid_mapping WHERE pn_jid = ?)
		   OR id IN (SELECT pn_jid FROM lid_mapping WHERE lid = ?)
	`, chatID, chatID, chatID).Scan(&last); err != nil {
		return false, err
	}
	if !last.Valid || last.Int64 > tsMs {
		return false, nil
	}
	if err := s.flagChatMessagesLocked(chatID, tsMs); err != nil {
		return false, err
	}
	_, err := s.db.Exec(`
		UPDATE chats SET deleted_at = ?, unread = 0, last_msg = '', updated_at = ?
		WHERE id = ?
		   OR id IN (SELECT lid FROM lid_mapping WHERE pn_jid = ?)
		   OR id IN (SELECT pn_jid FROM lid_mapping WHERE lid = ?)
	`, tsMs, time.Now().Unix(), chatID, chatID, chatID)
	return err == nil, err
}

// MarkChatCleared soft-deletes every message up to tsMs in a chat that was
// cleared on another device; the chat itself stays in the list, empty.
func (s *MessageStore) MarkChatCleared(chatID string, tsMs int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if err := s.flagChatMessagesLocked(chatID, tsMs); err != nil {
		return err
	}
	_, err := s.db.Exec(`
		UPDATE chats SET unread = 0, updated_at = ?,
			last_msg = COALESCE((SELECT content FROM messages WHERE chat_id = chats.id AND deleted_at IS NULL ORDER BY timestamp DESC LIMIT 1), '')
		WHERE id = ?
		   OR id IN (SELECT lid FROM lid_mapping WHERE pn_jid = ?)
		   OR id IN (SELECT pn_jid FROM lid_mapping WHERE lid = ?)
	`, time.Now().Unix(), chatID, chatID, chatID)
	return err
}

func (s *MessageStore) flagChatMessagesLocked(chatID string, tsMs int64) error {
	_, err := s.db.Exec(`
		UPDATE messages SET deleted_at = ?
		WHERE deleted_at IS NULL AND timestamp <= ?
		  AND (chat_id = ?
		    OR chat_id IN (SELECT lid FROM lid_mapping WHERE pn_jid = ?)
		    OR chat_id IN (SELECT pn_jid FROM lid_mapping WHERE lid = ?))
	`, tsMs, tsMs, chatID, chatID, chatID)
	return err
}

// MarkMessageDeleted soft-deletes one message ("delete for me" on another
// device) and refreshes its chat's preview. It returns the message's chat ID
// and the chat's new preview, or "" when the message is unknown or already
// flagged.
func (s *MessageStore) MarkMessageDeleted(msgID string, tsMs int64) (chatID, lastMsg string, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if err := s.db.QueryRow(`SELECT chat_id FROM messages WHERE id = ? AND deleted_at IS NULL`, msgID).Scan(&chatID); err != nil {
		if err == sql.ErrNoRows {
			return "", "", nil
		}
		return "", "", err
	}
	if _, err := s.db.Exec(`UPDATE messages SET deleted_at = ? WHERE id = ?`, tsMs, msgID); err != nil {
		return "", "", err
	}
	err = s.db.QueryRow(`SELECT COALESCE((SELECT content FROM messages WHERE chat_id = ? AND deleted_at IS NULL ORDER BY timestamp DESC LIMIT 1), '')`, chatID).Scan(&lastMsg)
	if err != nil {
		return "", "", err
	}
	_, err = s.db.Exec(`UPDATE chats SET last_msg = ? WHERE id = ?`, lastMsg, chatID)
	return chatID, lastMsg, err
}

// ApplyPushName propagates a contact's new push name (display name chosen by
// the contact) to the stored contact and 1:1 chat name. A name the user set
// themselves (address book) is left alone: only a name that is empty, the raw
// JID or the previous push name is replaced. It returns true if the chat name
// changed.
func (s *MessageStore) ApplyPushName(jid, oldName, newName string) (bool, error) {
	jid = strings.TrimSpace(jid)
	newName = strings.TrimSpace(newName)
	if jid == "" || newName == "" {
		return false, nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	now := time.Now().Unix()
	result, err := s.db.Exec(`UPDATE contacts SET name = ?, updated_at = ? WHERE jid = ? AND (name = '' OR name = jid OR name = ?)`, newName, now, jid, oldName)
	if err != nil {
		return false, err
	}
	if n, _ := result.RowsAffected(); n == 0 {
		if _, err := s.db.Exec(`INSERT OR IGNORE INTO contacts (id, name, jid, avatar, updated_at) VALUES (?, ?, ?, '', ?)`, jid, newName, jid, now); err != nil {
			return false, err
		}
	}
	result, err = s.db.Exec(`UPDATE chats SET name = ?, updated_at = ? WHERE id = ? AND is_group = 0 AND (name = '' OR name = id OR name = ?)`, newName, now, jid, oldName)
	if err != nil {
		return false, err
	}
	n, _ := result.RowsAffected()
	return n > 0, nil
}

// SaveContactAbout stores a contact's "about" text.
func (s *MessageStore) SaveContactAbout(jid, about string) error {
	jid = strings.TrimSpace(jid)
	if jid == "" {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	result, err := s.db.Exec(`UPDATE contacts SET about = ? WHERE jid = ?`, about, jid)
	if err != nil {
		return err
	}
	if n, err := result.RowsAffected(); err != nil || n > 0 {
		return err
	}
	_, err = s.db.Exec(`INSERT OR IGNORE INTO contacts (id, name, jid, avatar, about, updated_at) VALUES (?, '', ?, '', ?, ?)`, jid, jid, about, time.Now().Unix())
	return err
}

// MarkChatUnread flags a chat as unread (marked unread on another device). A
// chat that already has unread messages is left as is; it returns whether
// anything changed.
func (s *MessageStore) MarkChatUnread(chatID string) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	result, err := s.db.Exec(`
		UPDATE chats SET unread = 1, updated_at = ?
		WHERE ifnull(unread, 0) = 0 AND (id = ?
		   OR id IN (SELECT lid FROM lid_mapping WHERE pn_jid = ?)
		   OR id IN (SELECT pn_jid FROM lid_mapping WHERE lid = ?))
	`, time.Now().Unix(), chatID, chatID, chatID)
	if err != nil {
		return false, err
	}
	n, _ := result.RowsAffected()
	return n > 0, nil
}

func (s *MessageStore) UpdateChatAvatar(chatID, avatarURL string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	_, err := s.db.Exec(`
                UPDATE chats SET avatar = ?, updated_at = ? WHERE id = ?
        `, avatarURL, time.Now().Unix(), chatID)

	return err
}

func (s *MessageStore) UpdateChatName(chatID, name string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	_, err := s.db.Exec(`
                UPDATE chats SET name = ?, updated_at = ? WHERE id = ?
        `, name, time.Now().Unix(), chatID)

	return err
}

func (s *MessageStore) SaveFavoriteSticker(id, mediaURL string, isAnimated bool) error {
	audioURL := s.lookupStickerAudioURL(id, mediaURL)
	return s.saveSticker(id, mediaURL, isAnimated, "custom", audioURL)
}

func (s *MessageStore) lookupStickerAudioURL(msgID, mediaURL string) string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var extraRaw string
	if msgID != "" {
		_ = s.db.QueryRow(`SELECT COALESCE(extra_meta, '') FROM messages WHERE id = ? LIMIT 1`, msgID).Scan(&extraRaw)
	}
	if extraRaw == "" && mediaURL != "" {
		_ = s.db.QueryRow(`SELECT COALESCE(extra_meta, '') FROM messages WHERE media_url = ? AND msg_type = 'sticker' ORDER BY timestamp DESC LIMIT 1`, mediaURL).Scan(&extraRaw)
	}
	if extraRaw == "" {
		return ""
	}
	var extra MessageExtra
	if json.Unmarshal([]byte(extraRaw), &extra) == nil {
		return extra.StickerAudioURL
	}
	return ""
}

func (s *MessageStore) SaveFavoriteStickerWithAudio(id, mediaURL string, isAnimated bool, audioURL string) error {
	return s.saveSticker(id, mediaURL, isAnimated, "custom", audioURL)
}

// SaveStarredSticker stores a sticker the user starred in WhatsApp itself.
func (s *MessageStore) SaveStarredSticker(id, mediaURL string, isAnimated bool) error {
	return s.saveSticker(id, mediaURL, isAnimated, "wa", "")
}

func (s *MessageStore) saveSticker(id, mediaURL string, isAnimated bool, source string, audioURL string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	animated := 0
	if isAnimated {
		animated = 1
	}
	_, err := s.db.Exec(`
                INSERT OR REPLACE INTO favorite_stickers (id, media_url, is_animated, source, audio_url)
                VALUES (?, ?, ?, ?, ?)
        `, id, mediaURL, animated, source, audioURL)
	return err
}

func (s *MessageStore) GetFavoriteStickers() ([]map[string]interface{}, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	rows, err := s.db.Query("SELECT id, media_url, is_animated, COALESCE(source, 'custom'), COALESCE(audio_url, '') FROM favorite_stickers ORDER BY created_at DESC")
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var stickers []map[string]interface{}
	for rows.Next() {
		var id, url, source, audioURL string
		var isAnim int
		if err := rows.Scan(&id, &url, &isAnim, &source, &audioURL); err != nil {
			return nil, err
		}
		entry := map[string]interface{}{
			"id":         id,
			"mediaUrl":   url,
			"isAnimated": isAnim == 1,
			"source":     source,
		}
		if audioURL != "" {
			entry["audioUrl"] = audioURL
		}
		stickers = append(stickers, entry)
	}
	return stickers, nil
}

// GetRecentStickers returns the stickers the user sent most recently, newest
// first, one entry per sticker file.
func (s *MessageStore) GetRecentStickers(limit int) ([]map[string]interface{}, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	rows, err := s.db.Query(`
		SELECT media_url, COALESCE(extra_meta, '') FROM messages
		WHERE msg_type = 'sticker' AND sender_id = 'me' AND COALESCE(media_url, '') != '' AND deleted_at IS NULL
		GROUP BY media_url
		ORDER BY MAX(timestamp) DESC
		LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var stickers []map[string]interface{}
	for rows.Next() {
		var url, extraRaw string
		if err := rows.Scan(&url, &extraRaw); err != nil {
			return nil, err
		}
		entry := map[string]interface{}{
			"id":         url,
			"mediaUrl":   url,
			"isAnimated": false,
			"source":     "recent",
		}
		if extraRaw != "" {
			var extra MessageExtra
			if json.Unmarshal([]byte(extraRaw), &extra) == nil && extra.StickerAudioURL != "" {
				entry["audioUrl"] = extra.StickerAudioURL
			}
		}
		stickers = append(stickers, entry)
	}
	return stickers, nil
}

func (s *MessageStore) DeleteFavoriteSticker(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	_, err := s.db.Exec("DELETE FROM favorite_stickers WHERE id = ?", id)
	return err
}

func (s *MessageStore) UpdateMessageStatus(msgID, status string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	_, err := s.db.Exec(`
                UPDATE messages SET status = ? WHERE id = ?
        `, status, msgID)

	return err
}

func (s *MessageStore) UpdateMessageContent(msgID, content string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	_, err := s.db.Exec(`
                UPDATE messages SET content = ? WHERE id = ?
        `, content, msgID)

	return err
}

// ApplyEdit makes newContent the message's content and keeps what it replaced
// in extra.Edits, so the edit history can be shown. It returns the message's
// extra afterwards, or an error when the message is unknown. Repeating an edit
// that is already the current content changes nothing.
func (s *MessageStore) ApplyEdit(msgID, newContent string, editedAt int64) (*MessageExtra, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	var content string
	var timestamp int64
	var extraJSON sql.NullString
	if err := s.db.QueryRow(`SELECT content, timestamp, extra_meta FROM messages WHERE id = ?`, msgID).
		Scan(&content, &timestamp, &extraJSON); err != nil {
		return nil, err
	}
	var extra MessageExtra
	if extraJSON.Valid && extraJSON.String != "" {
		_ = json.Unmarshal([]byte(extraJSON.String), &extra)
	}
	if content == newContent {
		return &extra, nil
	}

	versionAt := timestamp
	if extra.EditedAt > 0 {
		versionAt = extra.EditedAt
	}
	extra.Edits = append(extra.Edits, MessageEdit{Content: content, Timestamp: versionAt})
	if editedAt <= 0 {
		editedAt = time.Now().UnixMilli()
	}
	extra.EditedAt = editedAt

	encoded, err := json.Marshal(&extra)
	if err != nil {
		return nil, err
	}
	if _, err := s.db.Exec(`UPDATE messages SET content = ?, extra_meta = ? WHERE id = ?`, newContent, string(encoded), msgID); err != nil {
		return nil, err
	}
	return &extra, nil
}

// SyncChatPreview puts an edited message's text into its chat's preview line
// when it is the chat's newest message (an older message's edit leaves the
// preview alone). It returns the chat id and whether the preview changed.
func (s *MessageStore) SyncChatPreview(msgID, content string) (string, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()

	var chatID string
	var timestamp int64
	if err := s.db.QueryRow(`SELECT chat_id, timestamp FROM messages WHERE id = ?`, msgID).Scan(&chatID, &timestamp); err != nil {
		return "", false
	}
	res, err := s.db.Exec(`UPDATE chats SET last_msg = ?, updated_at = ?
		WHERE last_time = ? AND (id = ? OR id IN (SELECT lid FROM lid_mapping WHERE pn_jid = ?)
		OR id IN (SELECT pn_jid FROM lid_mapping WHERE lid = ?))`,
		content, time.Now().Unix(), timestamp, chatID, chatID, chatID)
	if err != nil {
		return chatID, false
	}
	n, _ := res.RowsAffected()
	return chatID, n > 0
}

// MarkMessageRevoked records that the sender deleted a message for everyone.
// The message itself is kept, content and media included. It reports whether
// the message is stored here; a repeat (our own echo) keeps the first time.
func (s *MessageStore) MarkMessageRevoked(msgID string, atMs int64) (bool, error) {
	if atMs <= 0 {
		atMs = time.Now().UnixMilli()
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	var stored bool
	if err := s.db.QueryRow(`SELECT EXISTS(SELECT 1 FROM messages WHERE id = ?)`, msgID).Scan(&stored); err != nil || !stored {
		return false, err
	}
	_, err := s.db.Exec(`INSERT OR IGNORE INTO message_revocations (message_id, revoked_at) VALUES (?, ?)`, msgID, atMs)
	return true, err
}

// ApplyReaction returns the new reaction list after sender sets (or removes,
// when emoji is empty) their reaction.
func ApplyReaction(existing []ReactionEntry, sender, emoji string) []ReactionEntry {
	out := make([]ReactionEntry, 0, len(existing)+1)
	for _, r := range existing {
		kept := make([]string, 0, len(r.Senders))
		for _, s := range r.Senders {
			if s != sender {
				kept = append(kept, s)
			}
		}
		if r.Emoji == emoji {
			if emoji != "" {
				kept = append(kept, sender)
			}
		}
		if len(kept) > 0 {
			out = append(out, ReactionEntry{Emoji: r.Emoji, Senders: kept})
		}
	}
	if emoji != "" {
		for i := range out {
			if out[i].Emoji == emoji {
				return out
			}
		}
		out = append(out, ReactionEntry{Emoji: emoji, Senders: []string{sender}})
	}
	return out
}

// GetMessageByID fetches a single message row (with reactions/extra decoded).
func (s *MessageStore) GetMessageByID(msgID string) (*Message, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	msg, err := scanMessageRow(s.db.QueryRow(`
		SELECT `+messageColumns+`
		FROM messages WHERE id = ?
	`, msgID))
	if err != nil {
		return nil, err
	}
	return &msg, nil
}

// UpdateMessageReactions replaces the stored reaction list of a message.
func (s *MessageStore) UpdateMessageReactions(msgID string, reactions []ReactionEntry) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	var reactionsJSON any
	if reactions != nil {
		b, err := json.Marshal(reactions)
		if err != nil {
			return err
		}
		reactionsJSON = string(b)
	}
	_, err := s.db.Exec(`UPDATE messages SET reactions = ? WHERE id = ?`, reactionsJSON, msgID)
	return err
}

// UpdateMessageExtra replaces the stored extra metadata of a message.
func (s *MessageStore) UpdateMessageExtra(msgID string, extra *MessageExtra) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	var extraJSON any
	if extra != nil {
		b, err := json.Marshal(extra)
		if err != nil {
			return err
		}
		extraJSON = string(b)
	}
	_, err := s.db.Exec(`UPDATE messages SET extra_meta = ? WHERE id = ?`, extraJSON, msgID)
	return err
}

// IncomingRef pairs a received message's ID with its sender.
type IncomingRef struct {
	ID     string
	Sender string
}

// GetRecentIncoming returns the most recent incoming (not own) messages of a
// chat, newest first, for read-receipt purposes.
func (s *MessageStore) GetRecentIncoming(chatID string, limit int) ([]IncomingRef, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	if limit <= 0 {
		limit = 100
	}
	rows, err := s.db.Query(`
		WITH linked_chats AS (
			SELECT ? as id
			UNION
			SELECT lid FROM lid_mapping WHERE pn_jid = ?
			UNION
			SELECT pn_jid FROM lid_mapping WHERE lid = ?
		)
		SELECT id, sender_id FROM messages
		WHERE chat_id IN (SELECT id FROM linked_chats WHERE id IS NOT NULL)
		AND deleted_at IS NULL
		AND sender_id != 'me'
		AND sender_id != ''
		ORDER BY timestamp DESC LIMIT ?
	`, chatID, chatID, chatID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]IncomingRef, 0, limit)
	for rows.Next() {
		var ref IncomingRef
		if err := rows.Scan(&ref.ID, &ref.Sender); err != nil {
			continue
		}
		out = append(out, ref)
	}
	return out, rows.Err()
}

// GetMessageRawProto returns the serialized waE2E.Message of a message (used
// for forwarding). Live-received messages keep it in fwd_proto; messages
// imported from history sync only have a WebMessageInfo blob in raw_message,
// so the inner message is extracted from that as a fallback.
func (s *MessageStore) GetMessageRawProto(msgID string) ([]byte, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	var fwd []byte
	err := s.db.QueryRow(`SELECT fwd_proto FROM messages WHERE id = ?`, msgID).Scan(&fwd)
	if err == nil && len(fwd) > 0 {
		return fwd, nil
	}
	if err != nil && err != sql.ErrNoRows {
		return nil, err
	}

	var web []byte
	err = s.db.QueryRow(`SELECT raw_message FROM messages WHERE id = ?`, msgID).Scan(&web)
	if err != nil {
		return nil, err
	}
	var webMsg waWeb.WebMessageInfo
	if proto.Unmarshal(web, &webMsg) != nil || webMsg.GetMessage() == nil {
		return nil, fmt.Errorf("no raw proto available for message %s", msgID)
	}
	return proto.Marshal(webMsg.GetMessage())
}

// GetMessageSender returns the stored sender_id for a message without
// loading the full row.
func (s *MessageStore) GetMessageSender(msgID string) (string, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	var sender string
	err := s.db.QueryRow(`SELECT sender_id FROM messages WHERE id = ?`, msgID).Scan(&sender)
	return sender, err
}

// ReceiptKind is the stage of a per-participant group receipt.
type ReceiptKind int

const (
	ReceiptDelivered ReceiptKind = iota
	ReceiptRead
)

// SaveReceipt stores a delivery or read receipt for an outgoing message, one
// row per recipient (a group member, or the contact in a private chat). The
// chat is the one the message is stored under. WhatsApp may replay receipts,
// so the first timestamp per recipient and stage is retained; a read also
// counts as a delivery.
func (s *MessageStore) SaveReceipt(msgID, participantJID string, kind ReceiptKind, at int64) (bool, error) {
	participantJID = strings.TrimSpace(participantJID)
	if participantJID == "" {
		return false, nil
	}
	if at <= 0 {
		at = time.Now().UnixMilli()
	}
	deliveredAt, readAt := at, int64(0)
	if kind == ReceiptRead {
		readAt = at
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	var chatID string
	err := s.db.QueryRow(`SELECT chat_id FROM messages WHERE id = ? AND sender_id = 'me' LIMIT 1`, msgID).Scan(&chatID)
	if err == sql.ErrNoRows {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	_, err = s.db.Exec(`INSERT INTO message_read_receipts
		(message_id, chat_id, participant_jid, delivered_at, read_at) VALUES (?, ?, ?, ?, ?)
		ON CONFLICT(message_id, participant_jid) DO UPDATE SET
			delivered_at = CASE WHEN delivered_at = 0 THEN excluded.delivered_at ELSE delivered_at END,
			read_at = CASE WHEN read_at = 0 THEN excluded.read_at ELSE read_at END`,
		msgID, chatID, participantJID, deliveredAt, readAt)
	return err == nil, err
}

// TickFor is the tick a message deserves given how many of its `total`
// recipients have it: sent until everyone has it, delivered until everyone has
// read it. A private chat is the case total = 1.
func TickFor(delivered, read, total int) string {
	switch {
	case total > 0 && read >= total:
		return "read"
	case total > 0 && delivered >= total:
		return "delivered"
	}
	return "sent"
}

// RecordReceipt is the one place a delivery or read receipt changes anything:
// it stores the receipt, derives the message's tick from every receipt stored
// so far and moves the stored status forward to it. Because the tick comes
// from the receipts, the order they arrive in does not matter. total is the
// number of recipients (1 in a private chat, 0 when unknown). Receipts for
// messages that are not ours are ignored.
func (s *MessageStore) RecordReceipt(msgID, participantJID string, kind ReceiptKind, at int64, exclude map[string]bool, total int) (status string, changed bool, err error) {
	participantJID = strings.TrimSpace(participantJID)
	if participantJID == "" {
		return "", false, nil
	}
	if at <= 0 {
		at = time.Now().UnixMilli()
	}
	deliveredAt, readAt := at, int64(0)
	if kind == ReceiptRead {
		readAt = at
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	var chatID, current string
	err = s.db.QueryRow(`SELECT chat_id, ifnull(status, '') FROM messages WHERE id = ? AND sender_id = 'me' LIMIT 1`, msgID).Scan(&chatID, &current)
	if err == sql.ErrNoRows {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	if _, err = s.db.Exec(`INSERT INTO message_read_receipts
		(message_id, chat_id, participant_jid, delivered_at, read_at) VALUES (?, ?, ?, ?, ?)
		ON CONFLICT(message_id, participant_jid) DO UPDATE SET
			delivered_at = CASE WHEN delivered_at = 0 THEN excluded.delivered_at ELSE delivered_at END,
			read_at = CASE WHEN read_at = 0 THEN excluded.read_at ELSE read_at END`,
		msgID, chatID, participantJID, deliveredAt, readAt); err != nil {
		return "", false, err
	}

	rows, err := s.db.Query(`SELECT participant_jid, delivered_at, read_at FROM message_read_receipts WHERE message_id = ?`, msgID)
	if err != nil {
		return "", false, err
	}
	delivered, read := 0, 0
	for rows.Next() {
		var jid string
		var d, r int64
		if err := rows.Scan(&jid, &d, &r); err != nil {
			rows.Close()
			return "", false, err
		}
		if exclude[jidUser(jid)] {
			continue
		}
		if d > 0 || r > 0 {
			delivered++
		}
		if r > 0 {
			read++
		}
	}
	rows.Close()

	status = TickFor(delivered, read, total)
	if tickRank(current) >= tickRank(status) {
		return current, false, nil
	}
	if _, err = s.db.Exec(`UPDATE messages SET status = ? WHERE id = ?`, status, msgID); err != nil {
		return "", false, err
	}
	return status, true, nil
}

func tickRank(v string) int {
	switch v {
	case "read":
		return 3
	case "delivered":
		return 2
	case "sent":
		return 1
	}
	return 0
}

// GroupMessagesWithReceipts lists outgoing group messages that already carry
// receipts, with the status they are stored under.
func (s *MessageStore) GroupMessagesWithReceipts() ([]MessageStatusRow, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	rows, err := s.db.Query(`SELECT m.id, m.chat_id, ifnull(m.status, '')
		FROM (SELECT DISTINCT message_id FROM message_read_receipts) r
		JOIN messages m ON m.id = r.message_id
		JOIN chats c ON c.id = m.chat_id
		WHERE m.sender_id = 'me' AND c.is_group = 1`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []MessageStatusRow
	for rows.Next() {
		var r MessageStatusRow
		if err := rows.Scan(&r.ID, &r.ChatID, &r.Status); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// RepairPrivateReadStatuses raises outgoing private-chat messages that have a
// stored read receipt but a lower tick (a late "delivered" receipt used to
// overwrite "read"). It returns the ids it changed.
func (s *MessageStore) RepairPrivateReadStatuses() ([]string, error) {
	s.mu.RLock()
	rows, err := s.db.Query(`SELECT m.id
		FROM (SELECT DISTINCT message_id FROM message_read_receipts WHERE read_at > 0) r
		JOIN messages m ON m.id = r.message_id
		LEFT JOIN chats c ON c.id = m.chat_id
		WHERE m.sender_id = 'me' AND ifnull(c.is_group, 0) = 0
		  AND ifnull(m.status, '') IN ('', 'sent', 'delivered')`)
	if err != nil {
		s.mu.RUnlock()
		return nil, err
	}
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			s.mu.RUnlock()
			return nil, err
		}
		ids = append(ids, id)
	}
	rows.Close()
	err = rows.Err()
	s.mu.RUnlock()
	if err != nil {
		return nil, err
	}
	if len(ids) == 0 {
		return nil, nil
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	for _, id := range ids {
		if _, err := s.db.Exec(`UPDATE messages SET status = 'read' WHERE id = ?`, id); err != nil {
			return nil, err
		}
	}
	return ids, nil
}

// MessageStatusRow is a stored message id with its chat and tick status.
type MessageStatusRow struct {
	ID     string
	ChatID string
	Status string
}

// CountReceipts returns how many distinct participants have had the message
// delivered (a read counts too) and how many have read it.
func (s *MessageStore) CountReceipts(chatID, msgID string, excludeUsers map[string]bool) (delivered, read int, err error) {
	rows, err := s.GetMessageReceipts(chatID, msgID)
	if err != nil {
		return 0, 0, err
	}
	for _, r := range rows {
		if excludeUsers[jidUser(r.JID)] {
			continue
		}
		if r.DeliveredAt > 0 || r.ReadAt > 0 {
			delivered++
		}
		if r.ReadAt > 0 {
			read++
		}
	}
	return delivered, read, nil
}

func jidUser(jid string) string {
	if i := strings.IndexByte(jid, '@'); i >= 0 {
		jid = jid[:i]
	}
	if i := strings.IndexByte(jid, ':'); i >= 0 {
		jid = jid[:i]
	}
	return jid
}

// UpgradeMessageStatus moves an outgoing message forward (sent -> delivered ->
// read) and reports whether it changed. It never moves a status backwards, so
// a late delivery receipt cannot undo a read one.
func (s *MessageStore) UpgradeMessageStatus(msgID, status string) (bool, error) {
	rank := func(v string) int {
		switch v {
		case "read":
			return 3
		case "delivered":
			return 2
		case "sent":
			return 1
		}
		return 0
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	var current string
	if err := s.db.QueryRow(`SELECT ifnull(status, '') FROM messages WHERE id = ?`, msgID).Scan(&current); err != nil {
		return false, err
	}
	if rank(current) >= rank(status) {
		return false, nil
	}
	_, err := s.db.Exec(`UPDATE messages SET status = ? WHERE id = ?`, status, msgID)
	return err == nil, err
}

// GetMessageReceipts returns only receipts WhatsApp actually reported for an
// outgoing message.
func (s *MessageStore) GetMessageReceipts(chatID, msgID string) ([]MessageReceipt, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	rows, err := s.db.Query(`SELECT r.message_id, r.chat_id, r.participant_jid,
			CASE WHEN r.delivered_at > 0 THEN r.delivered_at ELSE r.read_at END, r.read_at
		FROM message_read_receipts r
		JOIN messages m ON m.id = r.message_id AND m.chat_id = r.chat_id
		WHERE r.chat_id = ? AND r.message_id = ? AND m.sender_id = 'me'
		ORDER BY r.read_at ASC, r.delivered_at ASC`, chatID, msgID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	receipts := make([]MessageReceipt, 0)
	for rows.Next() {
		var receipt MessageReceipt
		if err := rows.Scan(&receipt.MessageID, &receipt.ChatID, &receipt.JID, &receipt.DeliveredAt, &receipt.ReadAt); err != nil {
			return nil, err
		}
		receipts = append(receipts, receipt)
	}
	return receipts, rows.Err()
}

func (s *MessageStore) Close() error {
	return s.db.Close()
}

func (s *MessageStore) GetContactName(jid string) (string, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	var name string
	err := s.db.QueryRow(`SELECT name FROM contacts
		WHERE (jid = ? OR jid IN (SELECT lid FROM lid_mapping WHERE pn_jid = ?)
		OR jid IN (SELECT pn_jid FROM lid_mapping WHERE lid = ?))
		AND trim(COALESCE(name, '')) <> '' AND name <> jid
		ORDER BY CASE WHEN jid = ? THEN 0 ELSE 1 END LIMIT 1`, jid, jid, jid, jid).Scan(&name)
	if err == nil && name != "" {
		return name, nil
	}
	// History-synced messages preserve WhatsApp push names even when the
	// corresponding contact was not added to the local contacts table.
	err = s.db.QueryRow(`
		SELECT sender_name FROM messages
		WHERE (sender_id = ?
		   OR sender_id = COALESCE((SELECT lid FROM lid_mapping WHERE pn_jid = ?), '')
		   OR sender_id = COALESCE((SELECT pn_jid FROM lid_mapping WHERE lid = ?), ''))
		  AND trim(ifnull(sender_name, '')) <> ''
		ORDER BY timestamp DESC LIMIT 1
	`, jid, jid, jid).Scan(&name)
	return name, err
}

func (s *MessageStore) GetChatMedia(chatID string, limit int, before int64) ([]Message, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	var query string
	var args []interface{}

	baseQuery := `
		WITH linked_chats AS (
			SELECT ? as id
			UNION
			SELECT lid FROM lid_mapping WHERE pn_jid = ?
			UNION
			SELECT pn_jid FROM lid_mapping WHERE lid = ?
		)
		SELECT ` + messageColumns + `
		FROM messages
		WHERE chat_id IN (SELECT id FROM linked_chats WHERE id IS NOT NULL)
		AND deleted_at IS NULL
		AND msg_type IN ('image', 'video', 'gif')
		AND media_url IS NOT NULL
		AND media_url != ''`

	if before > 0 {
		query = baseQuery + ` AND timestamp < ? ORDER BY timestamp DESC, rowid DESC LIMIT ?`
		args = []interface{}{chatID, chatID, chatID, before, limit}
	} else {
		query = baseQuery + ` ORDER BY timestamp DESC, rowid DESC LIMIT ?`
		args = []interface{}{chatID, chatID, chatID, limit}
	}

	rows, err := s.db.Query(query, args...)
	if err != nil {
		return nil, err
	}
	return scanMessages(rows)
}

func (s *MessageStore) GetChatDocs(chatID string, limit int, before int64) ([]Message, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	var query string
	var args []interface{}

	baseQuery := `
		WITH linked_chats AS (
			SELECT ? as id
			UNION
			SELECT lid FROM lid_mapping WHERE pn_jid = ?
			UNION
			SELECT pn_jid FROM lid_mapping WHERE lid = ?
		)
		SELECT ` + messageColumns + `
		FROM messages
		WHERE chat_id IN (SELECT id FROM linked_chats WHERE id IS NOT NULL)
		AND deleted_at IS NULL
		AND msg_type = 'document'
		AND media_url IS NOT NULL
		AND media_url != ''`

	if before > 0 {
		query = baseQuery + ` AND timestamp < ? ORDER BY timestamp DESC, rowid DESC LIMIT ?`
		args = []interface{}{chatID, chatID, chatID, before, limit}
	} else {
		query = baseQuery + ` ORDER BY timestamp DESC, rowid DESC LIMIT ?`
		args = []interface{}{chatID, chatID, chatID, limit}
	}

	rows, err := s.db.Query(query, args...)
	if err != nil {
		return nil, err
	}
	return scanMessages(rows)
}

func (s *MessageStore) GetChatLinks(chatID string, limit int, before int64) ([]Message, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	var query string
	var args []interface{}

	baseQuery := `
		WITH linked_chats AS (
			SELECT ? as id
			UNION
			SELECT lid FROM lid_mapping WHERE pn_jid = ?
			UNION
			SELECT pn_jid FROM lid_mapping WHERE lid = ?
		)
		SELECT ` + messageColumns + `
		FROM messages
		WHERE chat_id IN (SELECT id FROM linked_chats WHERE id IS NOT NULL)
		AND deleted_at IS NULL
		AND msg_type = 'text'
		AND content LIKE '%http%://%'
	`
	if before > 0 {
		query = baseQuery + ` AND timestamp < ? ORDER BY timestamp DESC, rowid DESC LIMIT ?`
		args = []interface{}{chatID, chatID, chatID, before, limit}
	} else {
		query = baseQuery + ` ORDER BY timestamp DESC, rowid DESC LIMIT ?`
		args = []interface{}{chatID, chatID, chatID, limit}
	}

	rows, err := s.db.Query(query, args...)
	if err != nil {
		return nil, err
	}
	return scanMessages(rows)
}

// LastMessage returns the newest message of a chat that is not deleted, the one
// the chat list previews. It returns sql.ErrNoRows for an empty chat.
func (s *MessageStore) LastMessage(chatID string) (*Message, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	msg, err := scanMessageRow(s.db.QueryRow(`
		SELECT `+messageColumns+`
		FROM messages WHERE chat_id = ? AND deleted_at IS NULL
		ORDER BY timestamp DESC, rowid DESC LIMIT 1
	`, chatID))
	if err != nil {
		return nil, err
	}
	return &msg, nil
}

// MediaTypes are the message types that carry a downloadable file.
var MediaTypes = []string{"image", "video", "gif", "sticker", "document", "audio", "ptt"}

// LiveMediaRow is a received media message without a file and without the
// descriptor needed to fetch it, but with its original proto.
type LiveMediaRow struct {
	ID, ChatID, SenderID string
	Timestamp            int64
	Proto                []byte
}

// LiveMediaWithoutSource lists media messages whose file was never stored and
// that have no download descriptor yet, but kept their original proto.
func (s *MessageStore) LiveMediaWithoutSource() ([]LiveMediaRow, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	rows, err := s.db.Query(`SELECT id, chat_id, sender_id, timestamp, fwd_proto FROM messages
		WHERE msg_type IN ('image','video','gif','sticker','document','audio','ptt')
		AND ifnull(media_url, '') = '' AND raw_message IS NULL AND fwd_proto IS NOT NULL
		AND deleted_at IS NULL`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []LiveMediaRow
	for rows.Next() {
		var r LiveMediaRow
		if err := rows.Scan(&r.ID, &r.ChatID, &r.SenderID, &r.Timestamp, &r.Proto); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// SetMediaSource gives a message without a file its download descriptor and
// the URL that fetches the file on demand.
func (s *MessageStore) SetMediaSource(messageID string, raw []byte, mediaURL string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, err := s.db.Exec(`UPDATE messages SET raw_message = ?, media_url = ?
		WHERE id = ? AND ifnull(media_url, '') = ''`, raw, mediaURL, messageID)
	return err
}

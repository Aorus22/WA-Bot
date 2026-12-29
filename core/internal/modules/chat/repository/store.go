package repository

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"

	_ "github.com/mattn/go-sqlite3"
	waWeb "go.mau.fi/whatsmeow/proto/waWeb"
	"google.golang.org/protobuf/proto"

	"wa-bot/internal/modules/chat/migration"
	"wa-bot/internal/modules/chat/model"
	"wa-bot/internal/platform/database"
	"wa-bot/internal/platform/msgstore"
)

type (
	ReactionEntry          = model.ReactionEntry
	PollOption             = model.PollOption
	PollMeta               = model.PollMeta
	LocationMeta           = model.LocationMeta
	ContactEntry           = model.ContactEntry
	ContactMeta            = model.ContactMeta
	ViewOnceMeta           = model.ViewOnceMeta
	LinkPreviewMeta        = model.LinkPreviewMeta
	AlbumItemMeta          = model.AlbumItemMeta
	AlbumMeta              = model.AlbumMeta
	InteractiveRowMeta     = model.InteractiveRowMeta
	InteractiveSectionMeta = model.InteractiveSectionMeta
	InteractiveButtonMeta  = model.InteractiveButtonMeta
	InteractiveCardMeta    = model.InteractiveCardMeta
	InteractiveMeta        = model.InteractiveMeta
	MessageEdit            = model.MessageEdit
	MessageExtra           = model.MessageExtra
	DisappearingMeta       = model.DisappearingMeta
	StatusReplyMeta        = model.StatusReplyMeta
	MessageReceipt         = model.MessageReceipt
	Message                = model.Message
	Chat                   = model.Chat
	Contact                = model.Contact
	IncomingRef            = model.IncomingRef
	ReceiptKind            = model.ReceiptKind
	MessageStatusRow       = model.MessageStatusRow
	LiveMediaRow           = model.LiveMediaRow
)

const (
	ReceiptDelivered = model.ReceiptDelivered
	ReceiptRead      = model.ReceiptRead
)

var MediaTypes = model.MediaTypes

const historyMediaPlaceholder = "/chats/%/messages/%/media"

func boolInt(b bool) int { return database.BoolInt(b) }

// MessageStore provides chat, message, contact, receipt, sticker, mention and
// flag persistence backed by the hot-swappable per-account SQLite database.
type MessageStore struct {
	ms *msgstore.Store
	db *database.SwapDB
}

// NewMessageStore opens a per-account message database and runs core migrations.
func NewMessageStore(dbPath string) (*MessageStore, error) {
	ms, err := msgstore.Open(dbPath, migration.Up)
	if err != nil {
		return nil, err
	}
	s := &MessageStore{
		ms: ms,
		db: ms.DB(),
	}
	ms.Lock()
	s.backfillStickerAudioMeta()
	ms.Unlock()
	return s, nil
}

// NewMessageStoreFromDB attaches a MessageStore to an existing shared msgstore.Store.
func NewMessageStoreFromDB(ms *msgstore.Store) (*MessageStore, error) {
	if err := ms.OnInit(migration.Up); err != nil {
		return nil, err
	}
	s := &MessageStore{
		ms: ms,
		db: ms.DB(),
	}
	ms.Lock()
	s.backfillStickerAudioMeta()
	ms.Unlock()
	return s, nil
}

// SharedDB exposes the underlying hot-swappable msgstore.Store for sibling modules.
func (s *MessageStore) SharedDB() *msgstore.Store {
	return s.ms
}

// Switch points the store at another account database file.
func (s *MessageStore) Switch(dbPath string) error {
	if dir := filepath.Dir(dbPath); dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return fmt.Errorf("failed to create database directory: %w", err)
		}
	}
	if err := s.ms.Switch(dbPath); err != nil {
		return err
	}
	s.ms.Lock()
	s.backfillStickerAudioMeta()
	s.ms.Unlock()
	return nil
}

// DatabaseSize returns the allocated size of the active SQLite database in bytes.
func (s *MessageStore) DatabaseSize() (int64, error) {
	return s.ms.DatabaseSize()
}

// Close closes the active database handle.
func (s *MessageStore) Close() error {
	return s.ms.Close()
}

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
		if json.Unmarshal([]byte(extraJSON), &extra) == nil && (extra.Poll != nil || extra.Location != nil || extra.Contact != nil || extra.ViewOnce != nil || extra.GIF || extra.LinkPreview != nil || len(extra.Mentions) > 0 || len(extra.Edits) > 0 || extra.Disappearing != nil || extra.StatusReply != nil || extra.Thumbnail != "" || extra.StickerAudioURL != "" || extra.Album != nil || extra.Interactive != nil || extra.AI != nil) {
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

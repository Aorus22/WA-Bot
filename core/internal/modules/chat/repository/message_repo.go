package repository

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	waWeb "go.mau.fi/whatsmeow/proto/waWeb"
	"google.golang.org/protobuf/proto"
)

func (s *MessageStore) SaveMessage(msg *Message) error {
	s.ms.Lock()
	defer s.ms.Unlock()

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
                VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, COALESCE(?, (SELECT fwd_proto FROM messages WHERE id = ?)), COALESCE(?, (SELECT raw_message FROM messages WHERE id = ?)))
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
	}(), reactionsJSON, extraJSON, msg.RawProto, msg.ID, msg.RawWeb, msg.ID)
	if err != nil {
		return err
	}

	return tx.Commit()
}

// HasMessage reports whether a message ID has already been persisted. WhatsApp
// may echo a message sent from another linked device after the send request has
// already been logged locally.
func (s *MessageStore) HasMessage(messageID string) bool {
	s.ms.RLock()
	defer s.ms.RUnlock()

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
	s.ms.RLock()
	defer s.ms.RUnlock()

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
	s.ms.RLock()
	defer s.ms.RUnlock()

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
	s.ms.RLock()
	defer s.ms.RUnlock()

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

func (s *MessageStore) MarkMessageDeleted(msgID string, tsMs int64) (chatID, lastMsg string, err error) {
	s.ms.Lock()
	defer s.ms.Unlock()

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

func (s *MessageStore) UpdateMessageStatus(msgID, status string) error {
	s.ms.Lock()
	defer s.ms.Unlock()

	_, err := s.db.Exec(`
                UPDATE messages SET status = ? WHERE id = ?
        `, status, msgID)

	return err
}

func (s *MessageStore) UpdateMessageContent(msgID, content string) error {
	s.ms.Lock()
	defer s.ms.Unlock()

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
	s.ms.Lock()
	defer s.ms.Unlock()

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
	s.ms.Lock()
	defer s.ms.Unlock()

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
	s.ms.Lock()
	defer s.ms.Unlock()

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
	s.ms.RLock()
	defer s.ms.RUnlock()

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
	s.ms.Lock()
	defer s.ms.Unlock()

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
	s.ms.Lock()
	defer s.ms.Unlock()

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

// GetRecentIncoming returns the most recent incoming (not own) messages of a
// chat, newest first, for read-receipt purposes.
func (s *MessageStore) GetRecentIncoming(chatID string, limit int) ([]IncomingRef, error) {
	s.ms.RLock()
	defer s.ms.RUnlock()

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
	s.ms.RLock()
	defer s.ms.RUnlock()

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

// UpdateMessageRawProto stores the serialized waE2E.Message for a message so
// outgoing messages can be forwarded later without reconstructing from text.
func (s *MessageStore) UpdateMessageRawProto(msgID string, raw []byte) error {
	if msgID == "" || len(raw) == 0 {
		return nil
	}
	s.ms.Lock()
	defer s.ms.Unlock()

	_, err := s.db.Exec(`UPDATE messages SET fwd_proto = ? WHERE id = ?`, raw, msgID)
	return err
}

// GetMessageSender returns the stored sender_id for a message without
// loading the full row.
func (s *MessageStore) GetMessageSender(msgID string) (string, error) {
	s.ms.RLock()
	defer s.ms.RUnlock()

	var sender string
	err := s.db.QueryRow(`SELECT sender_id FROM messages WHERE id = ?`, msgID).Scan(&sender)
	return sender, err
}

// LastMessage returns the newest message of a chat that is not deleted, the one
// the chat list previews. It returns sql.ErrNoRows for an empty chat.
func (s *MessageStore) LastMessage(chatID string) (*Message, error) {
	s.ms.RLock()
	defer s.ms.RUnlock()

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

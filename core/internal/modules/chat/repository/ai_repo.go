package repository

import (
	"database/sql"
	"encoding/json"
	"strings"
	"time"

	waTypes "go.mau.fi/whatsmeow/types"

	"wa-bot/internal/modules/chat/model"
)

type AIResponseMeta = model.AIResponseMeta
type AIBlock = model.AIBlock
type AITableRow = model.AITableRow
type AIImage = model.AIImage
type AISource = model.AISource

// HistoryImportAlbumChild links a MEDIA_ALBUM child item to its parent album message.
type HistoryImportAlbumChild struct {
	ParentID   string
	Item       AlbumItemMeta
	From       string
	To         string
	Status     string
	Timestamp  int64
	SenderName string
}

// HasRepairRun reports whether a named one-time repair has completed on the active DB.
func (s *MessageStore) HasRepairRun(name string) bool {
	s.ms.RLock()
	defer s.ms.RUnlock()
	var found int
	_ = s.db.QueryRow(`SELECT 1 FROM db_repairs WHERE name = ?`, name).Scan(&found)
	return found == 1
}

// MarkRepairRun records completion of a named one-time repair on the active DB.
func (s *MessageStore) MarkRepairRun(name string) error {
	s.ms.Lock()
	defer s.ms.Unlock()
	_, err := s.db.Exec(`INSERT OR REPLACE INTO db_repairs (name, ran_at) VALUES (?, ?)`, name, time.Now().UnixMilli())
	return err
}

// mergeLocalAIImages carries already-downloaded local /media/... URLs from prev
// into next so streaming updates do not lose or re-download finished images.
func mergeLocalAIImages(prev, next *AIResponseMeta) {
	if prev == nil || next == nil {
		return
	}
	byHash := map[string]AIImage{}
	for _, b := range prev.Blocks {
		if b.Type != "images" {
			continue
		}
		for _, img := range b.Images {
			if img.ContentHash != "" && strings.HasPrefix(img.URL, "/media/") {
				byHash[img.ContentHash] = img
			}
		}
	}
	for bi := range next.Blocks {
		if next.Blocks[bi].Type != "images" {
			continue
		}
		for ii := range next.Blocks[bi].Images {
			dst := &next.Blocks[bi].Images[ii]
			if strings.HasPrefix(dst.URL, "/media/") {
				continue
			}
			if dst.ContentHash != "" {
				if src, ok := byHash[dst.ContentHash]; ok {
					dst.URL = src.URL
					dst.Failed = false
					continue
				}
			}
			if bi < len(prev.Blocks) && prev.Blocks[bi].Type == "images" && ii < len(prev.Blocks[bi].Images) {
				src := prev.Blocks[bi].Images[ii]
				if strings.HasPrefix(src.URL, "/media/") && src.MimeType == dst.MimeType && src.Width == dst.Width && src.Height == dst.Height {
					dst.URL = src.URL
					dst.Failed = false
				}
			}
		}
	}
}

// shouldApplyAIUpdate guards against late or non-final stream updates overwriting
// newer or already finalized AI answers.
func shouldApplyAIUpdate(existing, incoming *AIResponseMeta) bool {
	if existing == nil || incoming == nil {
		return true
	}
	if existing.Final && !incoming.Final {
		return false
	}
	if existing.Final == incoming.Final && existing.VersionTS > 0 && incoming.VersionTS > 0 && incoming.VersionTS < existing.VersionTS {
		return false
	}
	return true
}

// normalizeEntityID canonicalizes a chat or sender identifier for equality
// checks, preserving "me" and stripping device suffixes from WhatsApp JIDs.
func normalizeEntityID(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	if strings.EqualFold(s, "me") {
		return "me"
	}
	if parsed, err := waTypes.ParseJID(s); err == nil && !parsed.IsEmpty() {
		return parsed.ToNonAD().String()
	}
	return s
}

func sameEntityTx(tx *sql.Tx, a, b string) bool {
	na := normalizeEntityID(a)
	nb := normalizeEntityID(b)
	if na == "" || nb == "" {
		return false
	}
	if na == nb {
		return true
	}
	if na == "me" || nb == "me" {
		return false
	}
	seen := map[string]struct{}{na: {}}
	queue := []string{na}
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		rows, err := tx.Query(`SELECT lid FROM lid_mapping WHERE pn_jid = ? UNION SELECT pn_jid FROM lid_mapping WHERE lid = ?`, cur, cur)
		if err != nil {
			continue
		}
		for rows.Next() {
			var alias string
			if rows.Scan(&alias) == nil {
				alias = normalizeEntityID(alias)
				if alias == "" || alias == "me" {
					continue
				}
				if alias == nb {
					rows.Close()
					return true
				}
				if _, ok := seen[alias]; !ok {
					seen[alias] = struct{}{}
					queue = append(queue, alias)
				}
			}
		}
		rows.Close()
	}
	return false
}

func sameChatAndSenderTx(tx *sql.Tx, existingChat, existingSender, incomingChat, incomingSender string) bool {
	return sameEntityTx(tx, existingChat, incomingChat) && sameEntityTx(tx, existingSender, incomingSender)
}

// UpsertAIResponse inserts a new AI answer row or updates an existing streamed
// answer in place without adding entries to extra.edits or bumping unread counts.
// Existing rows are updated only when chat and sender match (including LID/PN
// aliases and "me"). If a matching existing row is not yet an AI answer, its
// previous content is preserved in extra.edits before updating.
func (s *MessageStore) UpsertAIResponse(
	targetID, chatID, from, to, content, senderName, chatName string,
	timestamp int64,
	ai *AIResponseMeta,
	rawProto []byte,
	replyToID string,
	forwarded bool,
	isFromMe bool,
) (inserted bool, updated bool, extra *MessageExtra, err error) {
	s.ms.Lock()
	defer s.ms.Unlock()

	incomingFrom := from
	if isFromMe {
		incomingFrom = "me"
	}

	tx, err := s.db.Begin()
	if err != nil {
		return false, false, nil, err
	}
	defer tx.Rollback()

	var existingChatID, existingSenderID, existingExtraJSON sql.NullString
	var existingContent string
	var existingTimestamp sql.NullInt64
	rowErr := tx.QueryRow(`SELECT chat_id, sender_id, content, timestamp, extra_meta FROM messages WHERE id = ?`, targetID).
		Scan(&existingChatID, &existingSenderID, &existingContent, &existingTimestamp, &existingExtraJSON)
	if rowErr == nil {
		if !sameChatAndSenderTx(tx, existingChatID.String, existingSenderID.String, chatID, incomingFrom) {
			return false, false, nil, nil
		}
		var ex MessageExtra
		if existingExtraJSON.Valid && existingExtraJSON.String != "" {
			_ = json.Unmarshal([]byte(existingExtraJSON.String), &ex)
		}
		if !shouldApplyAIUpdate(ex.AI, ai) {
			return false, false, &ex, nil
		}
		mergeLocalAIImages(ex.AI, ai)
		if existingContent == content && ex.AI != nil {
			prevJSON, _ := json.Marshal(ex.AI)
			nextJSON, _ := json.Marshal(ai)
			if string(prevJSON) == string(nextJSON) {
				return false, false, &ex, nil
			}
		}
		if ex.AI == nil && existingContent != "" && existingContent != content {
			versionAt := existingTimestamp.Int64
			if ex.EditedAt > 0 {
				versionAt = ex.EditedAt
			}
			ex.Edits = append(ex.Edits, MessageEdit{Content: existingContent, Timestamp: versionAt})
			switch {
			case ai != nil && ai.VersionTS > 0:
				ex.EditedAt = ai.VersionTS
			case timestamp > 0:
				ex.EditedAt = timestamp
			default:
				ex.EditedAt = time.Now().UnixMilli()
			}
		}
		ex.AI = ai
		encoded, err := json.Marshal(&ex)
		if err != nil {
			return false, false, nil, err
		}
		if _, err := tx.Exec(`UPDATE messages SET content = ?, extra_meta = ?, fwd_proto = COALESCE(?, fwd_proto) WHERE id = ?`,
			content, string(encoded), rawProto, targetID); err != nil {
			return false, false, nil, err
		}
		if err := tx.Commit(); err != nil {
			return false, false, nil, err
		}
		return false, true, &ex, nil
	}
	if rowErr != sql.ErrNoRows {
		return false, false, nil, rowErr
	}

	if timestamp <= 0 {
		timestamp = time.Now().UnixMilli()
	}
	status := "received"
	unreadAdd := 1
	if isFromMe {
		status = "sent"
		unreadAdd = 0
	}

	var chatExists bool
	if err := tx.QueryRow(`SELECT COUNT(*) > 0 FROM chats WHERE id = ?`, chatID).Scan(&chatExists); err != nil {
		return false, false, nil, err
	}
	if !chatExists {
		name := chatName
		if name == "" {
			name = model.BotDisplayName(chatID)
		}
		if name == "" {
			name = senderName
		}
		if name == "" {
			name = chatID
		}
		isGroup := boolInt(strings.HasSuffix(chatID, "@g.us"))
		if _, err := tx.Exec(`INSERT INTO chats (id, name, last_msg, last_time, unread, is_active, is_group)
			VALUES (?, ?, ?, ?, ?, 1, ?)`,
			chatID, name, content, timestamp, unreadAdd, isGroup); err != nil {
			return false, false, nil, err
		}
	} else {
		if chatName != "" {
			if _, err := tx.Exec(`UPDATE chats SET name = ?, last_msg = CASE WHEN COALESCE(last_time, 0) <= ? THEN ? ELSE last_msg END, last_time = CASE WHEN COALESCE(last_time, 0) <= ? THEN ? ELSE last_time END, unread = ifnull(unread, 0) + ?, updated_at = ? WHERE id = ?`,
				chatName, timestamp, content, timestamp, timestamp, unreadAdd, time.Now().Unix(), chatID); err != nil {
				return false, false, nil, err
			}
		} else {
			if _, err := tx.Exec(`UPDATE chats SET last_msg = CASE WHEN COALESCE(last_time, 0) <= ? THEN ? ELSE last_msg END, last_time = CASE WHEN COALESCE(last_time, 0) <= ? THEN ? ELSE last_time END, unread = ifnull(unread, 0) + ?, updated_at = ? WHERE id = ?`,
				timestamp, content, timestamp, timestamp, unreadAdd, time.Now().Unix(), chatID); err != nil {
				return false, false, nil, err
			}
		}
	}
	if _, err := tx.Exec(`UPDATE chats SET deleted_at = NULL WHERE id = ? AND deleted_at IS NOT NULL AND deleted_at < ?`, chatID, timestamp); err != nil {
		return false, false, nil, err
	}

	ex := &MessageExtra{AI: ai}
	encoded, err := json.Marshal(ex)
	if err != nil {
		return false, false, nil, err
	}
	if _, err := tx.Exec(`INSERT INTO messages
		(id, chat_id, sender_id, receiver_id, content, timestamp, status, msg_type, media_url, is_automatic, sender_name, metadata, forwarded, extra_meta, fwd_proto)
		VALUES (?, ?, ?, ?, ?, ?, ?, 'text', '', 0, ?, ?, ?, ?, ?)`,
		targetID, chatID, from, to, content, timestamp, status, senderName, replyToID, boolInt(forwarded), string(encoded), rawProto); err != nil {
		return false, false, nil, err
	}
	if err := tx.Commit(); err != nil {
		return false, false, nil, err
	}
	return true, false, ex, nil
}

// ChatClearTimestamp returns the latest clear watermark (Unix ms) recorded for
// chatID (or its LID aliases), or 0 when the chat does not appear cleared.
// A watermark d is treated as a clear only when no non-deleted message exists
// at or before d.
func (s *MessageStore) ChatClearTimestamp(chatID string) (int64, error) {
	s.ms.RLock()
	defer s.ms.RUnlock()

	rows, err := s.db.Query(`
		SELECT DISTINCT deleted_at FROM messages
		WHERE deleted_at IS NOT NULL AND deleted_at > 0
		  AND (chat_id = ?
		    OR chat_id IN (SELECT lid FROM lid_mapping WHERE pn_jid = ?)
		    OR chat_id IN (SELECT pn_jid FROM lid_mapping WHERE lid = ?))
		ORDER BY deleted_at DESC`, chatID, chatID, chatID)
	if err != nil {
		return 0, err
	}
	var candidates []int64
	for rows.Next() {
		var ts int64
		if err := rows.Scan(&ts); err == nil && ts > 0 {
			candidates = append(candidates, ts)
		}
	}
	rows.Close()

	for _, ts := range candidates {
		var visibleBefore int
		if err := s.db.QueryRow(`
			SELECT COUNT(*) FROM messages
			WHERE deleted_at IS NULL AND timestamp <= ?
			  AND (chat_id = ?
			    OR chat_id IN (SELECT lid FROM lid_mapping WHERE pn_jid = ?)
			    OR chat_id IN (SELECT pn_jid FROM lid_mapping WHERE lid = ?))`,
			ts, chatID, chatID, chatID).Scan(&visibleBefore); err == nil && visibleBefore == 0 {
			return ts, nil
		}
	}
	return 0, nil
}

// ListRepairCandidates returns staged rows already marked imported that have
// no corresponding message row, ordered oldest first.
func (s *MessageStore) ListRepairCandidates() ([]StagedHistoryMessage, error) {
	s.ms.RLock()
	defer s.ms.RUnlock()

	rows, err := s.db.Query(`
		SELECT h.chat_id, h.message_id, h.timestamp, h.raw_message
		FROM history_staged_messages h
		LEFT JOIN messages m ON m.id = h.message_id
		WHERE h.imported = 1 AND m.id IS NULL
		ORDER BY h.timestamp ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []StagedHistoryMessage
	for rows.Next() {
		var item StagedHistoryMessage
		if err := rows.Scan(&item.ChatID, &item.MessageID, &item.Timestamp, &item.Raw); err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

// InsertRepairedMessage inserts or updates a recovered historical message
// without raising unread counts or altering chat previews for hidden rows.
func (s *MessageStore) InsertRepairedMessage(msg *Message, raw []byte, deletedAt int64, defaultChatName string) (inserted bool, err error) {
	if msg == nil || msg.ID == "" {
		return false, nil
	}
	s.ms.Lock()
	defer s.ms.Unlock()

	tx, err := s.db.Begin()
	if err != nil {
		return false, err
	}
	defer tx.Rollback()

	var prevLastMsg sql.NullString
	var prevLastTime sql.NullInt64
	chatErr := tx.QueryRow(`SELECT last_msg, last_time FROM chats WHERE id = ?`, msg.ChatID).Scan(&prevLastMsg, &prevLastTime)
	if chatErr == sql.ErrNoRows {
		name := strings.TrimSpace(defaultChatName)
		if name == "" {
			name = model.BotDisplayName(msg.ChatID)
		}
		if name == "" {
			name = msg.ChatID
		}
		if _, err := tx.Exec(`INSERT INTO chats (id, name, last_msg, last_time, unread, is_active, is_group)
			VALUES (?, ?, '', 0, 0, 1, ?)`,
			msg.ChatID, name, boolInt(strings.HasSuffix(msg.ChatID, "@g.us"))); err != nil {
			return false, err
		}
		prevLastMsg = sql.NullString{String: "", Valid: true}
		prevLastTime = sql.NullInt64{Int64: 0, Valid: true}
	} else if chatErr != nil {
		return false, chatErr
	}

	var existingChatID, existingSenderID, existingExtraJSON sql.NullString
	existErr := tx.QueryRow(`SELECT chat_id, sender_id, extra_meta FROM messages WHERE id = ?`, msg.ID).
		Scan(&existingChatID, &existingSenderID, &existingExtraJSON)
	if existErr == nil {
		// If the existing row is an AI response in the same chat from the same
		// sender and this is a newer/final chunk, update in place.
		if msg.Extra != nil && msg.Extra.AI != nil &&
			sameChatAndSenderTx(tx, existingChatID.String, existingSenderID.String, msg.ChatID, msg.From) {
			var ex MessageExtra
			if existingExtraJSON.Valid && existingExtraJSON.String != "" {
				_ = json.Unmarshal([]byte(existingExtraJSON.String), &ex)
			}
			if ex.AI != nil && shouldApplyAIUpdate(ex.AI, msg.Extra.AI) {
				mergeLocalAIImages(ex.AI, msg.Extra.AI)
				ex.AI = msg.Extra.AI
				if enc, err := json.Marshal(&ex); err == nil {
					_, err = tx.Exec(`UPDATE messages SET content = ?, extra_meta = ?, raw_message = COALESCE(raw_message, ?) WHERE id = ?`,
						msg.Content, string(enc), raw, msg.ID)
					if err != nil {
						return false, err
					}
				}
			}
		}
		if err := tx.Commit(); err != nil {
			return false, err
		}
		return false, nil
	}
	if existErr != sql.ErrNoRows {
		return false, existErr
	}

	var extraJSON any
	if msg.Extra != nil {
		b, err := json.Marshal(msg.Extra)
		if err != nil {
			return false, err
		}
		extraJSON = string(b)
	}
	var deletedVal any
	if deletedAt > 0 {
		deletedVal = deletedAt
	}
	res, err := tx.Exec(`INSERT OR IGNORE INTO messages
		(id, chat_id, sender_id, receiver_id, content, timestamp, status, msg_type, media_url, is_automatic, sender_name, metadata, forwarded, extra_meta, raw_message, deleted_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, 0, ?, ?, ?, ?, ?, ?)`,
		msg.ID, msg.ChatID, msg.From, msg.To, msg.Content, msg.Timestamp, msg.Status,
		msg.Type, msg.MediaURL, msg.SenderName, msg.ReplyToID, boolInt(msg.Forwarded), extraJSON, raw, deletedVal)
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()

	// The update_chat_timestamp trigger runs even for deleted_at rows; restore
	// the chat preview from the newest non-deleted message when inserting a hidden row.
	if deletedAt > 0 {
		if _, err := tx.Exec(`UPDATE chats SET last_msg = ?, last_time = ? WHERE id = ?`,
			prevLastMsg.String, prevLastTime.Int64, msg.ChatID); err != nil {
			return false, err
		}
	} else {
		var latestContent sql.NullString
		var latestTS sql.NullInt64
		_ = tx.QueryRow(`SELECT content, timestamp FROM messages WHERE chat_id = ? AND deleted_at IS NULL ORDER BY timestamp DESC, rowid DESC LIMIT 1`, msg.ChatID).
			Scan(&latestContent, &latestTS)
		if latestTS.Valid {
			_, _ = tx.Exec(`UPDATE chats SET last_msg = ?, last_time = ? WHERE id = ?`,
				latestContent.String, latestTS.Int64, msg.ChatID)
		}
	}

	if err := tx.Commit(); err != nil {
		return false, err
	}
	return n > 0, nil
}

// AttachRepairedAlbumItem folds a recovered MEDIA_ALBUM child into its parent
// album row (creating the parent if missing) without raising unread counts.
func (s *MessageStore) AttachRepairedAlbumItem(
	parentID string,
	item AlbumItemMeta,
	chatID, from, to, status, senderName, defaultChatName string,
	timestamp, deletedAt int64,
) (parentCreated bool, attached bool, err error) {
	s.ms.Lock()
	defer s.ms.Unlock()

	tx, err := s.db.Begin()
	if err != nil {
		return false, false, err
	}
	defer tx.Rollback()

	parentCreated, attached, err = attachAlbumItemTx(tx, parentID, item, chatID, from, to, status, senderName, defaultChatName, timestamp, deletedAt)
	if err != nil {
		return false, false, err
	}
	if err := tx.Commit(); err != nil {
		return false, false, err
	}
	return parentCreated, attached, nil
}

func attachAlbumItemTx(
	tx *sql.Tx,
	parentID string,
	item AlbumItemMeta,
	chatID, from, to, status, senderName, defaultChatName string,
	timestamp, deletedAt int64,
) (parentCreated bool, attached bool, err error) {
	var extraJSON sql.NullString
	var content string
	rowErr := tx.QueryRow(`SELECT content, extra_meta FROM messages WHERE id = ?`, parentID).Scan(&content, &extraJSON)
	if rowErr == sql.ErrNoRows {
		var prevLastMsg sql.NullString
		var prevLastTime sql.NullInt64
		chatErr := tx.QueryRow(`SELECT last_msg, last_time FROM chats WHERE id = ?`, chatID).Scan(&prevLastMsg, &prevLastTime)
		if chatErr == sql.ErrNoRows {
			name := strings.TrimSpace(defaultChatName)
			if name == "" {
				name = model.BotDisplayName(chatID)
			}
			if name == "" {
				name = chatID
			}
			if _, err := tx.Exec(`INSERT INTO chats (id, name, last_msg, last_time, unread, is_active, is_group)
				VALUES (?, ?, '', 0, 0, 1, ?)`,
				chatID, name, boolInt(strings.HasSuffix(chatID, "@g.us"))); err != nil {
				return false, false, err
			}
			prevLastMsg = sql.NullString{String: "", Valid: true}
			prevLastTime = sql.NullInt64{Int64: 0, Valid: true}
		} else if chatErr != nil {
			return false, false, chatErr
		}

		label := item.Caption
		if label == "" {
			label = "[Album]"
		}
		ex := &MessageExtra{Album: &AlbumMeta{Items: []AlbumItemMeta{item}}}
		enc, err := json.Marshal(ex)
		if err != nil {
			return false, false, err
		}
		var deletedVal any
		if deletedAt > 0 {
			deletedVal = deletedAt
		}
		if _, err := tx.Exec(`INSERT OR IGNORE INTO messages
			(id, chat_id, sender_id, receiver_id, content, timestamp, status, msg_type, media_url, is_automatic, sender_name, extra_meta, deleted_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, 'album', '', 0, ?, ?, ?)`,
			parentID, chatID, from, to, label, timestamp, status, senderName, string(enc), deletedVal); err != nil {
			return false, false, err
		}
		if deletedAt > 0 {
			_, _ = tx.Exec(`UPDATE chats SET last_msg = ?, last_time = ? WHERE id = ?`,
				prevLastMsg.String, prevLastTime.Int64, chatID)
		}
		return true, true, nil
	}
	if rowErr != nil {
		return false, false, rowErr
	}

	var ex MessageExtra
	if extraJSON.Valid && extraJSON.String != "" {
		_ = json.Unmarshal([]byte(extraJSON.String), &ex)
	}
	if ex.Album == nil {
		ex.Album = &AlbumMeta{}
	}
	for _, existing := range ex.Album.Items {
		if existing.MsgID == item.MsgID && item.MsgID != "" {
			return false, false, nil
		}
	}
	ex.Album.Items = append(ex.Album.Items, item)
	enc, err := json.Marshal(&ex)
	if err != nil {
		return false, false, err
	}
	if item.Caption != "" && (content == "" || content == "[Album]") {
		_, err = tx.Exec(`UPDATE messages SET content = ?, extra_meta = ? WHERE id = ?`, item.Caption, string(enc), parentID)
	} else {
		_, err = tx.Exec(`UPDATE messages SET extra_meta = ? WHERE id = ?`, string(enc), parentID)
	}
	if err != nil {
		return false, false, err
	}
	return false, true, nil
}

// GetStagedRawMessage looks up a raw WebMessageInfo in history_staged_messages,
// allowing folded album child media to be downloaded on demand.
func (s *MessageStore) GetStagedRawMessage(chatID, messageID string) ([]byte, error) {
	s.ms.RLock()
	defer s.ms.RUnlock()
	var raw []byte
	err := s.db.QueryRow(`SELECT raw_message FROM history_staged_messages WHERE chat_id = ? AND message_id = ? LIMIT 1`,
		chatID, messageID).Scan(&raw)
	if err == sql.ErrNoRows {
		err = s.db.QueryRow(`SELECT raw_message FROM history_staged_messages WHERE message_id = ? LIMIT 1`, messageID).Scan(&raw)
	}
	return raw, err
}

// UpdateAlbumItemMediaURL caches a downloaded media URL onto any album row
// containing msgID.
func (s *MessageStore) UpdateAlbumItemMediaURL(msgID, mediaURL string) error {
	if msgID == "" || mediaURL == "" {
		return nil
	}
	s.ms.Lock()
	defer s.ms.Unlock()

	rows, err := s.db.Query(`SELECT id, extra_meta FROM messages WHERE msg_type = 'album' AND extra_meta LIKE ?`, "%"+msgID+"%")
	if err != nil {
		return err
	}
	type update struct {
		id  string
		enc string
	}
	var updates []update
	for rows.Next() {
		var id, raw string
		if rows.Scan(&id, &raw) != nil {
			continue
		}
		var ex MessageExtra
		if json.Unmarshal([]byte(raw), &ex) != nil || ex.Album == nil {
			continue
		}
		changed := false
		for i := range ex.Album.Items {
			if ex.Album.Items[i].MsgID == msgID && ex.Album.Items[i].MediaURL != mediaURL {
				ex.Album.Items[i].MediaURL = mediaURL
				changed = true
			}
		}
		if changed {
			if b, err := json.Marshal(&ex); err == nil {
				updates = append(updates, update{id: id, enc: string(b)})
			}
		}
	}
	rows.Close()
	for _, u := range updates {
		if _, err := s.db.Exec(`UPDATE messages SET extra_meta = ? WHERE id = ?`, u.enc, u.id); err != nil {
			return err
		}
	}
	return nil
}

// JarvisRepairCandidate holds an existing AI rich-response message row whose
// stored protobuf may contain downloadable jarvis_envelope image metadata.
type JarvisRepairCandidate struct {
	ID      string
	ChatID  string
	Content string
	Extra   *MessageExtra
	Raw     []byte
}

// ListJarvisRepairCandidates returns non-deleted AI message rows that have a
// stored protobuf (raw_message or fwd_proto) but no images block yet.
func (s *MessageStore) ListJarvisRepairCandidates() ([]JarvisRepairCandidate, error) {
	s.ms.RLock()
	defer s.ms.RUnlock()

	rows, err := s.db.Query(`
		SELECT id, chat_id, COALESCE(content, ''), COALESCE(extra_meta, ''), COALESCE(raw_message, fwd_proto)
		FROM messages
		WHERE deleted_at IS NULL
		  AND (raw_message IS NOT NULL OR fwd_proto IS NOT NULL)
		  AND extra_meta IS NOT NULL
		  AND extra_meta LIKE '%"ai":%'
		  AND extra_meta NOT LIKE '%"type":"images"%'
		ORDER BY timestamp DESC
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []JarvisRepairCandidate
	for rows.Next() {
		var c JarvisRepairCandidate
		var extraJSON string
		if err := rows.Scan(&c.ID, &c.ChatID, &c.Content, &extraJSON, &c.Raw); err != nil {
			continue
		}
		if len(c.Raw) == 0 {
			continue
		}
		if extraJSON != "" {
			var extra MessageExtra
			if err := json.Unmarshal([]byte(extraJSON), &extra); err == nil {
				c.Extra = &extra
			}
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// UpdateMessageContentAndExtra updates content and extra_meta for an existing
// message without touching unread counts or timestamps.
func (s *MessageStore) UpdateMessageContentAndExtra(msgID, content string, extra *MessageExtra) error {
	var extraJSON interface{}
	if extra != nil {
		b, err := json.Marshal(extra)
		if err != nil {
			return err
		}
		extraJSON = string(b)
	}
	s.ms.Lock()
	defer s.ms.Unlock()
	_, err := s.db.Exec(`UPDATE messages SET content = ?, extra_meta = ? WHERE id = ?`, content, extraJSON, msgID)
	return err
}

// RepairBotNames corrects stored chat and contact names for Muse and Meta AI
// when the user has not set a custom address-book name.
func (s *MessageStore) RepairBotNames(customName func(jid string) string) (int, error) {
	targets := model.NamedBotDefaults()

	s.ms.Lock()
	defer s.ms.Unlock()
	now := time.Now().Unix()
	changed := 0
	for _, t := range targets {
		want := t.Name
		if customName != nil {
			if custom := strings.TrimSpace(customName(t.JID)); custom != "" {
				want = custom
			}
		}
		if res, err := s.db.Exec(`UPDATE chats SET name = ?, updated_at = ? WHERE id = ? AND COALESCE(name, '') <> ?`, want, now, t.JID, want); err == nil {
			if n, _ := res.RowsAffected(); n > 0 {
				changed += int(n)
			}
		} else {
			return changed, err
		}
		if res, err := s.db.Exec(`UPDATE contacts SET name = ?, updated_at = ? WHERE jid = ? AND COALESCE(name, '') <> ?`, want, now, t.JID, want); err == nil {
			if n, _ := res.RowsAffected(); n > 0 {
				changed += int(n)
			}
		} else {
			return changed, err
		}
	}
	return changed, nil
}

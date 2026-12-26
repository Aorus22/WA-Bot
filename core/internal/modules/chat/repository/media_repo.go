package repository

import (
	"encoding/json"
)

func (s *MessageStore) SaveFavoriteSticker(id, mediaURL string, isAnimated bool) error {
	audioURL := s.lookupStickerAudioURL(id, mediaURL)
	return s.saveSticker(id, mediaURL, isAnimated, "custom", audioURL)
}

func (s *MessageStore) lookupStickerAudioURL(msgID, mediaURL string) string {
	s.ms.RLock()
	defer s.ms.RUnlock()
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
	s.ms.Lock()
	defer s.ms.Unlock()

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
	s.ms.RLock()
	defer s.ms.RUnlock()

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
	s.ms.RLock()
	defer s.ms.RUnlock()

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
	s.ms.Lock()
	defer s.ms.Unlock()

	_, err := s.db.Exec("DELETE FROM favorite_stickers WHERE id = ?", id)
	return err
}

func (s *MessageStore) GetChatMedia(chatID string, limit int, before int64) ([]Message, error) {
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

// LiveMediaWithoutSource lists media messages whose file was never stored and
// that have no download descriptor yet, but kept their original proto.
func (s *MessageStore) LiveMediaWithoutSource() ([]LiveMediaRow, error) {
	s.ms.RLock()
	defer s.ms.RUnlock()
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
	s.ms.Lock()
	defer s.ms.Unlock()
	_, err := s.db.Exec(`UPDATE messages SET raw_message = ?, media_url = ?
		WHERE id = ? AND ifnull(media_url, '') = ''`, raw, mediaURL, messageID)
	return err
}

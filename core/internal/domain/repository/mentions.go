package repository

import (
	"encoding/json"
	"strings"
)

// UnreadMentionChats examines incoming unread messages, including mentions
// followed by newer messages that do not mention the account.
func (s *MessageStore) UnreadMentionChats(ownJIDs []string) (map[string]bool, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	result := make(map[string]bool)
	if len(ownJIDs) == 0 {
		return result, nil
	}
	own := make(map[string]bool)
	for _, jid := range ownJIDs {
		own[s.resolveChatIDUnlocked(jid)] = true
	}

	// Drive from the small set of unread chats instead of window-scanning all messages.
	chatRows, err := s.db.Query(`SELECT id, unread FROM chats WHERE unread > 0 AND deleted_at IS NULL`)
	if err != nil {
		return nil, err
	}
	type unreadChat struct {
		id     string
		unread int
	}
	var unreadChats []unreadChat
	for chatRows.Next() {
		var c unreadChat
		if err := chatRows.Scan(&c.id, &c.unread); err != nil {
			chatRows.Close()
			return nil, err
		}
		unreadChats = append(unreadChats, c)
	}
	if err := chatRows.Err(); err != nil {
		chatRows.Close()
		return nil, err
	}
	if err := chatRows.Close(); err != nil {
		return nil, err
	}
	if len(unreadChats) == 0 {
		return result, nil
	}

	// Resolve aliases before opening the message cursor: SQLite may have only one connection.
	for jid := range own {
		if strings.HasSuffix(jid, "@lid") {
			continue
		}
		rows, err := s.db.Query("SELECT lid FROM lid_mapping WHERE pn_jid = ?", jid)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var lid string
			if err := rows.Scan(&lid); err != nil {
				rows.Close()
				return nil, err
			}
			own[lid] = true
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return nil, err
		}
	}
	stmt, err := s.db.cur().Prepare(`SELECT COALESCE(extra_meta, '')
			FROM (
				SELECT extra_meta, deleted_at
				FROM messages
				WHERE chat_id = ?
				  AND status = 'received' AND COALESCE(is_automatic, 0) = 0
				ORDER BY timestamp DESC, rowid DESC
				LIMIT ?
			)
			WHERE deleted_at IS NULL AND COALESCE(extra_meta, '') <> ''`)
	if err != nil {
		return nil, err
	}
	defer stmt.Close()
	for _, c := range unreadChats {
		id := s.resolveChatIDUnlocked(c.id)
		if result[id] {
			continue
		}
		rows, err := stmt.Query(c.id, c.unread)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var raw []byte
			if err := rows.Scan(&raw); err != nil {
				rows.Close()
				return nil, err
			}
			var extra struct {
				Mentions []string `json:"mentions"`
			}
			if json.Unmarshal(raw, &extra) != nil {
				continue
			}
			for _, jid := range extra.Mentions {
				if own[jid] {
					result[id] = true
					break
				}
			}
			if result[id] {
				break
			}
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return nil, err
		}
	}
	return result, nil
}

// PreviewMessages fetches only the fields needed to replace mention tokens.
func (s *MessageStore) PreviewMessages(ids []string) (map[string]*Message, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make(map[string]*Message)
	for len(ids) > 0 {
		n := min(len(ids), 500)
		args := make([]any, n)
		for i, id := range ids[:n] {
			args[i] = id
		}
		ids = ids[n:]
		rows, err := s.db.Query(`SELECT id,chat_id,content,extra_meta,status,COALESCE(is_automatic,0)
			FROM messages WHERE deleted_at IS NULL AND extra_meta IS NOT NULL AND id IN (`+strings.Repeat("?,", n-1)+"?)", args...)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var msg Message
			var raw []byte
			if err := rows.Scan(&msg.ID, &msg.ChatID, &msg.Content, &raw, &msg.Status, &msg.IsAutomatic); err != nil {
				rows.Close()
				return nil, err
			}
			if json.Unmarshal(raw, &msg.Extra) == nil && msg.Extra != nil {
				out[msg.ID] = &msg
			}
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return nil, err
		}
	}
	return out, nil
}

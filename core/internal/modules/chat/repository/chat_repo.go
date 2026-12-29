package repository

import (
	"database/sql"
	"time"

	"wa-bot/internal/modules/chat/model"
)

func (s *MessageStore) GetChats() ([]Chat, error) {
	s.ms.RLock()
	defer s.ms.RUnlock()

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
		chat.ReadOnly = announce == 1 && ownRole == "member"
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
		chat.Bot = model.BotKind(chat.ID)
		chats = append(chats, chat)
	}

	return chats, nil
}

func (s *MessageStore) UpdateChatLastMessage(chatID, content string, timestamp int64) error {
	s.ms.Lock()
	defer s.ms.Unlock()

	_, err := s.db.Exec(`
                UPDATE chats
                SET last_msg = ?, last_time = ?, updated_at = ?
                WHERE id = ?
        `, content, timestamp, time.Now().Unix(), chatID)

	return err
}

func (s *MessageStore) MarkAsRead(chatID string) error {
	s.ms.Lock()
	defer s.ms.Unlock()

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
	s.ms.Lock()
	defer s.ms.Unlock()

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
	s.ms.Lock()
	defer s.ms.Unlock()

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

func (s *MessageStore) MarkChatUnread(chatID string) (bool, error) {
	s.ms.Lock()
	defer s.ms.Unlock()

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
	s.ms.Lock()
	defer s.ms.Unlock()

	_, err := s.db.Exec(`
                UPDATE chats SET avatar = ?, updated_at = ? WHERE id = ?
        `, avatarURL, time.Now().Unix(), chatID)

	return err
}

func (s *MessageStore) UpdateChatName(chatID, name string) error {
	s.ms.Lock()
	defer s.ms.Unlock()

	_, err := s.db.Exec(`
                UPDATE chats SET name = ?, updated_at = ? WHERE id = ?
        `, name, time.Now().Unix(), chatID)

	return err
}

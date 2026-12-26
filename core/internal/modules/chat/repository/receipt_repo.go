package repository

import (
	"database/sql"
	"strings"
	"time"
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

	s.ms.Lock()
	defer s.ms.Unlock()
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

	s.ms.Lock()
	defer s.ms.Unlock()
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
	s.ms.RLock()
	defer s.ms.RUnlock()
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
	s.ms.RLock()
	rows, err := s.db.Query(`SELECT m.id
		FROM (SELECT DISTINCT message_id FROM message_read_receipts WHERE read_at > 0) r
		JOIN messages m ON m.id = r.message_id
		LEFT JOIN chats c ON c.id = m.chat_id
		WHERE m.sender_id = 'me' AND ifnull(c.is_group, 0) = 0
		  AND ifnull(m.status, '') IN ('', 'sent', 'delivered')`)
	if err != nil {
		s.ms.RUnlock()
		return nil, err
	}
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			s.ms.RUnlock()
			return nil, err
		}
		ids = append(ids, id)
	}
	rows.Close()
	err = rows.Err()
	s.ms.RUnlock()
	if err != nil {
		return nil, err
	}
	if len(ids) == 0 {
		return nil, nil
	}

	s.ms.Lock()
	defer s.ms.Unlock()
	for _, id := range ids {
		if _, err := s.db.Exec(`UPDATE messages SET status = 'read' WHERE id = ?`, id); err != nil {
			return nil, err
		}
	}
	return ids, nil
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
	s.ms.Lock()
	defer s.ms.Unlock()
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
	s.ms.RLock()
	defer s.ms.RUnlock()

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

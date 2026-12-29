package repository

import (
	"fmt"
	"strings"
	"time"

	"wa-bot/internal/modules/chat/model"
)

func (s *MessageStore) SaveLIDMapping(lid, pnJID string) error {
	s.ms.RLock()
	var existing string
	err := s.db.QueryRow(`SELECT pn_jid FROM lid_mapping WHERE lid = ?`, lid).Scan(&existing)
	s.ms.RUnlock()
	if err == nil && existing == pnJID {
		return nil
	}

	s.ms.Lock()
	defer s.ms.Unlock()

	fmt.Printf("[DB] Saving LID mapping: %s -> %s\n", lid, pnJID)
	_, err = s.db.Exec(`
                INSERT OR REPLACE INTO lid_mapping (lid, pn_jid)
                VALUES (?, ?)
        `, lid, pnJID)

	return err
}

func (s *MessageStore) ResolveChatID(chatID string) string {
	s.ms.RLock()
	defer s.ms.RUnlock()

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
	s.ms.RLock()
	defer s.ms.RUnlock()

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

func (s *MessageStore) GetContacts() ([]Contact, error) {
	s.ms.RLock()
	defer s.ms.RUnlock()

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
	s.ms.Lock()
	defer s.ms.Unlock()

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
	s.ms.Lock()
	defer s.ms.Unlock()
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
	if model.BotDisplayName(jid) != "" {
		return false, nil
	}
	s.ms.Lock()
	defer s.ms.Unlock()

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
	s.ms.Lock()
	defer s.ms.Unlock()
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

func (s *MessageStore) GetContactName(jid string) (string, error) {
	s.ms.RLock()
	defer s.ms.RUnlock()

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

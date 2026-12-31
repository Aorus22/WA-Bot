package repository

import (
	"database/sql"
	"strings"
	"time"
)

// BotIdentity stores per-account identity metadata for a WhatsApp AI assistant
// (currently Muse via hatch metadata sync and A/B prop 26190).
type BotIdentity struct {
	BotJID               string
	CustomName           string
	CustomAvatar         string
	CustomAvatarAnimated string
	DefaultName          string
	DefaultAvatar        string
	Version              int64
	UpdatedAt            int64
}

// BotIdentityPatch updates only non-nil fields on BotIdentity.
type BotIdentityPatch struct {
	CustomName           *string
	CustomAvatar         *string
	CustomAvatarAnimated *string
	DefaultName          *string
	DefaultAvatar        *string
}

// GetBotIdentity loads the stored identity row for botJID, returning a zero
// value (with nil error) when none exists yet.
func (s *MessageStore) GetBotIdentity(botJID string) (*BotIdentity, error) {
	botJID = strings.TrimSpace(botJID)
	if botJID == "" {
		return &BotIdentity{}, nil
	}
	s.ms.RLock()
	defer s.ms.RUnlock()

	var id BotIdentity
	err := s.db.QueryRow(`
		SELECT bot_jid, custom_name, custom_avatar, custom_avatar_animated, default_name, default_avatar, version, updated_at
		FROM bot_identities
		WHERE bot_jid = ?
	`, botJID).Scan(
		&id.BotJID,
		&id.CustomName,
		&id.CustomAvatar,
		&id.CustomAvatarAnimated,
		&id.DefaultName,
		&id.DefaultAvatar,
		&id.Version,
		&id.UpdatedAt,
	)
	if err == sql.ErrNoRows {
		return &BotIdentity{BotJID: botJID}, nil
	}
	if err != nil {
		return nil, err
	}
	return &id, nil
}

// UpsertBotIdentity merges non-nil fields from patch into bot_identities and
// bumps version only when at least one field actually changed.
func (s *MessageStore) UpsertBotIdentity(botJID string, patch BotIdentityPatch) (*BotIdentity, bool, error) {
	botJID = strings.TrimSpace(botJID)
	if botJID == "" {
		return &BotIdentity{}, false, nil
	}
	s.ms.Lock()
	defer s.ms.Unlock()

	tx, err := s.db.Begin()
	if err != nil {
		return nil, false, err
	}
	defer func() { _ = tx.Rollback() }()

	var cur BotIdentity
	exists := true
	err = tx.QueryRow(`
		SELECT bot_jid, custom_name, custom_avatar, custom_avatar_animated, default_name, default_avatar, version, updated_at
		FROM bot_identities
		WHERE bot_jid = ?
	`, botJID).Scan(
		&cur.BotJID,
		&cur.CustomName,
		&cur.CustomAvatar,
		&cur.CustomAvatarAnimated,
		&cur.DefaultName,
		&cur.DefaultAvatar,
		&cur.Version,
		&cur.UpdatedAt,
	)
	if err == sql.ErrNoRows {
		exists = false
		cur = BotIdentity{BotJID: botJID}
	} else if err != nil {
		return nil, false, err
	}

	next := cur
	if patch.CustomName != nil {
		next.CustomName = strings.TrimSpace(*patch.CustomName)
	}
	if patch.CustomAvatar != nil {
		next.CustomAvatar = strings.TrimSpace(*patch.CustomAvatar)
	}
	if patch.CustomAvatarAnimated != nil {
		next.CustomAvatarAnimated = strings.TrimSpace(*patch.CustomAvatarAnimated)
	}
	if patch.DefaultName != nil {
		next.DefaultName = strings.TrimSpace(*patch.DefaultName)
	}
	if patch.DefaultAvatar != nil {
		next.DefaultAvatar = strings.TrimSpace(*patch.DefaultAvatar)
	}

	changed := !exists ||
		next.CustomName != cur.CustomName ||
		next.CustomAvatar != cur.CustomAvatar ||
		next.CustomAvatarAnimated != cur.CustomAvatarAnimated ||
		next.DefaultName != cur.DefaultName ||
		next.DefaultAvatar != cur.DefaultAvatar

	if !changed {
		return &cur, false, nil
	}

	if next.Version <= 0 {
		next.Version = 1
	} else {
		next.Version++
	}
	next.UpdatedAt = time.Now().UnixMilli()

	if _, err := tx.Exec(`
		INSERT INTO bot_identities (bot_jid, custom_name, custom_avatar, custom_avatar_animated, default_name, default_avatar, version, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(bot_jid) DO UPDATE SET
			custom_name = excluded.custom_name,
			custom_avatar = excluded.custom_avatar,
			custom_avatar_animated = excluded.custom_avatar_animated,
			default_name = excluded.default_name,
			default_avatar = excluded.default_avatar,
			version = excluded.version,
			updated_at = excluded.updated_at
	`, next.BotJID, next.CustomName, next.CustomAvatar, next.CustomAvatarAnimated, next.DefaultName, next.DefaultAvatar, next.Version, next.UpdatedAt); err != nil {
		return nil, false, err
	}
	if err := tx.Commit(); err != nil {
		return nil, false, err
	}
	return &next, true, nil
}

// ShouldApplyMetadataEvent implements last-write-wins deduplication for
// non-exempt hatch metadata events: drop if tsMs < last_ts_ms, or if
// tsMs == last_ts_ms && seq <= last_seq. Returns true and records the new
// cursor when the event should be applied.
func (s *MessageStore) ShouldApplyMetadataEvent(botJID, eventName string, tsMs, seq int64) (bool, error) {
	botJID = strings.TrimSpace(botJID)
	eventName = strings.TrimSpace(eventName)
	if botJID == "" || eventName == "" {
		return false, nil
	}
	s.ms.Lock()
	defer s.ms.Unlock()

	tx, err := s.db.Begin()
	if err != nil {
		return false, err
	}
	defer func() { _ = tx.Rollback() }()

	var lastTS, lastSeq int64
	err = tx.QueryRow(`
		SELECT last_ts_ms, last_seq
		FROM bot_metadata_state
		WHERE bot_jid = ? AND event_name = ?
	`, botJID, eventName).Scan(&lastTS, &lastSeq)
	if err != nil && err != sql.ErrNoRows {
		return false, err
	}
	if err == nil {
		if tsMs < lastTS || (tsMs == lastTS && seq <= lastSeq) {
			return false, nil
		}
	}
	if _, err := tx.Exec(`
		INSERT INTO bot_metadata_state (bot_jid, event_name, last_ts_ms, last_seq)
		VALUES (?, ?, ?, ?)
		ON CONFLICT(bot_jid, event_name) DO UPDATE SET
			last_ts_ms = excluded.last_ts_ms,
			last_seq = excluded.last_seq
	`, botJID, eventName, tsMs, seq); err != nil {
		return false, err
	}
	if err := tx.Commit(); err != nil {
		return false, err
	}
	return true, nil
}

// HasChat reports whether a non-deleted chat row exists for chatID.
func (s *MessageStore) HasChat(chatID string) bool {
	chatID = strings.TrimSpace(chatID)
	if chatID == "" {
		return false
	}
	s.ms.RLock()
	defer s.ms.RUnlock()
	var found int
	err := s.db.QueryRow(`
		SELECT 1 FROM chats
		WHERE id = ? AND deleted_at IS NULL
		LIMIT 1
	`, chatID).Scan(&found)
	return err == nil && found == 1
}

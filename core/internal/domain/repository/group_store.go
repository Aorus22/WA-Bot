package repository

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"time"
)

// GroupParticipantInfo is one member entry in the cached group state.
type GroupParticipantInfo struct {
	JID          string `json:"jid"`
	Name         string `json:"name,omitempty"`
	IsAdmin      bool   `json:"isAdmin"`
	IsSuperAdmin bool   `json:"isSuperAdmin,omitempty"`
}

// GroupCache mirrors a whatsmeow GroupInfo for serving member lists and
// settings without hitting the WhatsApp servers on every render.
type GroupCache struct {
	JID           string `json:"jid"`
	Name          string `json:"name"`
	Description   string `json:"description,omitempty"`
	Owner         string `json:"owner,omitempty"`
	Locked        bool   `json:"locked"`
	Announce      bool   `json:"announce"`
	JoinApproval  bool   `json:"joinApproval"`
	MemberAddMode string `json:"memberAddMode,omitempty"`
	OwnRole       string `json:"ownRole"` // "superadmin" | "admin" | "member" | ""
	// IsCommunity marks a community itself (the parent of its groups). It has
	// no messages of its own: posts go to its announcement group.
	IsCommunity bool `json:"isCommunity,omitempty"`
	// IsAnnouncement marks the announcement group WhatsApp creates with every
	// community.
	IsAnnouncement bool `json:"isAnnouncement,omitempty"`
	// CommunityJID is the community this group is linked to, "" when none.
	CommunityJID     string                 `json:"communityJid,omitempty"`
	ParticipantCount int                    `json:"participantCount"`
	Participants     []GroupParticipantInfo `json:"participants"`
	UpdatedAt        int64                  `json:"updatedAt"`
}

func (s *MessageStore) initGroupTables() error {
	_, err := s.db.Exec(`
		CREATE TABLE IF NOT EXISTS group_cache (
			jid TEXT PRIMARY KEY,
			name TEXT,
			description TEXT,
			owner TEXT,
			locked INTEGER DEFAULT 0,
			announce INTEGER DEFAULT 0,
			join_approval INTEGER DEFAULT 0,
			member_add_mode TEXT,
			own_role TEXT DEFAULT '',
			participants TEXT DEFAULT '[]',
			updated_at INTEGER
		)
	`)
	if err != nil {
		return err
	}
	_, _ = s.db.Exec("ALTER TABLE group_cache ADD COLUMN is_community INTEGER DEFAULT 0")
	_, _ = s.db.Exec("ALTER TABLE group_cache ADD COLUMN is_announcement INTEGER DEFAULT 0")
	_, _ = s.db.Exec("ALTER TABLE group_cache ADD COLUMN community_jid TEXT DEFAULT ''")
	return nil
}

// SaveGroupCache stores the latest group snapshot, resolving participant
// display names from the contacts table.
func (s *MessageStore) SaveGroupCache(g *GroupCache) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	return s.saveGroupCacheLocked(g)
}

func (s *MessageStore) saveGroupCacheLocked(g *GroupCache) error {
	participants := g.Participants
	if participants == nil {
		participants = []GroupParticipantInfo{}
	}
	// Best-effort name resolution from contacts and persisted message push names.
	for i := range participants {
		if participants[i].Name == "" {
			var name string
			_ = s.db.QueryRow("SELECT name FROM contacts WHERE jid = ?", participants[i].JID).Scan(&name)
			if name == "" {
				_ = s.db.QueryRow(`
					SELECT sender_name FROM messages
					WHERE (sender_id = ?
					   OR sender_id = COALESCE((SELECT lid FROM lid_mapping WHERE pn_jid = ?), '')
					   OR sender_id = COALESCE((SELECT pn_jid FROM lid_mapping WHERE lid = ?), ''))
					  AND trim(ifnull(sender_name, '')) <> ''
					ORDER BY timestamp DESC LIMIT 1
				`, participants[i].JID, participants[i].JID, participants[i].JID).Scan(&name)
			}
			participants[i].Name = name
		}
	}
	raw, err := json.Marshal(participants)
	if err != nil {
		return err
	}

	_, err = s.db.Exec(`
		INSERT OR REPLACE INTO group_cache (jid, name, description, owner, locked, announce, join_approval, member_add_mode, own_role, participants, updated_at, is_community, is_announcement, community_jid)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`, g.JID, g.Name, g.Description, g.Owner,
		boolInt(g.Locked), boolInt(g.Announce), boolInt(g.JoinApproval),
		g.MemberAddMode, g.OwnRole, string(raw), time.Now().UnixMilli(),
		boolInt(g.IsCommunity), boolInt(g.IsAnnouncement), g.CommunityJID)
	if err != nil {
		return err
	}

	// Keep the chats table name in sync so the sidebar label follows renames.
	if g.Name != "" {
		_, _ = s.db.Exec("UPDATE chats SET name = ?, updated_at = ? WHERE id = ?", g.Name, time.Now().Unix(), g.JID)
	}
	return nil
}

// GetGroupCache returns the cached snapshot for a group.
func (s *MessageStore) GetGroupCache(jid string) (*GroupCache, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	g, err := scanGroupCache(s.db.QueryRow(groupCacheSelect+" WHERE jid = ?", jid))
	if err != nil {
		if err == sql.ErrNoRows {
			return nil, fmt.Errorf("group cache miss for %s", jid)
		}
		return nil, err
	}
	return g, nil
}

const groupCacheSelect = `
	SELECT jid, ifnull(name,''), ifnull(description,''), ifnull(owner,''), locked, announce, join_approval, ifnull(member_add_mode,''), ifnull(own_role,''), participants, ifnull(updated_at,0),
	       ifnull(is_community,0), ifnull(is_announcement,0), ifnull(community_jid,'')
	FROM group_cache`

func scanGroupCache(row interface{ Scan(...any) error }) (*GroupCache, error) {
	var g GroupCache
	var locked, announce, approval, community, announcement int
	var raw string
	if err := row.Scan(&g.JID, &g.Name, &g.Description, &g.Owner, &locked, &announce, &approval, &g.MemberAddMode, &g.OwnRole, &raw, &g.UpdatedAt,
		&community, &announcement, &g.CommunityJID); err != nil {
		return nil, err
	}
	g.IsCommunity = community == 1
	g.IsAnnouncement = announcement == 1
	g.Locked = locked == 1
	g.Announce = announce == 1
	g.JoinApproval = approval == 1
	if err := json.Unmarshal([]byte(raw), &g.Participants); err != nil {
		g.Participants = nil
	}
	g.ParticipantCount = len(g.Participants)
	return &g, nil
}

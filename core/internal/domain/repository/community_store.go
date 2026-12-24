package repository

import (
	"database/sql"
	"strings"
	"time"
)

// CommunityGroup is one group linked to a community.
type CommunityGroup struct {
	JID            string `json:"jid"`
	Name           string `json:"name"`
	IsAnnouncement bool   `json:"isAnnouncement"`
	// Joined tells whether this account is a member; a community also lists
	// groups the account has not joined.
	Joined bool `json:"joined"`
	// ReadOnly is set when only admins may post and this account is not one.
	ReadOnly         bool `json:"readOnly"`
	ParticipantCount int  `json:"participantCount,omitempty"`
}

// Community is a community and the groups linked to it.
type Community struct {
	JID         string `json:"jid"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	Avatar      string `json:"avatar,omitempty"`
	OwnRole     string `json:"ownRole"`
	// AnnouncementJID is the group that receives posts to the community.
	AnnouncementJID string           `json:"announcementJid"`
	Groups          []CommunityGroup `json:"groups"`
}

// GroupKind says how a group relates to a community.
type GroupKind struct {
	IsCommunity     bool
	IsAnnouncement  bool
	AnnouncementJID string // where posts to a community go
	ReadOnly        bool   // only admins may post and this account is not one
}

// readOnlyRole reports whether an account with the given role cannot post in
// a group. An unknown role never locks the group.
func readOnlyRole(announce bool, ownRole string) bool {
	return announce && ownRole == "member"
}

// GetGroupKind reads the community relation of a group from the cache.
func (s *MessageStore) GetGroupKind(jid string) GroupKind {
	if !strings.HasSuffix(jid, "@g.us") {
		return GroupKind{}
	}
	s.mu.RLock()
	defer s.mu.RUnlock()

	var kind GroupKind
	var community, announcement, announce int
	var role string
	err := s.db.QueryRow(`
		SELECT ifnull(is_community,0), ifnull(is_announcement,0), ifnull(announce,0), ifnull(own_role,''),
		       ifnull((SELECT a.jid FROM group_cache a WHERE a.community_jid = g.jid AND a.is_announcement = 1 LIMIT 1), '')
		FROM group_cache g WHERE g.jid = ?
	`, jid).Scan(&community, &announcement, &announce, &role, &kind.AnnouncementJID)
	if err != nil {
		return GroupKind{}
	}
	kind.IsCommunity = community == 1
	kind.IsAnnouncement = announcement == 1
	kind.ReadOnly = readOnlyRole(announce == 1, role)
	return kind
}

// AnnouncementTarget turns a community ID into the ID of its announcement
// group; any other chat ID is returned unchanged.
func (s *MessageStore) AnnouncementTarget(chatID string) string {
	if kind := s.GetGroupKind(chatID); kind.IsCommunity && kind.AnnouncementJID != "" {
		return kind.AnnouncementJID
	}
	return chatID
}

// SaveJoinedGroups caches every group the account is in. Cached groups missing
// from the list were left or deleted, so the account no longer has a role there.
func (s *MessageStore) SaveJoinedGroups(groups []*GroupCache) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	joined := make(map[string]bool, len(groups))
	for _, g := range groups {
		joined[g.JID] = true
		if err := s.saveGroupCacheLocked(g); err != nil {
			return err
		}
		if g.CommunityJID != "" && !g.IsCommunity {
			// A community lists all its groups, also the quiet ones.
			if err := s.ensureGroupChatLocked(g.JID, g.Name, 0); err != nil {
				return err
			}
		}
	}
	rows, err := s.db.Query("SELECT jid FROM group_cache WHERE ifnull(own_role,'') <> ''")
	if err != nil {
		return err
	}
	var left []string
	for rows.Next() {
		var jid string
		if err := rows.Scan(&jid); err != nil {
			rows.Close()
			return err
		}
		if !joined[jid] {
			left = append(left, jid)
		}
	}
	if err := rows.Close(); err != nil {
		return err
	}
	for _, jid := range left {
		if _, err := s.db.Exec("UPDATE group_cache SET own_role = '' WHERE jid = ?", jid); err != nil {
			return err
		}
	}
	return nil
}

// MarkGroupLeft records that the account is no longer in a group.
func (s *MessageStore) MarkGroupLeft(jid string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, err := s.db.Exec("UPDATE group_cache SET own_role = '' WHERE jid = ?", jid)
	return err
}

// SetGroupCommunity links a cached group to a community, or unlinks it when
// communityJID is empty.
func (s *MessageStore) SetGroupCommunity(groupJID, communityJID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, err := s.db.Exec("UPDATE group_cache SET community_jid = ? WHERE jid = ?", communityJID, groupJID)
	return err
}

// RemoveCommunity forgets a deactivated community; its groups stay as normal
// groups.
func (s *MessageStore) RemoveCommunity(jid string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, err := s.db.Exec("UPDATE group_cache SET community_jid = '' WHERE community_jid = ?", jid); err != nil {
		return err
	}
	_, err := s.db.Exec("DELETE FROM group_cache WHERE jid = ? AND is_community = 1", jid)
	return err
}

// EnsureGroupChat adds a chat row for a group that has no messages yet, so a
// group that was just created or joined shows up in the chat list.
func (s *MessageStore) EnsureGroupChat(jid, name string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.ensureGroupChatLocked(jid, name, time.Now().UnixMilli())
}

func (s *MessageStore) ensureGroupChatLocked(jid, name string, lastTime int64) error {
	_, err := s.db.Exec(`
		INSERT INTO chats (id, name, avatar, last_msg, last_time, is_active, is_group, updated_at)
		VALUES (?, ?, '', '', ?, 1, 1, ?)
		ON CONFLICT(id) DO NOTHING
	`, jid, name, lastTime, time.Now().Unix())
	return err
}

// ListCommunities returns the communities the account is in with their cached
// groups, the announcement group first.
func (s *MessageStore) ListCommunities() ([]Community, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	rows, err := s.db.Query(`
		SELECT p.jid, ifnull(p.name,''), ifnull(p.description,''), ifnull(p.own_role,''),
		       g.jid, ifnull(g.name,''), ifnull(g.is_announcement,0), ifnull(g.announce,0), ifnull(g.own_role,''),
		       json_array_length(ifnull(g.participants,'[]'))
		FROM group_cache p
		LEFT JOIN group_cache g ON g.community_jid = p.jid
		WHERE p.is_community = 1
		  AND (ifnull(p.own_role,'') <> '' OR ifnull(g.own_role,'') <> '')
		ORDER BY p.name COLLATE NOCASE, p.jid, g.is_announcement DESC, g.name COLLATE NOCASE
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	communities := []Community{}
	for rows.Next() {
		var c Community
		var jid, name, role sql.NullString
		var announcement, announce, count sql.NullInt64
		if err := rows.Scan(&c.JID, &c.Name, &c.Description, &c.OwnRole, &jid, &name, &announcement, &announce, &role, &count); err != nil {
			return nil, err
		}
		if n := len(communities); n == 0 || communities[n-1].JID != c.JID {
			c.Groups = []CommunityGroup{}
			communities = append(communities, c)
		}
		if !jid.Valid {
			continue
		}
		cur := &communities[len(communities)-1]
		if announcement.Int64 == 1 {
			cur.AnnouncementJID = jid.String
		}
		cur.Groups = append(cur.Groups, CommunityGroup{
			JID:              jid.String,
			Name:             name.String,
			IsAnnouncement:   announcement.Int64 == 1,
			Joined:           role.String != "",
			ReadOnly:         readOnlyRole(announce.Int64 == 1, role.String),
			ParticipantCount: int(count.Int64),
		})
	}
	return communities, rows.Err()
}

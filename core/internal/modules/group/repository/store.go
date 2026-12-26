package repository

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	groupmodel "wa-bot/internal/modules/group/model"
	"wa-bot/internal/platform/database"
	"wa-bot/internal/platform/msgstore"
)

type GroupCache = groupmodel.GroupCache
type GroupParticipantInfo = groupmodel.GroupParticipantInfo
type GroupKind = groupmodel.GroupKind

const groupCacheSelect = `
	SELECT jid, ifnull(name,''), ifnull(description,''), ifnull(owner,''), locked, announce, join_approval, ifnull(member_add_mode,''), ifnull(own_role,''), participants, ifnull(updated_at,0),
	       ifnull(is_community,0), ifnull(is_announcement,0), ifnull(community_jid,'')
	FROM group_cache`

type Store struct {
	ms *msgstore.Store
}

func NewStore(ms *msgstore.Store) *Store {
	return &Store{ms: ms}
}

func ReadOnlyRole(announce bool, ownRole string) bool {
	return announce && ownRole == "member"
}

func (s *Store) SaveGroupCache(g *GroupCache) error {
	s.ms.Lock()
	defer s.ms.Unlock()
	return s.SaveGroupCacheLocked(g)
}

func (s *Store) SaveGroupCacheLocked(g *GroupCache) error {
	db := s.ms.DB()
	participants := g.Participants
	if participants == nil {
		participants = []GroupParticipantInfo{}
	}
	for i := range participants {
		if participants[i].Name == "" {
			var name string
			_ = db.QueryRow("SELECT name FROM contacts WHERE jid = ?", participants[i].JID).Scan(&name)
			if name == "" {
				_ = db.QueryRow(`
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

	_, err = db.Exec(`
		INSERT OR REPLACE INTO group_cache (jid, name, description, owner, locked, announce, join_approval, member_add_mode, own_role, participants, updated_at, is_community, is_announcement, community_jid)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`, g.JID, g.Name, g.Description, g.Owner,
		database.BoolInt(g.Locked), database.BoolInt(g.Announce), database.BoolInt(g.JoinApproval),
		g.MemberAddMode, g.OwnRole, string(raw), time.Now().UnixMilli(),
		database.BoolInt(g.IsCommunity), database.BoolInt(g.IsAnnouncement), g.CommunityJID)
	if err != nil {
		return err
	}
	if g.Name != "" {
		_, _ = db.Exec("UPDATE chats SET name = ?, updated_at = ? WHERE id = ?", g.Name, time.Now().Unix(), g.JID)
	}
	return nil
}

func (s *Store) GetGroupCache(jid string) (*GroupCache, error) {
	s.ms.RLock()
	defer s.ms.RUnlock()

	g, err := scanGroupCache(s.ms.DB().QueryRow(groupCacheSelect+" WHERE jid = ?", jid))
	if err != nil {
		if err == sql.ErrNoRows {
			return nil, fmt.Errorf("group cache miss for %s", jid)
		}
		return nil, err
	}
	return g, nil
}

func (s *Store) GetGroupKind(jid string) GroupKind {
	if !strings.HasSuffix(jid, "@g.us") {
		return GroupKind{}
	}
	s.ms.RLock()
	defer s.ms.RUnlock()

	var kind GroupKind
	var community, announcement, announce int
	var role string
	err := s.ms.DB().QueryRow(`
		SELECT ifnull(is_community,0), ifnull(is_announcement,0), ifnull(announce,0), ifnull(own_role,''),
		       ifnull((SELECT a.jid FROM group_cache a WHERE a.community_jid = g.jid AND a.is_announcement = 1 LIMIT 1), '')
		FROM group_cache g WHERE g.jid = ?
	`, jid).Scan(&community, &announcement, &announce, &role, &kind.AnnouncementJID)
	if err != nil {
		return GroupKind{}
	}
	kind.IsCommunity = community == 1
	kind.IsAnnouncement = announcement == 1
	kind.ReadOnly = ReadOnlyRole(announce == 1, role)
	return kind
}

func (s *Store) AnnouncementTarget(chatID string) string {
	if kind := s.GetGroupKind(chatID); kind.IsCommunity && kind.AnnouncementJID != "" {
		return kind.AnnouncementJID
	}
	return chatID
}

func (s *Store) MarkGroupLeft(jid string) error {
	s.ms.Lock()
	defer s.ms.Unlock()
	_, err := s.ms.DB().Exec("UPDATE group_cache SET own_role = '' WHERE jid = ?", jid)
	return err
}

func (s *Store) EnsureGroupChat(jid, name string) error {
	s.ms.Lock()
	defer s.ms.Unlock()
	return s.EnsureGroupChatLocked(jid, name, time.Now().UnixMilli())
}

func (s *Store) EnsureGroupChatLocked(jid, name string, lastTime int64) error {
	_, err := s.ms.DB().Exec(`
		INSERT INTO chats (id, name, avatar, last_msg, last_time, is_active, is_group, updated_at)
		VALUES (?, ?, '', '', ?, 1, 1, ?)
		ON CONFLICT(id) DO NOTHING
	`, jid, name, lastTime, time.Now().Unix())
	return err
}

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

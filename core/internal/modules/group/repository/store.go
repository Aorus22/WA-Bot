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
	db := s.ms.DB().Cur()
	if err := ResolveParticipantNames(db, []*GroupCache{g}); err != nil {
		return err
	}
	s.ms.Lock()
	defer s.ms.Unlock()
	if db != s.ms.DB().Cur() {
		return fmt.Errorf("account changed while resolving group participants")
	}
	return s.SaveGroupCacheLocked(g)
}

// ResolveParticipantNames runs without the shared store lock. Pin the account
// handle so a switch cannot mix names from two different databases.
func ResolveParticipantNames(db *sql.DB, groups []*GroupCache) error {
	names := make(map[string]string)
	var ids []any
	for _, g := range groups {
		for _, p := range g.Participants {
			if _, seen := names[p.JID]; !seen && p.Name == "" && p.JID != "" {
				names[p.JID] = ""
				ids = append(ids, p.JID)
			}
		}
	}
	for len(ids) > 0 {
		n := min(len(ids), 400)
		rows, err := db.Query(`WITH wanted(jid) AS (VALUES `+strings.Repeat("(?),", n-1)+`(?))
			SELECT w.jid, COALESCE(NULLIF(c.name, ''), (
				SELECT sender_name FROM messages INDEXED BY idx_messages_sender_timestamp
				WHERE sender_id IN (w.jid,
					(SELECT lid FROM lid_mapping WHERE pn_jid = w.jid),
					(SELECT pn_jid FROM lid_mapping WHERE lid = w.jid))
				AND trim(ifnull(sender_name, '')) <> ''
				ORDER BY timestamp DESC, rowid DESC LIMIT 1
			), '')
			FROM wanted w LEFT JOIN contacts c ON c.jid = w.jid`, ids[:n]...)
		if err != nil {
			return fmt.Errorf("resolve group names: %w", err)
		}
		for rows.Next() {
			var id, name string
			if err := rows.Scan(&id, &name); err != nil {
				rows.Close()
				return err
			}
			names[id] = name
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		ids = ids[n:]
	}
	for _, g := range groups {
		for i, p := range g.Participants {
			if p.Name == "" {
				g.Participants[i].Name = names[p.JID]
			}
		}
	}
	return nil
}

// SaveGroupCacheLocked persists a group with resolved participant names.
func (s *Store) SaveGroupCacheLocked(g *GroupCache) error {
	db := s.ms.DB()
	participants := g.Participants
	if participants == nil {
		participants = []GroupParticipantInfo{}
	}
	raw, err := json.Marshal(participants)
	if err != nil {
		return err
	}

	_, err = db.Exec(`
		INSERT INTO group_cache (jid, name, description, owner, locked, announce, join_approval, member_add_mode, own_role, participants, updated_at, is_community, is_announcement, community_jid)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	ON CONFLICT(jid) DO UPDATE SET
		name=excluded.name, description=excluded.description, owner=excluded.owner,
		locked=excluded.locked, announce=excluded.announce, join_approval=excluded.join_approval,
		member_add_mode=excluded.member_add_mode, own_role=excluded.own_role,
		participants=excluded.participants, updated_at=excluded.updated_at,
		is_community=excluded.is_community, is_announcement=excluded.is_announcement,
		community_jid=excluded.community_jid
	WHERE (name, description, owner, locked, announce, join_approval, member_add_mode,
		own_role, participants, is_community, is_announcement, community_jid)
	IS NOT (excluded.name, excluded.description, excluded.owner, excluded.locked,
		excluded.announce, excluded.join_approval, excluded.member_add_mode, excluded.own_role,
		excluded.participants, excluded.is_community, excluded.is_announcement, excluded.community_jid)
	`, g.JID, g.Name, g.Description, g.Owner,
		database.BoolInt(g.Locked), database.BoolInt(g.Announce), database.BoolInt(g.JoinApproval),
		g.MemberAddMode, g.OwnRole, string(raw), time.Now().UnixMilli(),
		database.BoolInt(g.IsCommunity), database.BoolInt(g.IsAnnouncement), g.CommunityJID)
	if err != nil {
		return err
	}
	if g.Name != "" {
		_, err = db.Exec("UPDATE chats SET name = ?, updated_at = ? WHERE id = ? AND name IS NOT ?", g.Name, time.Now().Unix(), g.JID, g.Name)
		return err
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

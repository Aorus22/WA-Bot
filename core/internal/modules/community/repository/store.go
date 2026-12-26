package repository

import (
	"database/sql"

	"wa-bot/internal/modules/community/model"
	groupmodel "wa-bot/internal/modules/group/model"
	grouprepo "wa-bot/internal/modules/group/repository"
	"wa-bot/internal/platform/msgstore"
)

type Store struct {
	ms     *msgstore.Store
	groups *grouprepo.Store
}

func NewStore(ms *msgstore.Store, groups *grouprepo.Store) *Store {
	return &Store{ms: ms, groups: groups}
}

func (s *Store) SaveJoinedGroups(groups []*groupmodel.GroupCache) error {
	s.ms.Lock()
	defer s.ms.Unlock()

	db := s.ms.DB()
	joined := make(map[string]bool, len(groups))
	for _, g := range groups {
		joined[g.JID] = true
		if err := s.groups.SaveGroupCacheLocked(g); err != nil {
			return err
		}
		if g.CommunityJID != "" && !g.IsCommunity {
			if err := s.groups.EnsureGroupChatLocked(g.JID, g.Name, 0); err != nil {
				return err
			}
		}
	}
	rows, err := db.Query("SELECT jid FROM group_cache WHERE ifnull(own_role,'') <> ''")
	if err != nil {
		return err
	}
	var left []string
	for rows.Next() {
		var jid string
		if err := rows.Scan(&jid); err != nil {
			_ = rows.Close()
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
		if _, err := db.Exec("UPDATE group_cache SET own_role = '' WHERE jid = ?", jid); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) SetGroupCommunity(groupJID, communityJID string) error {
	s.ms.Lock()
	defer s.ms.Unlock()
	_, err := s.ms.DB().Exec("UPDATE group_cache SET community_jid = ? WHERE jid = ?", communityJID, groupJID)
	return err
}

func (s *Store) RemoveCommunity(jid string) error {
	s.ms.Lock()
	defer s.ms.Unlock()
	db := s.ms.DB()
	if _, err := db.Exec("UPDATE group_cache SET community_jid = '' WHERE community_jid = ?", jid); err != nil {
		return err
	}
	_, err := db.Exec("DELETE FROM group_cache WHERE jid = ? AND is_community = 1", jid)
	return err
}

func (s *Store) ListCommunities() ([]model.Community, error) {
	s.ms.RLock()
	defer s.ms.RUnlock()

	rows, err := s.ms.DB().Query(`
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

	communities := []model.Community{}
	for rows.Next() {
		var c model.Community
		var jid, name, role sql.NullString
		var announcement, announce, count sql.NullInt64
		if err := rows.Scan(&c.JID, &c.Name, &c.Description, &c.OwnRole, &jid, &name, &announcement, &announce, &role, &count); err != nil {
			return nil, err
		}
		if n := len(communities); n == 0 || communities[n-1].JID != c.JID {
			c.Groups = []model.CommunityGroup{}
			communities = append(communities, c)
		}
		if !jid.Valid {
			continue
		}
		cur := &communities[len(communities)-1]
		if announcement.Int64 == 1 {
			cur.AnnouncementJID = jid.String
		}
		cur.Groups = append(cur.Groups, model.CommunityGroup{
			JID:              jid.String,
			Name:             name.String,
			IsAnnouncement:   announcement.Int64 == 1,
			Joined:           role.String != "",
			ReadOnly:         grouprepo.ReadOnlyRole(announce.Int64 == 1, role.String),
			ParticipantCount: int(count.Int64),
		})
	}
	return communities, rows.Err()
}

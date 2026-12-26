package repository

import (
	"database/sql"
	"time"

	"wa-bot/internal/modules/status/model"
	"wa-bot/internal/platform/database"
	"wa-bot/internal/platform/msgstore"
)

type Store struct {
	ms *msgstore.Store
}

func NewStore(ms *msgstore.Store) *Store {
	return &Store{ms: ms}
}

func (s *Store) SaveStatus(e *model.StatusEntry, rawProto []byte) error {
	s.ms.Lock()
	defer s.ms.Unlock()
	_, err := s.ms.DB().Exec(`
		INSERT OR REPLACE INTO statuses (id, sender, content, media_url, msg_type, timestamp, expires_at, viewed, raw_proto)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
	`, e.ID, e.Sender, e.Content, e.MediaURL, e.Type, e.Timestamp, e.ExpiresAt, database.BoolInt(e.Viewed), rawProto)
	return err
}

func (s *Store) GetStatusGroups(ownJID string) []model.StatusGroup {
	s.ms.RLock()
	defer s.ms.RUnlock()

	rows, err := s.ms.DB().Query(`
		SELECT id, sender, ifnull(content,''), ifnull(media_url,''), msg_type, timestamp, expires_at, viewed
		FROM statuses
		WHERE expires_at > ?
		ORDER BY timestamp ASC
	`, time.Now().UnixMilli())
	if err != nil {
		return nil
	}
	defer rows.Close()

	bySender := map[string]*model.StatusGroup{}
	order := []string{}
	for rows.Next() {
		var e model.StatusEntry
		var viewed int
		if err := rows.Scan(&e.ID, &e.Sender, &e.Content, &e.MediaURL, &e.Type, &e.Timestamp, &e.ExpiresAt, &viewed); err != nil {
			continue
		}
		e.Viewed = viewed == 1
		group, ok := bySender[e.Sender]
		if !ok {
			group = &model.StatusGroup{Sender: e.Sender}
			bySender[e.Sender] = group
			order = append(order, e.Sender)
		}
		group.Statuses = append(group.Statuses, e)
		if !e.Viewed {
			group.AllViewed = false
		}
		if e.Timestamp > group.LatestTime {
			group.LatestTime = e.Timestamp
		}
	}

	out := make([]model.StatusGroup, 0, len(order))
	if own, ok := bySender[ownJID]; ok {
		own.Name = "Status Saya"
		out = append(out, *own)
	}
	for _, sender := range order {
		if sender == ownJID {
			continue
		}
		group := bySender[sender]
		var name, avatar string
		_ = s.ms.DB().QueryRow("SELECT ifnull(name,''), ifnull(avatar,'') FROM contacts WHERE jid = ?", sender).Scan(&name, &avatar)
		group.Name = name
		group.Avatar = avatar
		group.AllViewed = len(group.Statuses) > 0
		for _, st := range group.Statuses {
			if !st.Viewed {
				group.AllViewed = false
			}
		}
		out = append(out, *group)
	}
	sortStatusGroups(out)
	return out
}

func sortStatusGroups(groups []model.StatusGroup) {
	for i := 1; i < len(groups); i++ {
		for j := i; j > 0; j-- {
			a, b := groups[j-1], groups[j]
			aUnseen := !b.AllViewed && a.AllViewed
			swap := false
			if a.Sender == "me" || (a.Name == "Status Saya") {
				swap = false
			} else if aUnseen {
				swap = true
			} else if a.AllViewed == b.AllViewed && a.LatestTime < b.LatestTime {
				swap = true
			}
			if !swap {
				break
			}
			groups[j-1], groups[j] = groups[j], groups[j-1]
		}
	}
}

func (s *Store) MarkStatusViewed(id string) error {
	s.ms.Lock()
	defer s.ms.Unlock()
	_, err := s.ms.DB().Exec("UPDATE statuses SET viewed = 1 WHERE id = ?", id)
	return err
}

func (s *Store) GetStatusByID(id string) (*model.StatusEntry, error) {
	s.ms.RLock()
	defer s.ms.RUnlock()
	var e model.StatusEntry
	var viewed int
	err := s.ms.DB().QueryRow(`
		SELECT id, sender, ifnull(content,''), ifnull(media_url,''), msg_type, timestamp, expires_at, viewed
		FROM statuses WHERE id = ?
	`, id).Scan(&e.ID, &e.Sender, &e.Content, &e.MediaURL, &e.Type, &e.Timestamp, &e.ExpiresAt, &viewed)
	if err != nil {
		return nil, err
	}
	e.Viewed = viewed == 1
	return &e, nil
}

func (s *Store) GetStatusRawProto(id string) ([]byte, error) {
	s.ms.RLock()
	defer s.ms.RUnlock()
	var raw []byte
	err := s.ms.DB().QueryRow("SELECT raw_proto FROM statuses WHERE id = ?", id).Scan(&raw)
	if err == sql.ErrNoRows {
		return nil, err
	}
	return raw, err
}

func (s *Store) ExpireStatuses() int64 {
	s.ms.Lock()
	defer s.ms.Unlock()
	res, err := s.ms.DB().Exec("DELETE FROM statuses WHERE expires_at <= ?", time.Now().UnixMilli())
	if err != nil {
		return 0
	}
	n, _ := res.RowsAffected()
	return n
}

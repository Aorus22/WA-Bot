package repository

import (
	"context"
	"database/sql"
	"encoding/json"

	"wa-bot/internal/modules/call/model"
	"wa-bot/internal/platform/database"
)

// HistoryFilter filters call log queries.
type HistoryFilter struct {
	Limit     int
	Before    *int64
	Direction string
	Type      string
	Status    string
	Target    string
}

type Repository interface {
	CreateCallLog(ctx context.Context, log *model.CallLog) error
	UpdateCallStatus(ctx context.Context, id string, status model.CallStatus, answeredAt *int64, endedAt *int64, durationMS *int64, meowCallID string) error
	GetCallLog(ctx context.Context, id string) (*model.CallLog, error)
	GetCallHistory(ctx context.Context, opts HistoryFilter) ([]*model.CallLog, error)
	MarkInterruptedCalls(ctx context.Context) (int64, error)
}

type Store struct {
	app *database.AppDB
}

func NewStore(app *database.AppDB) *Store {
	return &Store{app: app}
}

func (s *Store) CreateCallLog(ctx context.Context, log *model.CallLog) error {
	s.app.Lock()
	defer s.app.Unlock()

	participants, err := json.Marshal(log.Participants)
	if err != nil {
		return err
	}
	_, err = s.app.DB().ExecContext(ctx,
		`INSERT INTO call_logs (id, meow_call_id, direction, call_type, target, group_jid, participants, source, media_mode, status, error_message, api_key_id, started_at, answered_at, ended_at, duration_ms, created_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		log.ID, log.MeowCallID, log.Direction, log.CallType, log.Target, log.GroupJID, string(participants), log.Source, log.MediaMode, log.Status, log.ErrorMessage, log.APIKeyID, log.StartedAt, log.AnsweredAt, log.EndedAt, log.DurationMS, log.CreatedAt)
	return err
}

func (s *Store) UpdateCallStatus(ctx context.Context, id string, status model.CallStatus, answeredAt *int64, endedAt *int64, durationMS *int64, meowCallID string) error {
	s.app.Lock()
	defer s.app.Unlock()

	_, err := s.app.DB().ExecContext(ctx,
		`UPDATE call_logs SET status = ?, answered_at = COALESCE(?, answered_at), ended_at = COALESCE(?, ended_at), duration_ms = COALESCE(?, duration_ms), meow_call_id = CASE WHEN ? = '' THEN meow_call_id ELSE ? END WHERE id = ?`,
		status, answeredAt, endedAt, durationMS, meowCallID, meowCallID, id)
	return err
}

func (s *Store) GetCallLog(ctx context.Context, id string) (*model.CallLog, error) {
	s.app.RLock()
	defer s.app.RUnlock()

	var l model.CallLog
	var participants string
	err := s.app.DB().QueryRowContext(ctx,
		`SELECT id, meow_call_id, direction, call_type, target, group_jid, participants, source, media_mode, status, error_message, api_key_id, started_at, answered_at, ended_at, duration_ms, created_at FROM call_logs WHERE id = ?`, id).
		Scan(&l.ID, &l.MeowCallID, &l.Direction, &l.CallType, &l.Target, &l.GroupJID, &participants, &l.Source, &l.MediaMode, &l.Status, &l.ErrorMessage, &l.APIKeyID, &l.StartedAt, &l.AnsweredAt, &l.EndedAt, &l.DurationMS, &l.CreatedAt)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	_ = json.Unmarshal([]byte(participants), &l.Participants)
	if l.Participants == nil {
		l.Participants = []string{}
	}
	return &l, nil
}

func (s *Store) GetCallHistory(ctx context.Context, opts HistoryFilter) ([]*model.CallLog, error) {
	s.app.RLock()
	defer s.app.RUnlock()

	query := `SELECT id, meow_call_id, direction, call_type, target, group_jid, participants, source, media_mode, status, error_message, api_key_id, started_at, answered_at, ended_at, duration_ms, created_at FROM call_logs WHERE 1=1`
	var args []interface{}
	if opts.Before != nil {
		query += ` AND started_at < ?`
		args = append(args, *opts.Before)
	}
	if opts.Direction != "" {
		query += ` AND direction = ?`
		args = append(args, opts.Direction)
	}
	if opts.Type != "" {
		query += ` AND call_type = ?`
		args = append(args, opts.Type)
	}
	if opts.Status != "" {
		query += ` AND status = ?`
		args = append(args, opts.Status)
	}
	if opts.Target != "" {
		query += ` AND target = ?`
		args = append(args, opts.Target)
	}
	query += ` ORDER BY started_at DESC`
	limit := opts.Limit
	if limit <= 0 {
		limit = 50
	}
	query += ` LIMIT ?`
	args = append(args, limit)

	rows, err := s.app.DB().QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var logs []*model.CallLog
	for rows.Next() {
		var l model.CallLog
		var participants string
		if err := rows.Scan(&l.ID, &l.MeowCallID, &l.Direction, &l.CallType, &l.Target, &l.GroupJID, &participants, &l.Source, &l.MediaMode, &l.Status, &l.ErrorMessage, &l.APIKeyID, &l.StartedAt, &l.AnsweredAt, &l.EndedAt, &l.DurationMS, &l.CreatedAt); err != nil {
			return nil, err
		}
		_ = json.Unmarshal([]byte(participants), &l.Participants)
		if l.Participants == nil {
			l.Participants = []string{}
		}
		logs = append(logs, &l)
	}
	return logs, nil
}

func (s *Store) MarkInterruptedCalls(ctx context.Context) (int64, error) {
	s.app.Lock()
	defer s.app.Unlock()
	res, err := s.app.DB().ExecContext(ctx,
		`UPDATE call_logs SET status = 'interrupted' WHERE status IN ('preparing', 'initiating', 'ringing', 'connecting', 'connected', 'ending') AND ended_at IS NULL`)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

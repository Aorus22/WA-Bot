package repository

import (
	"context"
	"database/sql"
	"time"

	"wa-bot/internal/modules/webhook/model"
	"wa-bot/internal/platform/database"
)

type Repository interface {
	GetAllWebhooks(ctx context.Context) ([]*model.Webhook, error)
	GetWebhookByID(ctx context.Context, id string) (*model.Webhook, error)
	GetWebhookByPath(ctx context.Context, path string) (*model.Webhook, error)
	CreateWebhook(ctx context.Context, w *model.Webhook) error
	UpdateWebhook(ctx context.Context, w *model.Webhook) error
	DeleteWebhook(ctx context.Context, id string) error
	DeleteAllWebhooks(ctx context.Context) error
}

type LogRepository interface {
	CreateWebhookLog(ctx context.Context, log *model.WebhookLog) error
	GetAllWebhookLogs(ctx context.Context, webhookID string, limit int, offset int) ([]*model.WebhookLog, error)
	GetWebhookLogCount(ctx context.Context, webhookID string) (int, error)
	DeleteAllWebhookLogs(ctx context.Context) error
}

type Store struct {
	app *database.AppDB
}

func NewStore(app *database.AppDB) *Store {
	return &Store{app: app}
}

func (s *Store) GetAllWebhooks(ctx context.Context) ([]*model.Webhook, error) {
	s.app.RLock()
	defer s.app.RUnlock()

	rows, err := s.app.DB().QueryContext(ctx,
		`SELECT id, name, path, script, description, secret, is_active, created_at, updated_at FROM webhooks ORDER BY created_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var webhooks []*model.Webhook
	for rows.Next() {
		var w model.Webhook
		var isActive int
		var createdAt, updatedAt int64
		if err := rows.Scan(&w.ID, &w.Name, &w.Path, &w.Script, &w.Description, &w.Secret, &isActive, &createdAt, &updatedAt); err != nil {
			return nil, err
		}
		w.IsActive = isActive == 1
		w.CreatedAt = time.Unix(createdAt, 0)
		w.UpdatedAt = time.Unix(updatedAt, 0)
		webhooks = append(webhooks, &w)
	}
	return webhooks, nil
}

func (s *Store) GetWebhookByID(ctx context.Context, id string) (*model.Webhook, error) {
	return s.getOne(ctx, `SELECT id, name, path, script, description, secret, is_active, created_at, updated_at FROM webhooks WHERE id = ?`, id)
}

func (s *Store) GetWebhookByPath(ctx context.Context, path string) (*model.Webhook, error) {
	return s.getOne(ctx, `SELECT id, name, path, script, description, secret, is_active, created_at, updated_at FROM webhooks WHERE path = ?`, path)
}

func (s *Store) getOne(ctx context.Context, query, arg string) (*model.Webhook, error) {
	s.app.RLock()
	defer s.app.RUnlock()

	var w model.Webhook
	var isActive int
	var createdAt, updatedAt int64
	err := s.app.DB().QueryRowContext(ctx, query, arg).Scan(&w.ID, &w.Name, &w.Path, &w.Script, &w.Description, &w.Secret, &isActive, &createdAt, &updatedAt)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	w.IsActive = isActive == 1
	w.CreatedAt = time.Unix(createdAt, 0)
	w.UpdatedAt = time.Unix(updatedAt, 0)
	return &w, nil
}

func (s *Store) CreateWebhook(ctx context.Context, w *model.Webhook) error {
	s.app.Lock()
	defer s.app.Unlock()

	now := time.Now().Unix()
	isActive := 0
	if w.IsActive {
		isActive = 1
	}
	_, err := s.app.DB().ExecContext(ctx,
		`INSERT INTO webhooks (id, name, path, script, description, secret, is_active, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		w.ID, w.Name, w.Path, w.Script, w.Description, w.Secret, isActive, now, now)
	return err
}

func (s *Store) UpdateWebhook(ctx context.Context, w *model.Webhook) error {
	s.app.Lock()
	defer s.app.Unlock()

	isActive := 0
	if w.IsActive {
		isActive = 1
	}
	_, err := s.app.DB().ExecContext(ctx,
		`UPDATE webhooks SET name = ?, path = ?, script = ?, description = ?, secret = ?, is_active = ?, updated_at = ? WHERE id = ?`,
		w.Name, w.Path, w.Script, w.Description, w.Secret, isActive, time.Now().Unix(), w.ID)
	return err
}

func (s *Store) DeleteWebhook(ctx context.Context, id string) error {
	s.app.Lock()
	defer s.app.Unlock()
	_, err := s.app.DB().ExecContext(ctx, `DELETE FROM webhooks WHERE id = ?`, id)
	return err
}

func (s *Store) DeleteAllWebhooks(ctx context.Context) error {
	s.app.Lock()
	defer s.app.Unlock()
	_, err := s.app.DB().ExecContext(ctx, `DELETE FROM webhooks`)
	return err
}

func (s *Store) CreateWebhookLog(ctx context.Context, log *model.WebhookLog) error {
	s.app.Lock()
	defer s.app.Unlock()
	_, err := s.app.DB().ExecContext(ctx,
		`INSERT INTO webhook_logs (id, webhook_id, webhook_path, source_ip, method, headers, body, query_params, status_code, created_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		log.ID, log.WebhookID, log.WebhookPath, log.SourceIP, log.Method, log.Headers, log.Body, log.QueryParams, log.StatusCode, log.CreatedAt)
	return err
}

func (s *Store) GetAllWebhookLogs(ctx context.Context, webhookID string, limit int, offset int) ([]*model.WebhookLog, error) {
	s.app.RLock()
	defer s.app.RUnlock()

	var rows *sql.Rows
	var err error
	if webhookID != "" {
		rows, err = s.app.DB().QueryContext(ctx,
			`SELECT id, webhook_id, webhook_path, source_ip, method, headers, body, query_params, status_code, created_at FROM webhook_logs WHERE webhook_id = ? ORDER BY created_at DESC LIMIT ? OFFSET ?`,
			webhookID, limit, offset)
	} else {
		rows, err = s.app.DB().QueryContext(ctx,
			`SELECT id, webhook_id, webhook_path, source_ip, method, headers, body, query_params, status_code, created_at FROM webhook_logs ORDER BY created_at DESC LIMIT ? OFFSET ?`,
			limit, offset)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var logs []*model.WebhookLog
	for rows.Next() {
		var l model.WebhookLog
		if err := rows.Scan(&l.ID, &l.WebhookID, &l.WebhookPath, &l.SourceIP, &l.Method, &l.Headers, &l.Body, &l.QueryParams, &l.StatusCode, &l.CreatedAt); err != nil {
			return nil, err
		}
		logs = append(logs, &l)
	}
	return logs, nil
}

func (s *Store) GetWebhookLogCount(ctx context.Context, webhookID string) (int, error) {
	s.app.RLock()
	defer s.app.RUnlock()

	var row *sql.Row
	if webhookID != "" {
		row = s.app.DB().QueryRowContext(ctx, `SELECT COUNT(*) FROM webhook_logs WHERE webhook_id = ?`, webhookID)
	} else {
		row = s.app.DB().QueryRowContext(ctx, `SELECT COUNT(*) FROM webhook_logs`)
	}
	var count int
	if err := row.Scan(&count); err != nil {
		return 0, err
	}
	return count, nil
}

func (s *Store) DeleteAllWebhookLogs(ctx context.Context) error {
	s.app.Lock()
	defer s.app.Unlock()
	_, err := s.app.DB().ExecContext(ctx, `DELETE FROM webhook_logs`)
	return err
}

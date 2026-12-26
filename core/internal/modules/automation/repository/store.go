package repository

import (
	"context"
	"database/sql"
	"time"

	"wa-bot/internal/modules/automation/model"
	"wa-bot/internal/platform/database"
)

type Repository interface {
	GetAll(ctx context.Context) ([]*model.Trigger, error)
	GetByID(ctx context.Context, id string) (*model.Trigger, error)
	Create(ctx context.Context, t *model.Trigger) error
	Update(ctx context.Context, t *model.Trigger) error
	Delete(ctx context.Context, id string) error
	DeleteAll(ctx context.Context) error
}

type Store struct {
	app *database.AppDB
}

func NewStore(app *database.AppDB) *Store {
	return &Store{app: app}
}

func (s *Store) GetAll(ctx context.Context) ([]*model.Trigger, error) {
	s.app.RLock()
	defer s.app.RUnlock()

	query := `
		SELECT id, name, pattern, script, description, priority, is_active, created_at, updated_at
		FROM triggers
		ORDER BY
			(CASE
				WHEN priority > 0 THEN 1
				WHEN priority = 0 THEN 2
				ELSE 3
			END) ASC,
			priority ASC,
			created_at DESC`
	rows, err := s.app.DB().QueryContext(ctx, query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var triggers []*model.Trigger
	for rows.Next() {
		var t model.Trigger
		var isActive int
		var createdAt, updatedAt int64
		if err := rows.Scan(&t.ID, &t.Name, &t.Pattern, &t.Script, &t.Description, &t.Priority, &isActive, &createdAt, &updatedAt); err != nil {
			return nil, err
		}
		t.IsActive = isActive == 1
		t.CreatedAt = time.Unix(createdAt, 0)
		t.UpdatedAt = time.Unix(updatedAt, 0)
		triggers = append(triggers, &t)
	}
	return triggers, nil
}

func (s *Store) GetByID(ctx context.Context, id string) (*model.Trigger, error) {
	s.app.RLock()
	defer s.app.RUnlock()

	query := `SELECT id, name, pattern, script, description, priority, is_active, created_at, updated_at FROM triggers WHERE id = ?`
	var t model.Trigger
	var isActive int
	var createdAt, updatedAt int64
	err := s.app.DB().QueryRowContext(ctx, query, id).Scan(&t.ID, &t.Name, &t.Pattern, &t.Script, &t.Description, &t.Priority, &isActive, &createdAt, &updatedAt)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	t.IsActive = isActive == 1
	t.CreatedAt = time.Unix(createdAt, 0)
	t.UpdatedAt = time.Unix(updatedAt, 0)
	return &t, nil
}

func (s *Store) Create(ctx context.Context, t *model.Trigger) error {
	s.app.Lock()
	defer s.app.Unlock()

	now := time.Now().Unix()
	isActive := 0
	if t.IsActive {
		isActive = 1
	}
	_, err := s.app.DB().ExecContext(ctx,
		`INSERT INTO triggers (id, name, pattern, script, description, priority, is_active, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		t.ID, t.Name, t.Pattern, t.Script, t.Description, t.Priority, isActive, now, now)
	return err
}

func (s *Store) Update(ctx context.Context, t *model.Trigger) error {
	s.app.Lock()
	defer s.app.Unlock()

	isActive := 0
	if t.IsActive {
		isActive = 1
	}
	_, err := s.app.DB().ExecContext(ctx,
		`UPDATE triggers SET name = ?, pattern = ?, script = ?, description = ?, priority = ?, is_active = ?, updated_at = ? WHERE id = ?`,
		t.Name, t.Pattern, t.Script, t.Description, t.Priority, isActive, time.Now().Unix(), t.ID)
	return err
}

func (s *Store) Delete(ctx context.Context, id string) error {
	s.app.Lock()
	defer s.app.Unlock()
	_, err := s.app.DB().ExecContext(ctx, `DELETE FROM triggers WHERE id = ?`, id)
	return err
}

func (s *Store) DeleteAll(ctx context.Context) error {
	s.app.Lock()
	defer s.app.Unlock()
	_, err := s.app.DB().ExecContext(ctx, `DELETE FROM triggers`)
	return err
}

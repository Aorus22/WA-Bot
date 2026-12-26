package repository

import (
	"context"
	"database/sql"
	"time"

	"wa-bot/internal/modules/cron/model"
	"wa-bot/internal/platform/database"
)

type Repository interface {
	GetAllCron(ctx context.Context) ([]*model.CronJob, error)
	GetCronByID(ctx context.Context, id string) (*model.CronJob, error)
	CreateCron(ctx context.Context, j *model.CronJob) error
	UpdateCron(ctx context.Context, j *model.CronJob) error
	DeleteCron(ctx context.Context, id string) error
	DeleteAllCron(ctx context.Context) error
}

type Store struct {
	app *database.AppDB
}

func NewStore(app *database.AppDB) *Store {
	return &Store{app: app}
}

func (s *Store) GetAllCron(ctx context.Context) ([]*model.CronJob, error) {
	s.app.RLock()
	defer s.app.RUnlock()

	rows, err := s.app.DB().QueryContext(ctx,
		`SELECT id, name, schedule, script, description, is_active, created_at, updated_at FROM cron_jobs ORDER BY created_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var jobs []*model.CronJob
	for rows.Next() {
		var j model.CronJob
		var isActive int
		var createdAt, updatedAt int64
		if err := rows.Scan(&j.ID, &j.Name, &j.Schedule, &j.Script, &j.Description, &isActive, &createdAt, &updatedAt); err != nil {
			return nil, err
		}
		j.IsActive = isActive == 1
		j.CreatedAt = time.Unix(createdAt, 0)
		j.UpdatedAt = time.Unix(updatedAt, 0)
		jobs = append(jobs, &j)
	}
	return jobs, nil
}

func (s *Store) GetCronByID(ctx context.Context, id string) (*model.CronJob, error) {
	s.app.RLock()
	defer s.app.RUnlock()

	var j model.CronJob
	var isActive int
	var createdAt, updatedAt int64
	err := s.app.DB().QueryRowContext(ctx,
		`SELECT id, name, schedule, script, description, is_active, created_at, updated_at FROM cron_jobs WHERE id = ?`, id).
		Scan(&j.ID, &j.Name, &j.Schedule, &j.Script, &j.Description, &isActive, &createdAt, &updatedAt)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	j.IsActive = isActive == 1
	j.CreatedAt = time.Unix(createdAt, 0)
	j.UpdatedAt = time.Unix(updatedAt, 0)
	return &j, nil
}

func (s *Store) CreateCron(ctx context.Context, j *model.CronJob) error {
	s.app.Lock()
	defer s.app.Unlock()

	now := time.Now().Unix()
	isActive := 0
	if j.IsActive {
		isActive = 1
	}
	_, err := s.app.DB().ExecContext(ctx,
		`INSERT INTO cron_jobs (id, name, schedule, script, description, is_active, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		j.ID, j.Name, j.Schedule, j.Script, j.Description, isActive, now, now)
	return err
}

func (s *Store) UpdateCron(ctx context.Context, j *model.CronJob) error {
	s.app.Lock()
	defer s.app.Unlock()

	isActive := 0
	if j.IsActive {
		isActive = 1
	}
	_, err := s.app.DB().ExecContext(ctx,
		`UPDATE cron_jobs SET name = ?, schedule = ?, script = ?, description = ?, is_active = ?, updated_at = ? WHERE id = ?`,
		j.Name, j.Schedule, j.Script, j.Description, isActive, time.Now().Unix(), j.ID)
	return err
}

func (s *Store) DeleteCron(ctx context.Context, id string) error {
	s.app.Lock()
	defer s.app.Unlock()
	_, err := s.app.DB().ExecContext(ctx, `DELETE FROM cron_jobs WHERE id = ?`, id)
	return err
}

func (s *Store) DeleteAllCron(ctx context.Context) error {
	s.app.Lock()
	defer s.app.Unlock()
	_, err := s.app.DB().ExecContext(ctx, `DELETE FROM cron_jobs`)
	return err
}

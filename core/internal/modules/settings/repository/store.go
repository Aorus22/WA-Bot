package repository

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"wa-bot/internal/platform/database"
)

// Repository reads and writes DB-backed runtime settings.
type Repository interface {
	Get(ctx context.Context, key string) (string, error)
	Set(ctx context.Context, key, value string) error
	List(ctx context.Context) (map[string]string, error)
	Delete(ctx context.Context, key string) error
}

// Store persists key/value settings inside wa-bot-app.db.
type Store struct {
	app *database.AppDB
}

func NewStore(app *database.AppDB) *Store {
	return &Store{app: app}
}

func (s *Store) Get(ctx context.Context, key string) (string, error) {
	s.app.RLock()
	defer s.app.RUnlock()
	var value string
	err := s.app.DB().QueryRowContext(ctx, `SELECT value FROM app_settings WHERE key = ?`, key).Scan(&value)
	if err == sql.ErrNoRows {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	return value, nil
}

func (s *Store) Set(ctx context.Context, key, value string) error {
	s.app.Lock()
	defer s.app.Unlock()
	_, err := s.app.DB().ExecContext(ctx,
		`INSERT INTO app_settings (key, value, updated_at) VALUES (?, ?, ?)
		 ON CONFLICT(key) DO UPDATE SET value = excluded.value, updated_at = excluded.updated_at`,
		key, value, time.Now().UnixMilli())
	return err
}

func (s *Store) List(ctx context.Context) (map[string]string, error) {
	s.app.RLock()
	defer s.app.RUnlock()
	rows, err := s.app.DB().QueryContext(ctx, `SELECT key, value FROM app_settings`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make(map[string]string)
	for rows.Next() {
		var k, v string
		if err := rows.Scan(&k, &v); err != nil {
			return nil, err
		}
		out[k] = v
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

func (s *Store) Delete(ctx context.Context, key string) error {
	s.app.Lock()
	defer s.app.Unlock()
	_, err := s.app.DB().ExecContext(ctx, `DELETE FROM app_settings WHERE key = ?`, key)
	return err
}

// Seed inserts defaults for any missing settings keys without overwriting existing values.
func Seed(ctx context.Context, repo Repository, defaults map[string]string) error {
	for key, value := range defaults {
		if value == "" {
			continue
		}
		existing, err := repo.Get(ctx, key)
		if err != nil {
			return fmt.Errorf("failed to read setting %q: %w", key, err)
		}
		if existing != "" {
			continue
		}
		if err := repo.Set(ctx, key, value); err != nil {
			return fmt.Errorf("failed to seed setting %q: %w", key, err)
		}
		fmt.Printf("[SETTINGS] seeded %s from legacy env\n", key)
	}
	return nil
}

package repository

import (
	"context"
	"database/sql"
	"encoding/json"

	"wa-bot/internal/modules/apikey/model"
	"wa-bot/internal/platform/database"
)

// Repository persists API keys.
type Repository interface {
	CreateAPIKey(ctx context.Context, key *model.APIKey) error
	GetAPIKeys(ctx context.Context) ([]*model.APIKey, error)
	FindAPIKeyByHash(ctx context.Context, hash string) (*model.APIKey, error)
	TouchAPIKey(ctx context.Context, id string, lastUsedAt int64) error
	RevokeAPIKey(ctx context.Context, id string, revokedAt int64) error
	DeleteAPIKey(ctx context.Context, id string) error
}

type Store struct {
	app *database.AppDB
}

func NewStore(app *database.AppDB) *Store {
	return &Store{app: app}
}

func (s *Store) CreateAPIKey(ctx context.Context, key *model.APIKey) error {
	s.app.Lock()
	defer s.app.Unlock()

	scopesJSON, _ := json.Marshal(key.Scopes)
	isActive := 0
	if key.IsActive {
		isActive = 1
	}

	_, err := s.app.DB().ExecContext(ctx,
		`INSERT INTO api_keys (id, name, key_prefix, key_hash, scopes, is_active, created_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?)`,
		key.ID, key.Name, key.Prefix, key.KeyHash, string(scopesJSON), isActive, key.CreatedAt)
	return err
}

func (s *Store) GetAPIKeys(ctx context.Context) ([]*model.APIKey, error) {
	s.app.RLock()
	defer s.app.RUnlock()

	rows, err := s.app.DB().QueryContext(ctx,
		`SELECT id, name, key_prefix, key_hash, scopes, is_active, created_at, last_used_at, revoked_at
		 FROM api_keys ORDER BY created_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var keys []*model.APIKey
	for rows.Next() {
		var k model.APIKey
		var scopesJSON string
		var isActive int
		var lastUsed, revoked sql.NullInt64
		if err := rows.Scan(&k.ID, &k.Name, &k.Prefix, &k.KeyHash, &scopesJSON, &isActive, &k.CreatedAt, &lastUsed, &revoked); err != nil {
			continue
		}
		_ = json.Unmarshal([]byte(scopesJSON), &k.Scopes)
		k.IsActive = isActive == 1
		if lastUsed.Valid {
			v := lastUsed.Int64
			k.LastUsedAt = &v
		}
		if revoked.Valid {
			v := revoked.Int64
			k.RevokedAt = &v
		}
		keys = append(keys, &k)
	}
	return keys, nil
}

func (s *Store) FindAPIKeyByHash(ctx context.Context, hash string) (*model.APIKey, error) {
	s.app.RLock()
	defer s.app.RUnlock()

	var k model.APIKey
	var scopesJSON string
	var isActive int
	var lastUsed, revoked sql.NullInt64
	err := s.app.DB().QueryRowContext(ctx,
		`SELECT id, name, key_prefix, key_hash, scopes, is_active, created_at, last_used_at, revoked_at
		 FROM api_keys WHERE key_hash = ?`, hash).
		Scan(&k.ID, &k.Name, &k.Prefix, &k.KeyHash, &scopesJSON, &isActive, &k.CreatedAt, &lastUsed, &revoked)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	_ = json.Unmarshal([]byte(scopesJSON), &k.Scopes)
	k.IsActive = isActive == 1
	if lastUsed.Valid {
		v := lastUsed.Int64
		k.LastUsedAt = &v
	}
	if revoked.Valid {
		v := revoked.Int64
		k.RevokedAt = &v
	}
	return &k, nil
}

func (s *Store) TouchAPIKey(ctx context.Context, id string, lastUsedAt int64) error {
	s.app.Lock()
	defer s.app.Unlock()
	_, err := s.app.DB().ExecContext(ctx, `UPDATE api_keys SET last_used_at = ? WHERE id = ?`, lastUsedAt, id)
	return err
}

func (s *Store) RevokeAPIKey(ctx context.Context, id string, revokedAt int64) error {
	s.app.Lock()
	defer s.app.Unlock()
	_, err := s.app.DB().ExecContext(ctx, `UPDATE api_keys SET is_active = 0, revoked_at = ? WHERE id = ?`, revokedAt, id)
	return err
}

func (s *Store) DeleteAPIKey(ctx context.Context, id string) error {
	s.app.Lock()
	defer s.app.Unlock()
	_, err := s.app.DB().ExecContext(ctx, `DELETE FROM api_keys WHERE id = ?`, id)
	return err
}

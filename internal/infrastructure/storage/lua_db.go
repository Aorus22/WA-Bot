package storage

import (
	"database/sql"
	"fmt"
	"sync"
	"time"

	_ "github.com/mattn/go-sqlite3"
)

// LuaDB provides a dedicated SQLite persistence engine for Lua scripts
// (KV with optional TTL, Hash maps, and general SQLite queries).
type LuaDB struct {
	db *sql.DB
	mu sync.RWMutex
}

func NewLuaDB(dbPath string) (*LuaDB, error) {
	db, err := sql.Open("sqlite3", dbPath)
	if err != nil {
		return nil, fmt.Errorf("failed to open lua database: %w", err)
	}
	// SQLite handles concurrent writers best with a single pooled connection + busy_timeout.
	db.SetMaxOpenConns(1)

	store := &LuaDB{db: db}
	if err := store.init(); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("failed to initialize lua database: %w", err)
	}
	return store, nil
}

func (s *LuaDB) init() error {
	s.mu.Lock()
	defer s.mu.Unlock()

	queries := []string{
		`PRAGMA journal_mode=WAL;`,
		`PRAGMA busy_timeout=5000;`,
		`CREATE TABLE IF NOT EXISTS lua_kv (
			key TEXT PRIMARY KEY,
			value TEXT NOT NULL,
			expires_at INTEGER NOT NULL DEFAULT 0,
			updated_at INTEGER NOT NULL
		);`,
		`CREATE INDEX IF NOT EXISTS idx_lua_kv_expires ON lua_kv(expires_at);`,
		`CREATE TABLE IF NOT EXISTS lua_hash (
			key TEXT NOT NULL,
			field TEXT NOT NULL,
			value TEXT NOT NULL,
			updated_at INTEGER NOT NULL,
			PRIMARY KEY (key, field)
		);`,
	}
	for _, q := range queries {
		if _, err := s.db.Exec(q); err != nil {
			return err
		}
	}
	return nil
}

func (s *LuaDB) Close() error {
	if s == nil || s.db == nil {
		return nil
	}
	return s.db.Close()
}

func (s *LuaDB) Set(key, value string, ttlSeconds int) error {
	now := time.Now().Unix()
	var expiresAt int64
	if ttlSeconds > 0 {
		expiresAt = now + int64(ttlSeconds)
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	_, err := s.db.Exec(
		`INSERT INTO lua_kv (key, value, expires_at, updated_at)
		 VALUES (?, ?, ?, ?)
		 ON CONFLICT(key) DO UPDATE SET
			value = excluded.value,
			expires_at = excluded.expires_at,
			updated_at = excluded.updated_at`,
		key, value, expiresAt, now,
	)
	return err
}

func (s *LuaDB) Get(key string) (string, bool, error) {
	now := time.Now().Unix()
	s.mu.RLock()
	var val string
	var expiresAt int64
	err := s.db.QueryRow(`SELECT value, expires_at FROM lua_kv WHERE key = ?`, key).Scan(&val, &expiresAt)
	s.mu.RUnlock()

	if err == sql.ErrNoRows {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	if expiresAt > 0 && expiresAt <= now {
		_ = s.Del(key)
		return "", false, nil
	}
	return val, true, nil
}

func (s *LuaDB) Del(key string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, err := s.db.Exec(`DELETE FROM lua_kv WHERE key = ?`, key)
	return err
}

func (s *LuaDB) Exists(key string) (bool, error) {
	_, found, err := s.Get(key)
	return found, err
}

func (s *LuaDB) HSet(key, field, value string) error {
	now := time.Now().Unix()
	s.mu.Lock()
	defer s.mu.Unlock()

	_, err := s.db.Exec(
		`INSERT INTO lua_hash (key, field, value, updated_at)
		 VALUES (?, ?, ?, ?)
		 ON CONFLICT(key, field) DO UPDATE SET
			value = excluded.value,
			updated_at = excluded.updated_at`,
		key, field, value, now,
	)
	return err
}

func (s *LuaDB) HGet(key, field string) (string, bool, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	var val string
	err := s.db.QueryRow(`SELECT value FROM lua_hash WHERE key = ? AND field = ?`, key, field).Scan(&val)
	if err == sql.ErrNoRows {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	return val, true, nil
}

func (s *LuaDB) HDel(key, field string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, err := s.db.Exec(`DELETE FROM lua_hash WHERE key = ? AND field = ?`, key, field)
	return err
}

func (s *LuaDB) HGetAll(key string) (map[string]string, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	rows, err := s.db.Query(`SELECT field, value FROM lua_hash WHERE key = ?`, key)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make(map[string]string)
	for rows.Next() {
		var f, v string
		if err := rows.Scan(&f, &v); err != nil {
			return nil, err
		}
		out[f] = v
	}
	return out, rows.Err()
}

func (s *LuaDB) Exec(query string, args ...interface{}) (int64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	res, err := s.db.Exec(query, args...)
	if err != nil {
		return 0, err
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return 0, nil
	}
	return affected, nil
}

func (s *LuaDB) Query(query string, args ...interface{}) ([]map[string]interface{}, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	rows, err := s.db.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	cols, err := rows.Columns()
	if err != nil {
		return nil, err
	}

	var result []map[string]interface{}
	for rows.Next() {
		rawVals := make([]interface{}, len(cols))
		ptrs := make([]interface{}, len(cols))
		for i := range rawVals {
			ptrs[i] = &rawVals[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			return nil, err
		}
		rowMap := make(map[string]interface{}, len(cols))
		for i, col := range cols {
			switch v := rawVals[i].(type) {
			case []byte:
				rowMap[col] = string(v)
			case int64:
				rowMap[col] = float64(v)
			default:
				rowMap[col] = v
			}
		}
		result = append(result, rowMap)
	}
	if result == nil {
		result = []map[string]interface{}{}
	}
	return result, rows.Err()
}

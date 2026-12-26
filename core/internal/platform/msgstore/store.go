package msgstore

import (
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"sync"

	_ "github.com/mattn/go-sqlite3"

	"wa-bot/internal/platform/database"
)

// Store wraps the hot-swappable per-account SQLite database (wa-bot-messages.db).
// Feature modules register schema initializers via OnInit so every account
// database switch creates or migrates all module tables atomically.
type Store struct {
	db      database.SwapDB
	mu      sync.RWMutex
	onInit  []func(*sql.DB) error
	initErr error
}

// Open opens a per-account message database and runs any provided initializers.
func Open(dbPath string, initializers ...func(*sql.DB) error) (*Store, error) {
	db, err := sql.Open("sqlite3", database.SQLiteDSN(dbPath, false))
	if err != nil {
		return nil, fmt.Errorf("failed to open database: %w", err)
	}

	s := &Store{}
	s.db.Swap(db)
	s.onInit = append(s.onInit, initializers...)

	if err := s.init(); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("failed to initialize database: %w", err)
	}
	return s, nil
}

// OnInit registers a schema initializer executed immediately on the current DB
// and again on every subsequent Switch.
func (s *Store) OnInit(fn func(*sql.DB) error) error {
	if fn == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.onInit = append(s.onInit, fn)
	if s.db.Cur() != nil {
		return fn(s.db.Cur())
	}
	return nil
}

// DB returns the hot-swappable database handle.
func (s *Store) DB() *database.SwapDB {
	return &s.db
}

// Lock acquires the write mutex.
func (s *Store) Lock() { s.mu.Lock() }

// Unlock releases the write mutex.
func (s *Store) Unlock() { s.mu.Unlock() }

// RLock acquires the read mutex.
func (s *Store) RLock() { s.mu.RLock() }

// RUnlock releases the read mutex.
func (s *Store) RUnlock() { s.mu.RUnlock() }

// Switch points the store at another account database file, running all
// registered initializers. On error the previous database stays active.
func (s *Store) Switch(dbPath string) error {
	if dir := filepath.Dir(dbPath); dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return fmt.Errorf("failed to create database directory: %w", err)
		}
	}
	next, err := sql.Open("sqlite3", database.SQLiteDSN(dbPath, true))
	if err != nil {
		return fmt.Errorf("failed to open database: %w", err)
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	prev := s.db.Swap(next)
	if err := s.initLocked(); err != nil {
		s.db.Swap(prev)
		_ = next.Close()
		return fmt.Errorf("failed to initialize database: %w", err)
	}
	if prev != nil {
		_ = prev.Close()
	}
	return nil
}

func (s *Store) init() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.initLocked()
}

func (s *Store) initLocked() error {
	cur := s.db.Cur()
	database.ApplySQLitePragmas(cur)
	for _, fn := range s.onInit {
		if err := fn(cur); err != nil {
			return err
		}
	}
	return nil
}

// DatabaseSize returns the allocated size of the active SQLite database in bytes.
func (s *Store) DatabaseSize() (int64, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var pages, pageSize int64
	if err := s.db.QueryRow("PRAGMA page_count").Scan(&pages); err != nil {
		return 0, err
	}
	if err := s.db.QueryRow("PRAGMA page_size").Scan(&pageSize); err != nil {
		return 0, err
	}
	return pages * pageSize, nil
}

// Close closes the active database handle.
func (s *Store) Close() error {
	if s.db.Cur() == nil {
		return nil
	}
	return s.db.Close()
}

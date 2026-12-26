package database

import (
	"database/sql"
	"fmt"
	"sync"

	_ "github.com/mattn/go-sqlite3"
)

// AppDB wraps the shared application SQLite database (wa-bot-app.db).
// Feature modules register their own migrations and access the database via DB/Mu.
type AppDB struct {
	db *sql.DB
	mu sync.RWMutex
}

// OpenAppDB opens wa-bot-app.db with standard SQLite pragmas.
func OpenAppDB(dbPath string) (*AppDB, error) {
	db, err := sql.Open("sqlite3", SQLiteDSN(dbPath, false))
	if err != nil {
		return nil, fmt.Errorf("failed to open app database: %w", err)
	}
	ApplySQLitePragmas(db)
	return &AppDB{db: db}, nil
}

// DB returns the underlying *sql.DB.
func (a *AppDB) DB() *sql.DB {
	return a.db
}

// Lock acquires the write mutex.
func (a *AppDB) Lock() { a.mu.Lock() }

// Unlock releases the write mutex.
func (a *AppDB) Unlock() { a.mu.Unlock() }

// RLock acquires the read mutex.
func (a *AppDB) RLock() { a.mu.RLock() }

// RUnlock releases the read mutex.
func (a *AppDB) RUnlock() { a.mu.RUnlock() }

// Migrate runs schema migrations under the write lock.
func (a *AppDB) Migrate(migrations ...func(*sql.DB) error) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	ApplySQLitePragmas(a.db)
	for _, fn := range migrations {
		if fn == nil {
			continue
		}
		if err := fn(a.db); err != nil {
			return err
		}
	}
	return nil
}

// Close closes the underlying database connection.
func (a *AppDB) Close() error {
	if a.db == nil {
		return nil
	}
	return a.db.Close()
}

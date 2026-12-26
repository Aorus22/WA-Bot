package database

import (
	"database/sql"
	"net/url"
	"path/filepath"
	"strings"
)

// SQLiteDSN normalizes a SQLite file path into a WAL/busy_timeout DSN while
// leaving ":memory:" and existing "file:" URIs untouched.
func SQLiteDSN(dbPath string, foreignKeys bool) string {
	if dbPath == ":memory:" || strings.HasPrefix(dbPath, "file:") {
		return dbPath
	}
	u := &url.URL{
		Scheme:   "file",
		OmitHost: true,
		Path:     filepath.ToSlash(dbPath),
	}
	q := u.Query()
	q.Set("_journal_mode", "WAL")
	q.Set("_busy_timeout", "5000")
	q.Set("_synchronous", "NORMAL")
	if foreignKeys {
		q.Set("_foreign_keys", "on")
	}
	u.RawQuery = q.Encode()
	return u.String()
}

// ApplySQLitePragmas applies the standard WAL, sync and busy-timeout pragmas.
func ApplySQLitePragmas(db *sql.DB) {
	for _, pragma := range []string{
		`PRAGMA journal_mode=WAL;`,
		`PRAGMA synchronous=NORMAL;`,
		`PRAGMA busy_timeout=5000;`,
	} {
		_, _ = db.Exec(pragma)
	}
}

// BoolInt converts a boolean to SQLite integer representation (0/1).
func BoolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

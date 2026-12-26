package database

import (
	"context"
	"database/sql"
	"sync/atomic"
)

// SwapDB holds the active *sql.DB behind an atomic pointer so account switches
// swap databases without restarting repositories that hold a reference.
type SwapDB struct {
	p atomic.Pointer[sql.DB]
}

// Cur returns the currently active *sql.DB.
func (d *SwapDB) Cur() *sql.DB {
	return d.p.Load()
}

// Swap installs next and returns the previous *sql.DB.
func (d *SwapDB) Swap(next *sql.DB) *sql.DB {
	return d.p.Swap(next)
}

func (d *SwapDB) Exec(q string, args ...any) (sql.Result, error) { return d.Cur().Exec(q, args...) }
func (d *SwapDB) ExecContext(ctx context.Context, q string, args ...any) (sql.Result, error) {
	return d.Cur().ExecContext(ctx, q, args...)
}
func (d *SwapDB) Query(q string, args ...any) (*sql.Rows, error) { return d.Cur().Query(q, args...) }
func (d *SwapDB) QueryContext(ctx context.Context, q string, args ...any) (*sql.Rows, error) {
	return d.Cur().QueryContext(ctx, q, args...)
}
func (d *SwapDB) QueryRow(q string, args ...any) *sql.Row { return d.Cur().QueryRow(q, args...) }
func (d *SwapDB) QueryRowContext(ctx context.Context, q string, args ...any) *sql.Row {
	return d.Cur().QueryRowContext(ctx, q, args...)
}
func (d *SwapDB) Begin() (*sql.Tx, error) { return d.Cur().Begin() }
func (d *SwapDB) Close() error            { return d.Cur().Close() }

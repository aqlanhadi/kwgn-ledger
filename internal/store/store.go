// Package store opens the SQLite file that holds all three layers.
package store

import (
	"context"
	"database/sql"
	_ "embed"
	"fmt"
	"time"

	_ "modernc.org/sqlite"
)

//go:embed schema.sql
var schema string

// DB is the one database. Layer boundaries are enforced in schema.sql
// (triggers on layer 1, CHECKs on layers 2 and 3), not by convention.
type DB struct {
	*sql.DB
	Path string
}

// Open opens (creating if needed) the database at path and applies the schema.
func Open(path string) (*DB, error) {
	dsn := fmt.Sprintf("file:%s?_pragma=foreign_keys(1)&_pragma=journal_mode(WAL)&_pragma=busy_timeout(10000)&_pragma=synchronous(NORMAL)&_txlock=immediate", path)
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	// WAL lets readers run beside each other and beside the one writer, so a slow page doesn't hold up the rest.
	// Transactions take the write lock when they begin (_txlock=immediate), so two writers wait their turn
	// (busy_timeout) instead of one failing when it upgrades from reading to writing.
	db.SetMaxOpenConns(6)
	if _, err := db.Exec(schema); err != nil {
		db.Close()
		return nil, fmt.Errorf("apply schema: %w", err)
	}
	return &DB{DB: db, Path: path}, nil
}

// Now is the timestamp format every table uses.
func Now() string { return time.Now().UTC().Format(time.RFC3339) }

// Tx runs fn in a transaction, committing only if it returns nil.
func (d *DB) Tx(ctx context.Context, fn func(*sql.Tx) error) error {
	tx, err := d.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	if err := fn(tx); err != nil {
		tx.Rollback()
		return err
	}
	return tx.Commit()
}

// Setting reads one layer-3 setting, or def when unset.
func (d *DB) Setting(key, def string) string {
	var v string
	if err := d.QueryRow(`SELECT value FROM settings WHERE key = ?`, key).Scan(&v); err != nil {
		return def
	}
	return v
}

// SetSetting writes one layer-3 setting.
func (d *DB) SetSetting(key, value string) error {
	_, err := d.Exec(`INSERT INTO settings (key, value) VALUES (?, ?)
	                  ON CONFLICT (key) DO UPDATE SET value = excluded.value`, key, value)
	return err
}

// Audit records a human change.
func Audit(ex interface {
	Exec(string, ...any) (sql.Result, error)
}, action, target, detail string) error {
	_, err := ex.Exec(`INSERT INTO audit_log (at, action, target, detail) VALUES (?, ?, ?, ?)`,
		Now(), action, target, detail)
	return err
}

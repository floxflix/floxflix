package database

import (
	"context"
	"database/sql"
	"fmt"
	"io/fs"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Dialect captures the minor SQL dialect differences between PostgreSQL and SQLite.
type Dialect struct {
	Name       string
	DollarBind bool // true for PostgreSQL ($1, $2...), false for SQLite (?)
	IsConflict func(error) bool
}

// DB wraps a *sql.DB connection pool together with its Dialect and lifecycle cleanup.
type DB struct {
	sqlDB   *sql.DB
	dialect Dialect
	closeFn func() error
}

func newDB(sqlDB *sql.DB, dialect Dialect, closeFn func() error) *DB {
	return &DB{
		sqlDB:   sqlDB,
		dialect: dialect,
		closeFn: closeFn,
	}
}

// SQL returns the underlying *sql.DB handle for executing queries and transactions.
func (d *DB) SQL() *sql.DB { return d.sqlDB }

// Engine returns the dialect name ("postgres" or "sqlite").
func (d *DB) Engine() string { return d.dialect.Name }

// Ping verifies database connectivity.
func (d *DB) Ping(ctx context.Context) error {
	return d.sqlDB.PingContext(ctx)
}

// Close releases all database connections.
func (d *DB) Close() error {
	if d.closeFn != nil {
		return d.closeFn()
	}
	return d.sqlDB.Close()
}

// Rebind translates ? placeholders to $1, $2, ... when targeting PostgreSQL.
func (d *DB) Rebind(query string) string {
	if !d.dialect.DollarBind {
		return query
	}
	var b strings.Builder
	b.Grow(len(query) + 16)
	inSingle := false
	arg := 1
	for i := 0; i < len(query); i++ {
		c := query[i]
		if c == '\'' {
			inSingle = !inSingle
			b.WriteByte(c)
			continue
		}
		if c == '?' && !inSingle {
			b.WriteByte('$')
			b.WriteString(strconv.Itoa(arg))
			arg++
			continue
		}
		b.WriteByte(c)
	}
	return b.String()
}

// Timestamp formats t for the active dialect (time.Time for Postgres, UTC RFC3339Nano for SQLite).
func (d *DB) Timestamp(t time.Time) any {
	utc := t.UTC()
	if d.dialect.DollarBind {
		return utc
	}
	return utc.Format(time.RFC3339Nano)
}

// IsConflict reports whether err represents a unique/primary key constraint violation.
func (d *DB) IsConflict(err error) bool {
	return err != nil && d.dialect.IsConflict != nil && d.dialect.IsConflict(err)
}

// Migrate applies embedded *.sql migrations from migrationsFS/dir in lexical order.
func (d *DB) Migrate(ctx context.Context, migrationsFS fs.FS, dir string) error {
	const createTable = `CREATE TABLE IF NOT EXISTS schema_migrations (
		version    TEXT PRIMARY KEY,
		applied_at TEXT NOT NULL
	)`
	if _, err := d.sqlDB.ExecContext(ctx, createTable); err != nil {
		return fmt.Errorf("create schema_migrations: %w", err)
	}

	entries, err := fs.ReadDir(migrationsFS, dir)
	if err != nil {
		return fmt.Errorf("read migrations dir %s: %w", dir, err)
	}

	var files []string
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".sql") {
			files = append(files, e.Name())
		}
	}
	sort.Strings(files)

	for _, name := range files {
		var exists int
		err := d.sqlDB.QueryRowContext(ctx, d.Rebind(`SELECT 1 FROM schema_migrations WHERE version = ?`), name).Scan(&exists)
		if err == nil {
			continue
		}
		if err != sql.ErrNoRows {
			return fmt.Errorf("check migration %s: %w", name, err)
		}

		raw, err := fs.ReadFile(migrationsFS, dir+"/"+name)
		if err != nil {
			return fmt.Errorf("read migration %s: %w", name, err)
		}

		tx, err := d.sqlDB.BeginTx(ctx, nil)
		if err != nil {
			return fmt.Errorf("begin migration %s: %w", name, err)
		}
		if _, err := tx.ExecContext(ctx, string(raw)); err != nil {
			_ = tx.Rollback()
			return fmt.Errorf("exec migration %s: %w", name, err)
		}
		if _, err := tx.ExecContext(ctx, d.Rebind(`INSERT INTO schema_migrations (version, applied_at) VALUES (?, ?)`),
			name, time.Now().UTC().Format(time.RFC3339Nano),
		); err != nil {
			_ = tx.Rollback()
			return fmt.Errorf("record migration %s: %w", name, err)
		}
		if err := tx.Commit(); err != nil {
			return fmt.Errorf("commit migration %s: %w", name, err)
		}
	}
	return nil
}

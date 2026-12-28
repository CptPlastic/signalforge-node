// Package database provides PostgreSQL persistence for scanner calls.
package database

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"
)

// DB wraps the SQL connection.
type DB struct {
	db               *sql.DB
	autoApproveUsers bool
}

// SetAutoApproveUsers controls whether new email sign-ups are created as active
// instead of pending approval (useful for closed/off-grid cells).
func (d *DB) SetAutoApproveUsers(enabled bool) {
	d.autoApproveUsers = enabled
}

// Open opens a PostgreSQL database connection and runs migrations.
func Open(dsn string) (*DB, error) {
	db, err := sql.Open("pgx", dsn)
	if err != nil {
		return nil, fmt.Errorf("open database: %w", err)
	}
	db.SetMaxOpenConns(25)
	db.SetMaxIdleConns(10)
	db.SetConnMaxLifetime(30 * time.Minute)
	db.SetConnMaxIdleTime(5 * time.Minute)
	if err := db.Ping(); err != nil {
		return nil, fmt.Errorf("ping database: %w", err)
	}
	d := &DB{db: db}
	if err := d.migrate(); err != nil {
		return nil, fmt.Errorf("migrate: %w", err)
	}
	if err := d.backfillTalkgroupIndexIfNeeded(); err != nil {
		return nil, fmt.Errorf("backfill talkgroup index: %w", err)
	}
	if err := d.SeedDefaultIncidentTemplates(); err != nil {
		return nil, fmt.Errorf("seed incident templates: %w", err)
	}
	return d, nil
}

// Close closes the database connection.
func (d *DB) Close() error {
	return d.db.Close()
}

// ResetUsersForTest removes users and dependent auth rows. Test-only helper.
func (d *DB) ResetUsersForTest() error {
	_, err := d.db.Exec(`TRUNCATE users CASCADE`)
	if err != nil {
		return err
	}
	_, err = d.db.Exec(`TRUNCATE call_talkgroup_index`)
	return err
}

const authTestLockKey = 87236401

// LockAuthTestsDSN serializes auth integration tests that share one Postgres database.
// The lock is taken before migrate/truncate so parallel packages cannot deadlock.
func LockAuthTestsDSN(dsn string) (func(), error) {
	sqlDB, err := sql.Open("pgx", dsn)
	if err != nil {
		return nil, err
	}
	conn, err := sqlDB.Conn(context.Background())
	if err != nil {
		_ = sqlDB.Close()
		return nil, err
	}
	if _, err := conn.ExecContext(context.Background(), `SELECT pg_advisory_lock($1)`, authTestLockKey); err != nil {
		_ = conn.Close()
		_ = sqlDB.Close()
		return nil, err
	}
	return func() {
		_, _ = conn.ExecContext(context.Background(), `SELECT pg_advisory_unlock($1)`, authTestLockKey)
		_ = conn.Close()
		_ = sqlDB.Close()
	}, nil
}

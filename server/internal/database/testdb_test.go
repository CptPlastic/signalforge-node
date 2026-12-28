package database

import (
	"os"
	"testing"
)

func openTestDB(t *testing.T) *DB {
	t.Helper()
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		dsn = os.Getenv("DATABASE_URL")
	}
	if dsn == "" {
		dsn = "postgres://p7scanner@localhost:5432/p7scanner?sslmode=disable"
	}
	unlock, err := LockAuthTestsDSN(dsn)
	if err != nil {
		t.Skipf("postgres unavailable: %v", err)
	}
	db, err := Open(dsn)
	if err != nil {
		unlock()
		t.Skipf("postgres unavailable: %v", err)
	}
	t.Cleanup(func() {
		_ = db.Close()
		unlock()
	})
	resetAuthTables(t, db)
	return db
}

func resetAuthTables(t *testing.T, db *DB) {
	t.Helper()
	if err := db.ResetUsersForTest(); err != nil {
		t.Fatalf("reset auth tables: %v", err)
	}
	if err := db.refreshTalkgroupIndexFromCalls(); err != nil {
		t.Fatalf("refresh talkgroup index: %v", err)
	}
}

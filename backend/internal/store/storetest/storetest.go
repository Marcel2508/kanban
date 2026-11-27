// Package storetest provides a migrated temporary database and small row builders for unit
// tests of the feature packages. Rows are inserted directly, bypassing the HTTP handlers.
package storetest

import (
	"kanban/internal/store"
	"path/filepath"
	"testing"
)

// Open returns a fresh, migrated database that is closed when the test ends.
func Open(t testing.TB) *store.DB {
	t.Helper()
	db, err := store.Open(filepath.Join(t.TempDir(), "kanban.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}

func exec(t testing.TB, db *store.DB, query string, args ...any) int64 {
	t.Helper()
	res, err := db.Exec(query, args...)
	if err != nil {
		t.Fatalf("%s: %v", query, err)
	}
	id, _ := res.LastInsertId()
	return id
}

// User inserts an active user (username@example.com, language "en", e-mail notifications on).
func User(t testing.TB, db *store.DB, username string, admin bool) int64 {
	t.Helper()
	return exec(t, db, `INSERT INTO users (email, username, name, password_hash, is_admin, lang, created_at) VALUES (?, ?, ?, '!', ?, 'en', ?)`,
		username+"@example.com", username, username, admin, store.Now())
}

// Project inserts a project with one lane and returns both ids.
func Project(t testing.TB, db *store.DB, key string) (projectID, laneID int64) {
	t.Helper()
	projectID = exec(t, db, `INSERT INTO projects (key, name, created_at) VALUES (?, ?, ?)`, key, key, store.Now())
	laneID = exec(t, db, `INSERT INTO lanes (project_id, name, position) VALUES (?, 'To do', 0)`, projectID)
	return projectID, laneID
}

// Member adds userID to the project with role (owner, member, viewer).
func Member(t testing.TB, db *store.DB, projectID, userID int64, role string) {
	t.Helper()
	exec(t, db, `INSERT INTO project_members (project_id, user_id, role) VALUES (?, ?, ?)`, projectID, userID, role)
}

// Issue inserts an issue with the given number and rank.
func Issue(t testing.TB, db *store.DB, projectID, laneID, number int64, title string, rank float64) int64 {
	t.Helper()
	return exec(t, db, `INSERT INTO issues (project_id, number, title, lane_id, rank, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		projectID, number, title, laneID, rank, store.Now(), store.Now())
}

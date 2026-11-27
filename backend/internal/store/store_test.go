package store

import (
	"database/sql"
	"errors"
	"path/filepath"
	"testing"
)

func open(t *testing.T) (*DB, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "kanban.db")
	db, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return db, path
}

func TestMigrationsAreIdempotent(t *testing.T) {
	db, path := open(t)
	var v int
	if err := db.QueryRow(`PRAGMA user_version`).Scan(&v); err != nil || v != SchemaVersion() {
		t.Fatalf("user_version %d, want %d (%v)", v, SchemaVersion(), err)
	}
	if _, err := db.Exec(`INSERT INTO projects (key, name, created_at) VALUES ('ABC', 'A', ?)`, Now()); err != nil {
		t.Fatal(err)
	}
	db.Close()
	again, err := Open(path) // reopening must not re-run migrations or lose data
	if err != nil {
		t.Fatal(err)
	}
	defer again.Close()
	var n int
	if err := again.QueryRow(`SELECT COUNT(*) FROM projects`).Scan(&n); err != nil || n != 1 {
		t.Fatalf("projects after reopen: %d %v", n, err)
	}
}

func TestForeignKeysOn(t *testing.T) {
	db, _ := open(t)
	_, err := db.Exec(`INSERT INTO lanes (project_id, name, position) VALUES (999, 'x', 0)`)
	if err == nil {
		t.Fatal("foreign keys are not enforced")
	}
}

func TestTx(t *testing.T) {
	db, _ := open(t)
	insert := func(tx *sql.Tx, key string) error {
		_, err := tx.Exec(`INSERT INTO projects (key, name, created_at) VALUES (?, 'x', ?)`, key, Now())
		return err
	}
	if err := db.Tx(func(tx *sql.Tx) error { return insert(tx, "OK") }); err != nil {
		t.Fatal(err)
	}
	boom := errors.New("boom")
	if err := db.Tx(func(tx *sql.Tx) error {
		if err := insert(tx, "ROLLBACK"); err != nil {
			return err
		}
		return boom
	}); !errors.Is(err, boom) {
		t.Fatalf("Tx must return fn's error, got %v", err)
	}
	var n int
	db.QueryRow(`SELECT COUNT(*) FROM projects`).Scan(&n)
	if n != 1 {
		t.Fatalf("rollback failed: %d projects", n)
	}
	err := db.Tx(func(tx *sql.Tx) error { return insert(tx, "OK") })
	if !IsUniqueErr(err) {
		t.Fatalf("IsUniqueErr: %v", err)
	}
}

func TestHelpers(t *testing.T) {
	db, _ := open(t)
	if NullInt(sql.NullInt64{}) != nil || *NullInt(sql.NullInt64{Int64: 3, Valid: true}) != 3 {
		t.Error("NullInt")
	}
	if NullStr(sql.NullString{}) != nil || *NullStr(sql.NullString{String: "x", Valid: true}) != "x" {
		t.Error("NullStr")
	}
	db.Exec(`INSERT INTO projects (key, name, created_at) VALUES ('K', 'Name', ?)`, Now())
	id := int64(1)
	if ScalarString(db, `SELECT name FROM projects WHERE id = ?`, &id) != "Name" {
		t.Error("ScalarString")
	}
	if ScalarString(db, `SELECT name FROM projects WHERE id = ?`, nil) != "" {
		t.Error("ScalarString(nil)")
	}
	if len(Now()) != len("2006-01-02T15:04:05Z") {
		t.Errorf("Now format: %s", Now())
	}
}

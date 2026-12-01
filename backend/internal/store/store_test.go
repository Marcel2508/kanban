package store

import (
	"database/sql"
	"errors"
	"path/filepath"
	"testing"
	"time"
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
	db.Exec(`INSERT INTO projects (key, name, created_at) VALUES ('L', 'Other', ?)`, Now())
	if ids, err := IDs(db, `SELECT id FROM projects WHERE key IN (?, ?) ORDER BY id DESC`, "K", "L"); err != nil || len(ids) != 2 || ids[0] != 2 || ids[1] != 1 {
		t.Errorf("IDs: %v %v", ids, err)
	}
	if ids, err := IDs(db, `SELECT id FROM projects WHERE key = 'none'`); err != nil || ids == nil || len(ids) != 0 {
		t.Errorf("IDs (none): %#v %v", ids, err)
	}
	if _, err := IDs(db, `SELECT name FROM projects`); err == nil {
		t.Error("IDs: scanning text into ids must fail")
	}
	// the rows are closed: writing in the same transaction works right after
	if err := db.Tx(func(tx *sql.Tx) error {
		ids, err := IDs(tx, `SELECT id FROM projects`)
		if err != nil {
			return err
		}
		_, err = tx.Exec(`UPDATE projects SET name = 'x' WHERE id = ?`, ids[0])
		return err
	}); err != nil {
		t.Errorf("IDs in a transaction: %v", err)
	}
	if len(Now()) != len("2006-01-02T15:04:05Z") {
		t.Errorf("Now format: %s", Now())
	}
}

func TestContainsWordFunction(t *testing.T) {
	db, _ := open(t)
	for _, c := range []struct {
		text  any
		query string
		want  int
	}{
		{"Über den Checkout", "über", 1}, // case ignored for umlauts
		{"whether the sun", "the", 1},    // "the" as a word
		{"whether", "the", 0},            // not inside a word
		{"Theme park", "the", 1},         // at a word start
		{"see #12 now", "#12", 1},
		{nil, "x", 0},
	} {
		var got int
		if err := db.QueryRow(`SELECT contains_word(?, ?)`, c.text, c.query).Scan(&got); err != nil {
			t.Fatal(err)
		}
		if got != c.want {
			t.Fatalf("contains_word(%v, %q) = %d, want %d", c.text, c.query, got, c.want)
		}
	}
}

// A panic inside Tx must not leave the transaction (and its write lock) open.
func TestTxRollsBackOnPanic(t *testing.T) {
	db, _ := open(t)
	func() {
		defer func() { _ = recover() }()
		_ = db.Tx(func(tx *sql.Tx) error {
			if _, err := tx.Exec(`INSERT INTO app_settings (key, value) VALUES ('panic-test', 'x')`); err != nil {
				t.Fatal(err)
			}
			panic("boom")
		})
	}()
	// The write lock is free again: a new write transaction starts at once.
	done := make(chan error, 1)
	go func() {
		done <- db.Tx(func(tx *sql.Tx) error {
			_, err := tx.Exec(`INSERT INTO app_settings (key, value) VALUES ('after', 'y')`)
			return err
		})
	}()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("write blocked after a panicking transaction")
	}
	// and the panicking transaction's write was rolled back (checked after its connection is free)
	var n int
	if err := db.QueryRow(`SELECT COUNT(*) FROM app_settings WHERE key = 'panic-test'`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("rolled back? n=%d err=%v", n, err)
	}
}

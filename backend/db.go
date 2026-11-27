package main

import (
	"database/sql"
	"fmt"
	"time"

	_ "modernc.org/sqlite"
)

type DB struct{ *sql.DB }

// Each migration is applied once; PRAGMA user_version tracks progress.
var migrations = []string{
	`
CREATE TABLE projects (
	id           INTEGER PRIMARY KEY,
	key          TEXT NOT NULL UNIQUE,
	name         TEXT NOT NULL,
	description  TEXT NOT NULL DEFAULT '',
	use_sprints  INTEGER NOT NULL DEFAULT 0,
	next_number  INTEGER NOT NULL DEFAULT 1,
	created_at   TEXT NOT NULL
);

CREATE TABLE users (
	id                 INTEGER PRIMARY KEY,
	email              TEXT NOT NULL UNIQUE COLLATE NOCASE,
	username           TEXT NOT NULL UNIQUE COLLATE NOCASE,
	name               TEXT NOT NULL,
	password_hash      TEXT NOT NULL,
	is_admin           INTEGER NOT NULL DEFAULT 0,
	is_active          INTEGER NOT NULL DEFAULT 1,
	lang               TEXT NOT NULL DEFAULT 'de',
	default_project_id INTEGER REFERENCES projects(id) ON DELETE SET NULL,
	notify_email       INTEGER NOT NULL DEFAULT 1,
	created_at         TEXT NOT NULL
);

CREATE TABLE sessions (
	token_hash TEXT PRIMARY KEY,
	user_id    INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
	expires_at TEXT NOT NULL
);
CREATE INDEX sessions_user ON sessions(user_id);

CREATE TABLE project_members (
	project_id INTEGER NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
	user_id    INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
	role       TEXT NOT NULL CHECK (role IN ('owner','member','viewer')),
	PRIMARY KEY (project_id, user_id)
);

CREATE TABLE lanes (
	id          INTEGER PRIMARY KEY,
	project_id  INTEGER NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
	name        TEXT NOT NULL,
	position    INTEGER NOT NULL,
	is_done     INTEGER NOT NULL DEFAULT 0,
	wip_limit   INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX lanes_project ON lanes(project_id, position);

CREATE TABLE sprints (
	id          INTEGER PRIMARY KEY,
	project_id  INTEGER NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
	name        TEXT NOT NULL,
	goal        TEXT NOT NULL DEFAULT '',
	state       TEXT NOT NULL DEFAULT 'planned' CHECK (state IN ('planned','active','closed')),
	start_date  TEXT,
	end_date    TEXT,
	created_at  TEXT NOT NULL,
	closed_at   TEXT
);
CREATE INDEX sprints_project ON sprints(project_id, state);

CREATE TABLE issues (
	id           INTEGER PRIMARY KEY,
	project_id   INTEGER NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
	number       INTEGER NOT NULL,
	title        TEXT NOT NULL,
	description  TEXT NOT NULL DEFAULT '',
	lane_id      INTEGER NOT NULL REFERENCES lanes(id),
	sprint_id    INTEGER REFERENCES sprints(id) ON DELETE SET NULL,
	parent_id    INTEGER REFERENCES issues(id) ON DELETE CASCADE,
	priority     TEXT NOT NULL DEFAULT 'medium',
	assignee_id  INTEGER REFERENCES users(id) ON DELETE SET NULL,
	reporter_id  INTEGER REFERENCES users(id) ON DELETE SET NULL,
	rank         REAL NOT NULL,
	created_at   TEXT NOT NULL,
	updated_at   TEXT NOT NULL,
	UNIQUE (project_id, number)
);
CREATE INDEX issues_project ON issues(project_id, rank);
CREATE INDEX issues_parent ON issues(parent_id);
CREATE INDEX issues_sprint ON issues(sprint_id);

CREATE TABLE comments (
	id         INTEGER PRIMARY KEY,
	issue_id   INTEGER NOT NULL REFERENCES issues(id) ON DELETE CASCADE,
	user_id    INTEGER REFERENCES users(id) ON DELETE SET NULL,
	body       TEXT NOT NULL,
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);
CREATE INDEX comments_issue ON comments(issue_id, created_at);

CREATE TABLE attachments (
	id          INTEGER PRIMARY KEY,
	issue_id    INTEGER NOT NULL REFERENCES issues(id) ON DELETE CASCADE,
	user_id     INTEGER REFERENCES users(id) ON DELETE SET NULL,
	filename    TEXT NOT NULL,
	mime        TEXT NOT NULL,
	size        INTEGER NOT NULL,
	stored_name TEXT NOT NULL,
	created_at  TEXT NOT NULL
);
CREATE INDEX attachments_issue ON attachments(issue_id);

CREATE TABLE activities (
	id         INTEGER PRIMARY KEY,
	issue_id   INTEGER NOT NULL REFERENCES issues(id) ON DELETE CASCADE,
	user_id    INTEGER REFERENCES users(id) ON DELETE SET NULL,
	action     TEXT NOT NULL,
	field      TEXT NOT NULL DEFAULT '',
	old_value  TEXT NOT NULL DEFAULT '',
	new_value  TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL
);
CREATE INDEX activities_issue ON activities(issue_id, created_at);

CREATE TABLE watchers (
	issue_id INTEGER NOT NULL REFERENCES issues(id) ON DELETE CASCADE,
	user_id  INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
	PRIMARY KEY (issue_id, user_id)
);
`,
	`
CREATE TABLE api_tokens (
	id           INTEGER PRIMARY KEY,
	user_id      INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
	name         TEXT NOT NULL,
	token_hash   TEXT NOT NULL UNIQUE,
	prefix       TEXT NOT NULL,
	created_at   TEXT NOT NULL,
	last_used_at TEXT,
	expires_at   TEXT
);
CREATE INDEX api_tokens_user ON api_tokens(user_id);
`,
	`
ALTER TABLE issues ADD COLUMN estimate REAL;
ALTER TABLE projects ADD COLUMN estimation TEXT NOT NULL DEFAULT 'points';
`,
	`
CREATE TABLE versions (
	id           INTEGER PRIMARY KEY,
	project_id   INTEGER NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
	name         TEXT NOT NULL,
	description  TEXT NOT NULL DEFAULT '',
	release_date TEXT,
	released     INTEGER NOT NULL DEFAULT 0,
	created_at   TEXT NOT NULL,
	UNIQUE (project_id, name)
);
ALTER TABLE issues ADD COLUMN version_id INTEGER REFERENCES versions(id) ON DELETE SET NULL;
CREATE INDEX issues_version ON issues(version_id);
`,
}

func openDB(path string) (*DB, error) {
	dsn := fmt.Sprintf("file:%s?_pragma=journal_mode(WAL)&_pragma=foreign_keys(1)&_pragma=busy_timeout(10000)&_pragma=synchronous(NORMAL)&_txlock=immediate", path)
	sqldb, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	sqldb.SetMaxOpenConns(8)
	sqldb.SetConnMaxIdleTime(5 * time.Minute)
	if err := sqldb.Ping(); err != nil {
		return nil, err
	}
	db := &DB{sqldb}
	if err := db.migrate(); err != nil {
		return nil, fmt.Errorf("migrate: %w", err)
	}
	return db, nil
}

func (db *DB) migrate() error {
	var version int
	if err := db.QueryRow(`PRAGMA user_version`).Scan(&version); err != nil {
		return err
	}
	for i := version; i < len(migrations); i++ {
		tx, err := db.Begin()
		if err != nil {
			return err
		}
		if _, err := tx.Exec(migrations[i]); err != nil {
			tx.Rollback()
			return fmt.Errorf("migration %d: %w", i+1, err)
		}
		if _, err := tx.Exec(fmt.Sprintf(`PRAGMA user_version = %d`, i+1)); err != nil {
			tx.Rollback()
			return err
		}
		if err := tx.Commit(); err != nil {
			return err
		}
	}
	return nil
}

func nowStr() string { return time.Now().UTC().Format(time.RFC3339) }

func nullInt(n sql.NullInt64) *int64 {
	if !n.Valid {
		return nil
	}
	v := n.Int64
	return &v
}

func nullStr(n sql.NullString) *string {
	if !n.Valid {
		return nil
	}
	v := n.String
	return &v
}

// querier is satisfied by *sql.DB and *sql.Tx.
type querier interface {
	Exec(query string, args ...any) (sql.Result, error)
	Query(query string, args ...any) (*sql.Rows, error)
	QueryRow(query string, args ...any) *sql.Row
}

// Package store owns the SQLite database: connection setup, the append-only
// schema migrations (tracked via PRAGMA user_version) and small SQL helpers.
package store

import (
	"database/sql"
	"database/sql/driver"
	"fmt"
	"strings"
	"time"

	"kanban/internal/textx"

	"modernc.org/sqlite"
)

// DB wraps *sql.DB. Writes use BEGIN IMMEDIATE (_txlock=immediate); inside a transaction
// always use the *sql.Tx, never the DB, to avoid stalling on the connection pool.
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
	// 5: issue links (same project only)
	`
CREATE TABLE issue_links (
	id         INTEGER PRIMARY KEY,
	source_id  INTEGER NOT NULL REFERENCES issues(id) ON DELETE CASCADE,
	target_id  INTEGER NOT NULL REFERENCES issues(id) ON DELETE CASCADE,
	type       TEXT NOT NULL CHECK (type IN ('blocks','duplicates','relates')),
	created_by INTEGER REFERENCES users(id) ON DELETE SET NULL,
	created_at TEXT NOT NULL,
	UNIQUE (source_id, target_id, type),
	CHECK (source_id != target_id)
);
CREATE INDEX issue_links_target ON issue_links(target_id);
`,
	// 6: in-app notifications
	`
CREATE TABLE notifications (
	id         INTEGER PRIMARY KEY,
	user_id    INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
	issue_id   INTEGER REFERENCES issues(id) ON DELETE CASCADE,
	actor_id   INTEGER REFERENCES users(id) ON DELETE SET NULL,
	actor_name TEXT NOT NULL DEFAULT '',
	kind       TEXT NOT NULL,
	detail     TEXT NOT NULL DEFAULT '',
	read_at    TEXT,
	created_at TEXT NOT NULL
);
CREATE INDEX notifications_user ON notifications(user_id, created_at);
CREATE INDEX notifications_unread ON notifications(user_id) WHERE read_at IS NULL;
`,
	// 7: GitLab integration (per project, optional)
	`
CREATE TABLE project_gitlab (
	project_id     INTEGER PRIMARY KEY REFERENCES projects(id) ON DELETE CASCADE,
	enabled        INTEGER NOT NULL DEFAULT 0,
	secret_hash    TEXT NOT NULL DEFAULT '',
	secret_prefix  TEXT NOT NULL DEFAULT '',
	repo_url       TEXT NOT NULL DEFAULT '',
	open_lane_id   INTEGER REFERENCES lanes(id) ON DELETE SET NULL,
	merged_lane_id INTEGER REFERENCES lanes(id) ON DELETE SET NULL,
	link_commits   INTEGER NOT NULL DEFAULT 1,
	last_event_at  TEXT
);
CREATE TABLE issue_refs (
	id         INTEGER PRIMARY KEY,
	issue_id   INTEGER NOT NULL REFERENCES issues(id) ON DELETE CASCADE,
	kind       TEXT NOT NULL CHECK (kind IN ('merge_request','commit')),
	ext_id     TEXT NOT NULL,
	title      TEXT NOT NULL DEFAULT '',
	url        TEXT NOT NULL,
	state      TEXT NOT NULL DEFAULT '',
	author     TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL,
	UNIQUE (issue_id, kind, ext_id)
);
CREATE INDEX issue_refs_issue ON issue_refs(issue_id);
`,
	// 8: OIDC / federated login
	`
ALTER TABLE users ADD COLUMN oidc_issuer TEXT;
ALTER TABLE users ADD COLUMN oidc_subject TEXT;
CREATE UNIQUE INDEX users_oidc ON users(oidc_issuer, oidc_subject) WHERE oidc_subject IS NOT NULL;
CREATE TABLE oidc_logins (
	state      TEXT PRIMARY KEY,
	nonce      TEXT NOT NULL,
	verifier   TEXT NOT NULL,
	redirect   TEXT NOT NULL DEFAULT '/',
	created_at TEXT NOT NULL
);
`,
	// 9: app-wide settings (theming: app name, accent color, logo)
	`
CREATE TABLE app_settings (
	key   TEXT PRIMARY KEY,
	value TEXT NOT NULL
);
`,
	// 10: importer bookkeeping — maps external IDs (Jira, OpenProject, JSON, …) to local rows so re-runs update instead of duplicating
	`
CREATE TABLE import_map (
	source      TEXT NOT NULL,
	source_url  TEXT NOT NULL,
	kind        TEXT NOT NULL,
	external_id TEXT NOT NULL,
	local_id    INTEGER NOT NULL,
	PRIMARY KEY (source, source_url, kind, external_id)
);
`,
	// 11: deleted users — the row stays (anonymized, without credentials) so names in comments,
	// attachments and history keep resolving; deleted users are hidden from every list.
	`
ALTER TABLE users ADD COLUMN deleted_at TEXT;
`,
	// 12: per-user board setting — without sprints, done lanes show issues changed in the last N days (0 = all)
	`
ALTER TABLE users ADD COLUMN done_days INTEGER NOT NULL DEFAULT 14;
`,
	// 13: notification e-mails waiting to be sent as one digest per user
	`
CREATE TABLE mail_queue (
	id         INTEGER PRIMARY KEY,
	user_id    INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
	issue_id   INTEGER NOT NULL REFERENCES issues(id) ON DELETE CASCADE,
	actor_name TEXT NOT NULL DEFAULT '',
	kind       TEXT NOT NULL,
	detail     TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL
);
CREATE INDEX mail_queue_user ON mail_queue(user_id, created_at);
`,
	// 14: labels — coloured tags per project, any number per issue
	`
CREATE TABLE labels (
	id         INTEGER PRIMARY KEY,
	project_id INTEGER NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
	name       TEXT NOT NULL COLLATE NOCASE,
	color      TEXT NOT NULL,
	created_at TEXT NOT NULL,
	UNIQUE (project_id, name)
);
CREATE TABLE issue_labels (
	issue_id INTEGER NOT NULL REFERENCES issues(id) ON DELETE CASCADE,
	label_id INTEGER NOT NULL REFERENCES labels(id) ON DELETE CASCADE,
	PRIMARY KEY (issue_id, label_id)
);
CREATE INDEX issue_labels_label ON issue_labels(label_id);
`,
	// 15: issue types per project (Task, Bug, Story …); existing projects get the defaults in their
	// owner's language, existing issues keep no type
	`
CREATE TABLE issue_types (
	id         INTEGER PRIMARY KEY,
	project_id INTEGER NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
	name       TEXT NOT NULL COLLATE NOCASE,
	icon       TEXT NOT NULL,
	color      TEXT NOT NULL,
	position   INTEGER NOT NULL DEFAULT 0,
	is_default INTEGER NOT NULL DEFAULT 0,
	created_at TEXT NOT NULL,
	UNIQUE (project_id, name)
);
ALTER TABLE issues ADD COLUMN type_id INTEGER REFERENCES issue_types(id) ON DELETE SET NULL;
CREATE INDEX issues_type ON issues(type_id);
INSERT INTO issue_types (project_id, name, icon, color, position, is_default, created_at)
	SELECT p.id, CASE WHEN COALESCE((SELECT u.lang FROM project_members m JOIN users u ON u.id = m.user_id
		WHERE m.project_id = p.id AND m.role = 'owner' ORDER BY m.user_id LIMIT 1), 'de') = 'en' THEN 'Task' ELSE 'Aufgabe' END,
		'task', 'blue', 0, 1, strftime('%Y-%m-%dT%H:%M:%SZ', 'now') FROM projects p;
INSERT INTO issue_types (project_id, name, icon, color, position, is_default, created_at)
	SELECT id, 'Bug', 'bug', 'red', 1, 0, strftime('%Y-%m-%dT%H:%M:%SZ', 'now') FROM projects;
INSERT INTO issue_types (project_id, name, icon, color, position, is_default, created_at)
	SELECT id, 'Story', 'story', 'green', 2, 0, strftime('%Y-%m-%dT%H:%M:%SZ', 'now') FROM projects;
`,
	// 16: epics — one issue type per project can be the epic type; issues belong to at most one epic;
	// epics carry an optional start and target date (ISO dates) for the roadmap
	`
ALTER TABLE issue_types ADD COLUMN is_epic INTEGER NOT NULL DEFAULT 0;
ALTER TABLE issues ADD COLUMN epic_id INTEGER REFERENCES issues(id) ON DELETE SET NULL;
ALTER TABLE issues ADD COLUMN start_date TEXT;
ALTER TABLE issues ADD COLUMN target_date TEXT;
CREATE INDEX issues_epic ON issues(epic_id);
`,
	// 17: the address a project's links use (e-mails, GitLab webhook): one of the admin's public
	// addresses, '' = the main public URL
	`ALTER TABLE projects ADD COLUMN base_url TEXT NOT NULL DEFAULT '';`,
	// 18: support boards and the customer portal. A customer is a company; its accounts are users with
	// customer_id set (never project members, so every team route stays closed to them). Support
	// projects give customers access (project_customers); a customer ticket is an epic with
	// customer_id, followed by its contacts (issue_contacts). Comments and attachments are internal
	// unless marked external. issue_log is the machine-readable history for SLA measurement (all
	// projects, written by triggers so every code path is covered). user_tokens: invitations and
	// password resets; portal_mail: durable queue of e-mails to customers.
	`
CREATE TABLE customers (
	id         INTEGER PRIMARY KEY,
	name       TEXT NOT NULL UNIQUE COLLATE NOCASE,
	created_at TEXT NOT NULL
);
ALTER TABLE users ADD COLUMN customer_id INTEGER REFERENCES customers(id);
CREATE INDEX users_customer ON users(customer_id) WHERE customer_id IS NOT NULL;

ALTER TABLE projects ADD COLUMN is_support INTEGER NOT NULL DEFAULT 0;
ALTER TABLE projects ADD COLUMN waiting_lane_id INTEGER REFERENCES lanes(id) ON DELETE SET NULL;
CREATE TABLE project_customers (
	project_id  INTEGER NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
	customer_id INTEGER NOT NULL REFERENCES customers(id) ON DELETE CASCADE,
	PRIMARY KEY (project_id, customer_id)
);
CREATE INDEX project_customers_customer ON project_customers(customer_id);

ALTER TABLE issues ADD COLUMN customer_id INTEGER REFERENCES customers(id) ON DELETE SET NULL;
ALTER TABLE issues ADD COLUMN customer_lane_id INTEGER;
CREATE INDEX issues_customer ON issues(customer_id) WHERE customer_id IS NOT NULL;
CREATE TABLE issue_contacts (
	issue_id INTEGER NOT NULL REFERENCES issues(id) ON DELETE CASCADE,
	user_id  INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
	PRIMARY KEY (issue_id, user_id)
);

ALTER TABLE comments ADD COLUMN visibility TEXT NOT NULL DEFAULT 'internal' CHECK (visibility IN ('internal','external'));
ALTER TABLE attachments ADD COLUMN external INTEGER NOT NULL DEFAULT 0;

CREATE TABLE issue_log (
	id          INTEGER PRIMARY KEY,
	issue_id    INTEGER NOT NULL REFERENCES issues(id) ON DELETE CASCADE,
	kind        TEXT NOT NULL CHECK (kind IN ('lane','comment')),
	lane_id     INTEGER,
	is_done     INTEGER NOT NULL DEFAULT 0,
	comment_id  INTEGER,
	external    INTEGER NOT NULL DEFAULT 0,
	by_customer INTEGER NOT NULL DEFAULT 0,
	at          TEXT NOT NULL
);
CREATE INDEX issue_log_issue ON issue_log(issue_id, id);
CREATE TRIGGER issue_log_created AFTER INSERT ON issues BEGIN
	INSERT INTO issue_log (issue_id, kind, lane_id, is_done, at)
	VALUES (NEW.id, 'lane', NEW.lane_id, COALESCE((SELECT is_done FROM lanes WHERE id = NEW.lane_id), 0), NEW.created_at);
END;
CREATE TRIGGER issue_log_moved AFTER UPDATE OF lane_id ON issues WHEN NEW.lane_id != OLD.lane_id BEGIN
	INSERT INTO issue_log (issue_id, kind, lane_id, is_done, at)
	VALUES (NEW.id, 'lane', NEW.lane_id, COALESCE((SELECT is_done FROM lanes WHERE id = NEW.lane_id), 0),
		CASE WHEN NEW.updated_at IS NOT OLD.updated_at THEN NEW.updated_at ELSE strftime('%Y-%m-%dT%H:%M:%SZ', 'now') END);
END;
CREATE TRIGGER issue_log_done AFTER UPDATE OF is_done ON lanes WHEN NEW.is_done != OLD.is_done BEGIN
	INSERT INTO issue_log (issue_id, kind, lane_id, is_done, at)
	SELECT id, 'lane', NEW.id, NEW.is_done, strftime('%Y-%m-%dT%H:%M:%SZ', 'now') FROM issues WHERE lane_id = NEW.id;
END;
CREATE TRIGGER issue_log_comment AFTER INSERT ON comments BEGIN
	INSERT INTO issue_log (issue_id, kind, comment_id, external, by_customer, at)
	VALUES (NEW.issue_id, 'comment', NEW.id, NEW.visibility = 'external',
		COALESCE((SELECT customer_id IS NOT NULL FROM users WHERE id = NEW.user_id), 0), NEW.created_at);
END;

CREATE TABLE user_tokens (
	id         INTEGER PRIMARY KEY,
	user_id    INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
	purpose    TEXT NOT NULL CHECK (purpose IN ('invite','reset')),
	token_hash TEXT NOT NULL UNIQUE,
	expires_at TEXT NOT NULL,
	created_at TEXT NOT NULL
);
CREATE INDEX user_tokens_user ON user_tokens(user_id);

CREATE TABLE portal_mail (
	id         INTEGER PRIMARY KEY,
	user_id    INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
	issue_id   INTEGER NOT NULL REFERENCES issues(id) ON DELETE CASCADE,
	kind       TEXT NOT NULL,
	actor_name TEXT NOT NULL DEFAULT '',
	detail     TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL,
	attempts   INTEGER NOT NULL DEFAULT 0,
	next_at    TEXT NOT NULL
);
CREATE INDEX portal_mail_next ON portal_mail(next_at);
`,
	// 19: a customer ticket's conversation (replies, shared files) belongs to one customer: it never
	// moves to another customer (conversation_customer_id). Replies of customers stay marked as such
	// when their account is gone or was not imported (comments.from_customer).
	`
ALTER TABLE issues ADD COLUMN conversation_customer_id INTEGER REFERENCES customers(id) ON DELETE SET NULL;
UPDATE issues SET conversation_customer_id = customer_id WHERE customer_id IS NOT NULL;
ALTER TABLE comments ADD COLUMN from_customer INTEGER NOT NULL DEFAULT 0;
UPDATE comments SET from_customer = 1 WHERE user_id IN (SELECT id FROM users WHERE customer_id IS NOT NULL);
DROP TRIGGER issue_log_comment;
CREATE TRIGGER issue_log_comment AFTER INSERT ON comments BEGIN
	INSERT INTO issue_log (issue_id, kind, comment_id, external, by_customer, at)
	VALUES (NEW.issue_id, 'comment', NEW.id, NEW.visibility = 'external',
		NEW.from_customer OR COALESCE((SELECT customer_id IS NOT NULL FROM users WHERE id = NEW.user_id), 0), NEW.created_at);
END;
`,
	// 20: issue_log ids never come back (AUTOINCREMENT): readers keep a cursor on them, and without it
	// SQLite reuses the ids of rows deleted with their issue. customer_done: whether the lane the
	// customer last heard of was done (a lane can be made done without anyone moving the ticket).
	`
DROP TRIGGER issue_log_created;
DROP TRIGGER issue_log_moved;
DROP TRIGGER issue_log_done;
DROP TRIGGER issue_log_comment;
CREATE TABLE issue_log_v2 (
	id          INTEGER PRIMARY KEY AUTOINCREMENT,
	issue_id    INTEGER NOT NULL REFERENCES issues(id) ON DELETE CASCADE,
	kind        TEXT NOT NULL CHECK (kind IN ('lane','comment')),
	lane_id     INTEGER,
	is_done     INTEGER NOT NULL DEFAULT 0,
	comment_id  INTEGER,
	external    INTEGER NOT NULL DEFAULT 0,
	by_customer INTEGER NOT NULL DEFAULT 0,
	at          TEXT NOT NULL
);
INSERT INTO issue_log_v2 (id, issue_id, kind, lane_id, is_done, comment_id, external, by_customer, at)
	SELECT id, issue_id, kind, lane_id, is_done, comment_id, external, by_customer, at FROM issue_log;
DROP TABLE issue_log;
ALTER TABLE issue_log_v2 RENAME TO issue_log;
CREATE INDEX issue_log_issue ON issue_log(issue_id, id);
CREATE TRIGGER issue_log_created AFTER INSERT ON issues BEGIN
	INSERT INTO issue_log (issue_id, kind, lane_id, is_done, at)
	VALUES (NEW.id, 'lane', NEW.lane_id, COALESCE((SELECT is_done FROM lanes WHERE id = NEW.lane_id), 0), NEW.created_at);
END;
CREATE TRIGGER issue_log_moved AFTER UPDATE OF lane_id ON issues WHEN NEW.lane_id != OLD.lane_id BEGIN
	INSERT INTO issue_log (issue_id, kind, lane_id, is_done, at)
	VALUES (NEW.id, 'lane', NEW.lane_id, COALESCE((SELECT is_done FROM lanes WHERE id = NEW.lane_id), 0),
		CASE WHEN NEW.updated_at IS NOT OLD.updated_at THEN NEW.updated_at ELSE strftime('%Y-%m-%dT%H:%M:%SZ', 'now') END);
END;
CREATE TRIGGER issue_log_done AFTER UPDATE OF is_done ON lanes WHEN NEW.is_done != OLD.is_done BEGIN
	INSERT INTO issue_log (issue_id, kind, lane_id, is_done, at)
	SELECT id, 'lane', NEW.id, NEW.is_done, strftime('%Y-%m-%dT%H:%M:%SZ', 'now') FROM issues WHERE lane_id = NEW.id;
END;
CREATE TRIGGER issue_log_comment AFTER INSERT ON comments BEGIN
	INSERT INTO issue_log (issue_id, kind, comment_id, external, by_customer, at)
	VALUES (NEW.issue_id, 'comment', NEW.id, NEW.visibility = 'external',
		NEW.from_customer OR COALESCE((SELECT customer_id IS NOT NULL FROM users WHERE id = NEW.user_id), 0), NEW.created_at);
END;
ALTER TABLE issues ADD COLUMN customer_done INTEGER;
UPDATE issues SET customer_done = (SELECT is_done FROM lanes WHERE id = issues.customer_lane_id) WHERE customer_lane_id IS NOT NULL;
`,
	// 21: an epic can start the day after the release before its version ("from previous release"):
	// start_date stays empty then and the start is computed where it is shown.
	`ALTER TABLE issues ADD COLUMN start_after_release INTEGER NOT NULL DEFAULT 0;`,
	// 22: a password an admin set is temporary: the user chooses a new one before anything else.
	`ALTER TABLE users ADD COLUMN must_change_password INTEGER NOT NULL DEFAULT 0;`,
}

// contains_word(text, query) is textx.ContainsWord in SQL: the query at the start of a word, case
// ignored for every letter (SQLite's LIKE folds only A–Z and matches inside words). NULL text is 0.
func init() {
	sqlite.MustRegisterDeterministicScalarFunction("contains_word", 2, func(_ *sqlite.FunctionContext, args []driver.Value) (driver.Value, error) {
		text, query := sqlText(args[0]), sqlText(args[1])
		if textx.ContainsWord(text, query) {
			return int64(1), nil
		}
		return int64(0), nil
	})
}

func sqlText(v driver.Value) string {
	switch v := v.(type) {
	case string:
		return v
	case []byte:
		return string(v)
	}
	return ""
}

// Open opens (or creates) the SQLite database at path and applies pending migrations.
func Open(path string) (*DB, error) {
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

// Now returns the current UTC time in the RFC 3339 format stored in the database.
func Now() string { return time.Now().UTC().Format(time.RFC3339) }

// NullInt converts a nullable integer column to a pointer (nil for NULL).
func NullInt(n sql.NullInt64) *int64 {
	if !n.Valid {
		return nil
	}
	v := n.Int64
	return &v
}

// NullStr converts a nullable text column to a pointer (nil for NULL).
func NullStr(n sql.NullString) *string {
	if !n.Valid {
		return nil
	}
	v := n.String
	return &v
}

// Querier is satisfied by *sql.DB and *sql.Tx, so helpers work inside and outside transactions.
type Querier interface {
	Exec(query string, args ...any) (sql.Result, error)
	Query(query string, args ...any) (*sql.Rows, error)
	QueryRow(query string, args ...any) *sql.Row
}

// Tx runs fn inside a transaction and commits it when fn returns nil; otherwise (also when fn
// panics) it rolls back, so the connection and the write lock are never left behind.
func (db *DB) Tx(fn func(tx *sql.Tx) error) error {
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback() // no-op after Commit
	if err := fn(tx); err != nil {
		return err
	}
	return tx.Commit()
}

// SchemaVersion returns the number of migrations known to this binary.
func SchemaVersion() int { return len(migrations) }

// IsUniqueErr reports whether err is a SQLite UNIQUE constraint violation.
func IsUniqueErr(err error) bool {
	return err != nil && strings.Contains(err.Error(), "UNIQUE constraint failed")
}

// Scanner is what row scan functions take: a *sql.Row or *sql.Rows.
type Scanner = interface{ Scan(...any) error }

// ScanAll runs query and scans every row with scan; the result is never nil (an empty JSON list).
func ScanAll[T any](q Querier, scan func(Scanner) (T, error), query string, args ...any) ([]T, error) {
	rows, err := q.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []T{}
	for rows.Next() {
		v, err := scan(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// IDs runs a single-column query and returns all values (never nil). The rows are read completely
// and closed before it returns, so the caller may write in the same transaction afterwards.
func IDs(q Querier, query string, args ...any) ([]int64, error) {
	rows, err := q.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	ids := []int64{}
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// ScalarString runs a single-column, single-row query for id and returns the string value,
// or "" when id is nil or nothing matched (used for display names in activity entries).
func ScalarString(q Querier, query string, id *int64) string {
	if id == nil {
		return ""
	}
	var s string
	_ = q.QueryRow(query, *id).Scan(&s)
	return s
}

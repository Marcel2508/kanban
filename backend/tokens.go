package main

import (
	"database/sql"
	"errors"
	"net/http"
	"strings"
	"time"
)

// Personal API tokens for scripts and AI agents (REST with Bearer auth and MCP).
// The plaintext token is shown exactly once; only its SHA-256 is stored.

const tokenPrefix = "kb_"

const maxTokensPerUser = 50

type APIToken struct {
	ID         int64   `json:"id"`
	Name       string  `json:"name"`
	Prefix     string  `json:"prefix"`
	CreatedAt  string  `json:"created_at"`
	LastUsedAt *string `json:"last_used_at"`
	ExpiresAt  *string `json:"expires_at"`
}

func bearerToken(r *http.Request) string {
	h := r.Header.Get("Authorization")
	if len(h) > 7 && strings.EqualFold(h[:7], "Bearer ") {
		return strings.TrimSpace(h[7:])
	}
	return ""
}

// tokenUser resolves a Bearer token to its (active) user. nil means "not authenticated".
func (a *App) tokenUser(token string) (*User, error) {
	if !strings.HasPrefix(token, tokenPrefix) {
		return nil, nil
	}
	var id, uid int64
	var exp, last sql.NullString
	err := a.db.QueryRow(`SELECT id, user_id, expires_at, last_used_at FROM api_tokens WHERE token_hash = ?`, hashToken(token)).Scan(&id, &uid, &exp, &last)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	now := nowStr()
	if exp.Valid && exp.String < now {
		return nil, nil
	}
	u, err := a.userByID(a.db, uid)
	if err != nil {
		if errors.Is(err, errNotFound) {
			return nil, nil
		}
		return nil, err
	}
	if !u.IsActive {
		return nil, nil
	}
	// Throttle last_used_at writes to once per minute.
	if !last.Valid || last.String < time.Now().UTC().Add(-time.Minute).Format(time.RFC3339) {
		_, _ = a.db.Exec(`UPDATE api_tokens SET last_used_at = ? WHERE id = ?`, now, id)
	}
	return u, nil
}

func (a *App) listTokens(w http.ResponseWriter, r *http.Request, u *User) error {
	rows, err := a.db.Query(`SELECT id, name, prefix, created_at, last_used_at, expires_at FROM api_tokens WHERE user_id = ? ORDER BY created_at DESC, id DESC`, u.ID)
	if err != nil {
		return err
	}
	defer rows.Close()
	out := []APIToken{}
	for rows.Next() {
		var t APIToken
		var last, exp sql.NullString
		if err := rows.Scan(&t.ID, &t.Name, &t.Prefix, &t.CreatedAt, &last, &exp); err != nil {
			return err
		}
		t.LastUsedAt, t.ExpiresAt = nullStr(last), nullStr(exp)
		out = append(out, t)
	}
	writeJSON(w, 200, out)
	return rows.Err()
}

// Token management requires a browser session: a leaked token must not mint new ones.
func sessionOnly(r *http.Request) error {
	if bearerToken(r) != "" {
		return errStatus(403, "session_required", "API tokens can only be managed from the web UI")
	}
	return nil
}

func (a *App) createToken(w http.ResponseWriter, r *http.Request, u *User) error {
	if err := sessionOnly(r); err != nil {
		return err
	}
	var in struct {
		Name          string `json:"name"`
		ExpiresInDays int    `json:"expires_in_days"` // 0 = never
	}
	if err := decode(r, &in); err != nil {
		return err
	}
	in.Name = cleanName(in.Name)
	if in.Name == "" {
		return badRequest("name required")
	}
	if r := []rune(in.Name); len(r) > 80 {
		in.Name = string(r[:80])
	}
	if in.ExpiresInDays < 0 || in.ExpiresInDays > 3650 {
		return badRequest("expires_in_days must be between 0 (never) and 3650")
	}
	var count int
	if err := a.db.QueryRow(`SELECT COUNT(*) FROM api_tokens WHERE user_id = ?`, u.ID).Scan(&count); err != nil {
		return err
	}
	if count >= maxTokensPerUser {
		return errStatus(400, "too_many_tokens", "token limit reached; revoke unused tokens first")
	}
	var exp *string
	if in.ExpiresInDays > 0 {
		e := time.Now().UTC().AddDate(0, 0, in.ExpiresInDays).Format(time.RFC3339)
		exp = &e
	}
	token := tokenPrefix + randomHex(24)
	prefix := token[:len(tokenPrefix)+6]
	now := nowStr()
	res, err := a.db.Exec(`INSERT INTO api_tokens (user_id, name, token_hash, prefix, created_at, expires_at) VALUES (?, ?, ?, ?, ?, ?)`,
		u.ID, in.Name, hashToken(token), prefix, now, exp)
	if err != nil {
		return err
	}
	id, _ := res.LastInsertId()
	writeJSON(w, 201, map[string]any{
		"token":   token, // shown once
		"details": APIToken{ID: id, Name: in.Name, Prefix: prefix, CreatedAt: now, ExpiresAt: exp},
	})
	return nil
}

func (a *App) deleteToken(w http.ResponseWriter, r *http.Request, u *User) error {
	if err := sessionOnly(r); err != nil {
		return err
	}
	id, err := pathInt(r, "id")
	if err != nil {
		return err
	}
	res, err := a.db.Exec(`DELETE FROM api_tokens WHERE id = ? AND user_id = ?`, id, u.ID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return errNotFound
	}
	writeJSON(w, 200, map[string]any{"ok": true})
	return nil
}

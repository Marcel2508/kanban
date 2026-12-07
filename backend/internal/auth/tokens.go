package auth

import (
	"database/sql"
	"errors"
	"kanban/internal/access"
	"kanban/internal/clock"
	"kanban/internal/domain"
	"kanban/internal/httpx"
	"kanban/internal/store"
	"kanban/internal/textx"
	"kanban/internal/tokenutil"
	"net/http"
	"strings"
	"time"
)

// Personal API tokens for scripts and AI agents (REST with Bearer auth and MCP).
// The plaintext token is shown exactly once; only its SHA-256 is stored.

// TokenPrefix starts every API token (recognizable in logs and secret scanners).
const TokenPrefix = "kb_"

const maxTokensPerUser = 50

// BearerToken returns the token of an "Authorization: Bearer" header, or "".
func BearerToken(r *http.Request) string {
	h := r.Header.Get("Authorization")
	if len(h) > 7 && strings.EqualFold(h[:7], "Bearer ") {
		return strings.TrimSpace(h[7:])
	}
	return ""
}

// tokenUser resolves a Bearer token to its (active) user. nil means "not authenticated".
// TokenUser resolves a Bearer token to its active user; nil means "not authenticated".
func (svc *Service) TokenUser(token string) (*domain.User, error) {
	if !strings.HasPrefix(token, TokenPrefix) {
		return nil, nil
	}
	var id, uid int64
	var exp, last sql.NullString
	err := svc.DB.QueryRow(`SELECT id, user_id, expires_at, last_used_at FROM api_tokens WHERE token_hash = ?`, tokenutil.Hash(token)).Scan(&id, &uid, &exp, &last)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	now := clock.Stamp(svc.Clock)
	if exp.Valid && exp.String < now {
		return nil, nil
	}
	u, err := access.UserByID(svc.DB, uid)
	if err != nil {
		if errors.Is(err, httpx.ErrNotFound) {
			return nil, nil
		}
		return nil, err
	}
	if !u.IsActive || u.IsCustomer() {
		// Customer accounts can't create tokens; a token of one never authenticates.
		return nil, nil
	}
	// Throttle last_used_at writes to once per minute.
	if !last.Valid || last.String < svc.Clock.Now().UTC().Add(-time.Minute).Format(time.RFC3339) {
		_, _ = svc.DB.Exec(`UPDATE api_tokens SET last_used_at = ? WHERE id = ?`, now, id)
	}
	return u, nil
}

// ListTokens lists the caller's API tokens (never the token values).
func (svc *Service) ListTokens(w http.ResponseWriter, r *http.Request, u *domain.User) error {
	rows, err := svc.DB.Query(`SELECT id, name, prefix, created_at, last_used_at, expires_at FROM api_tokens WHERE user_id = ? ORDER BY created_at DESC, id DESC`, u.ID)
	if err != nil {
		return err
	}
	defer rows.Close()
	out := []domain.APIToken{}
	for rows.Next() {
		var t domain.APIToken
		var last, exp sql.NullString
		if err := rows.Scan(&t.ID, &t.Name, &t.Prefix, &t.CreatedAt, &last, &exp); err != nil {
			return err
		}
		t.LastUsedAt, t.ExpiresAt = store.NullStr(last), store.NullStr(exp)
		out = append(out, t)
	}
	httpx.WriteJSON(w, 200, out)
	return rows.Err()
}

// Token management requires a browser session: a leaked token must not mint new ones.
func sessionOnly(r *http.Request) error {
	if BearerToken(r) != "" {
		return httpx.NewError(403, "session_required", "API tokens can only be managed from the web UI")
	}
	return nil
}

// CreateToken creates an API token; the plaintext is returned once (session only).
func (svc *Service) CreateToken(w http.ResponseWriter, r *http.Request, u *domain.User) error {
	if err := sessionOnly(r); err != nil {
		return err
	}
	var in struct {
		Name          string `json:"name"`
		ExpiresInDays int    `json:"expires_in_days"` // 0 = never
	}
	if err := httpx.Decode(r, &in); err != nil {
		return err
	}
	in.Name = textx.CleanName(in.Name)
	if in.Name == "" {
		return httpx.BadRequest("name required")
	}
	if r := []rune(in.Name); len(r) > 80 {
		in.Name = string(r[:80])
	}
	if in.ExpiresInDays < 0 || in.ExpiresInDays > 3650 {
		return httpx.BadRequest("expires_in_days must be between 0 (never) and 3650")
	}
	var count int
	if err := svc.DB.QueryRow(`SELECT COUNT(*) FROM api_tokens WHERE user_id = ?`, u.ID).Scan(&count); err != nil {
		return err
	}
	if count >= maxTokensPerUser {
		return httpx.NewError(400, "too_many_tokens", "token limit reached; revoke unused tokens first")
	}
	var exp *string
	if in.ExpiresInDays > 0 {
		e := svc.Clock.Now().UTC().AddDate(0, 0, in.ExpiresInDays).Format(time.RFC3339)
		exp = &e
	}
	token := TokenPrefix + tokenutil.RandomHex(24)
	prefix := token[:len(TokenPrefix)+6]
	now := clock.Stamp(svc.Clock)
	res, err := svc.DB.Exec(`INSERT INTO api_tokens (user_id, name, token_hash, prefix, created_at, expires_at) VALUES (?, ?, ?, ?, ?, ?)`,
		u.ID, in.Name, tokenutil.Hash(token), prefix, now, exp)
	if err != nil {
		return err
	}
	id, _ := res.LastInsertId()
	httpx.WriteJSON(w, 201, map[string]any{
		"token":   token, // shown once
		"details": domain.APIToken{ID: id, Name: in.Name, Prefix: prefix, CreatedAt: now, ExpiresAt: exp},
	})
	return nil
}

// DeleteToken revokes one of the caller's tokens (session only).
func (svc *Service) DeleteToken(w http.ResponseWriter, r *http.Request, u *domain.User) error {
	if err := sessionOnly(r); err != nil {
		return err
	}
	id, err := httpx.PathInt(r, "id")
	if err != nil {
		return err
	}
	res, err := svc.DB.Exec(`DELETE FROM api_tokens WHERE id = ? AND user_id = ?`, id, u.ID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return httpx.ErrNotFound
	}
	httpx.WriteJSON(w, 200, map[string]any{"ok": true})
	return nil
}

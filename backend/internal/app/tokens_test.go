package app

import (
	"bytes"
	"kanban/internal/auth"
	"kanban/internal/domain"
	"kanban/internal/tokenutil"
	"strings"
	"testing"
)

func TestAPITokens(t *testing.T) {
	f := newFixture(t)

	var created struct {
		Token   string          `json:"token"`
		Details domain.APIToken `json:"details"`
	}
	f.member.must("POST", "/api/me/tokens", map[string]any{"name": "  Claude agent  "}, 201, &created)
	tok := created.Token
	if !strings.HasPrefix(tok, auth.TokenPrefix) || len(tok) < 40 {
		t.Fatalf("token format: %q", tok)
	}
	if created.Details.Name != "Claude agent" || created.Details.Prefix != tok[:len(auth.TokenPrefix)+6] || created.Details.ExpiresAt != nil {
		t.Fatalf("details = %+v", created.Details)
	}

	// Only the hash is stored.
	var stored string
	if err := f.app.db.QueryRow(`SELECT token_hash FROM api_tokens WHERE id = ?`, created.Details.ID).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if stored == tok || stored != tokenutil.Hash(tok) {
		t.Fatalf("stored hash %q for token", stored)
	}

	// The plaintext never appears in the list.
	code, data := f.member.do("GET", "/api/me/tokens", nil)
	if code != 200 || bytes.Contains(data, []byte(tok)) {
		t.Fatalf("list: %d, leaks token: %v", code, bytes.Contains(data, []byte(tok)))
	}
	var list []domain.APIToken
	mustJSON(t, data, &list)
	if len(list) != 1 || list[0].ID != created.Details.ID {
		t.Fatalf("list = %+v", list)
	}
	// Tokens are per user.
	var ownerList []domain.APIToken
	f.owner.must("GET", "/api/me/tokens", nil, 200, &ownerList)
	if len(ownerList) != 0 {
		t.Fatalf("owner sees foreign tokens: %+v", ownerList)
	}

	if code, _ := f.member.do("POST", "/api/me/tokens", map[string]any{"name": " "}); code != 400 {
		t.Fatalf("empty name: %d", code)
	}

	// Bearer auth works for reads and for mutations without X-Requested-With.
	bc := f.bearerClient(tok)
	var me Me
	bc.must("GET", "/api/me", nil, 200, &me)
	if me.User.Username != "mia" {
		t.Fatalf("bearer user = %s", me.User.Username)
	}
	f.createIssue(bc, map[string]any{"title": "via token"})
	f.member.must("GET", "/api/me/tokens", nil, 200, &list)
	if list[0].LastUsedAt == nil {
		t.Fatal("last_used_at not recorded")
	}

	// A token cannot manage tokens.
	for _, req := range []struct{ m, p string }{{"POST", "/api/me/tokens"}, {"DELETE", "/api/me/tokens/" + itoa(created.Details.ID)}} {
		code, data := bc.do(req.m, req.p, map[string]any{"name": "evil"})
		if code != 403 || errCode(data) != "session_required" {
			t.Fatalf("%s %s with bearer: %d %s", req.m, req.p, code, data)
		}
	}

	// Others cannot delete it; the owner can, after which it stops working.
	if code, _ := f.owner.do("DELETE", "/api/me/tokens/"+itoa(created.Details.ID), nil); code != 404 {
		t.Fatalf("foreign delete: %d", code)
	}
	f.member.must("DELETE", "/api/me/tokens/"+itoa(created.Details.ID), nil, 200, nil)
	if code, _ := bc.do("GET", "/api/me", nil); code != 401 {
		t.Fatalf("deleted token still valid: %d", code)
	}
}

func TestAPITokenRejected(t *testing.T) {
	f := newFixture(t)
	expiring := ""
	{
		var res struct {
			Token   string          `json:"token"`
			Details domain.APIToken `json:"details"`
		}
		f.member.must("POST", "/api/me/tokens", map[string]any{"name": "short", "expires_in_days": 1}, 201, &res)
		if res.Details.ExpiresAt == nil {
			t.Fatal("expires_at not set")
		}
		expiring = res.Token
		f.bearerClient(expiring).must("GET", "/api/me", nil, 200, nil)
		if _, err := f.app.db.Exec(`UPDATE api_tokens SET expires_at = '2000-01-01T00:00:00Z' WHERE id = ?`, res.Details.ID); err != nil {
			t.Fatal(err)
		}
	}
	viewerTok := newToken(t, f.viewer, "v")
	f.admin.must("PATCH", "/api/users/"+itoa(f.uid["vic"]), map[string]any{"is_active": false}, 200, nil)

	for name, tok := range map[string]string{
		"expired":       expiring,
		"inactive user": viewerTok,
		"unknown":       auth.TokenPrefix + strings.Repeat("0", 48),
		"no prefix":     "abc",
		"session value": "deadbeef",
	} {
		if code, _ := f.bearerClient(tok).do("GET", "/api/me", nil); code != 401 {
			t.Errorf("%s token: %d", name, code)
		}
	}
}

// Bearer tokens act with exactly the owner's project permissions.
func TestAPITokenPermissions(t *testing.T) {
	f := newFixture(t)
	viewer := f.bearerClient(newToken(t, f.viewer, "v"))
	outsider := f.bearerClient(newToken(t, f.outsider, "o"))
	f.createIssue(f.member, map[string]any{"title": "x"})

	viewer.must("GET", "/api/issues/WEB-1", nil, 200, nil)
	if code, _ := viewer.do("POST", "/api/projects/WEB/issues", map[string]any{"title": "y"}); code != 403 {
		t.Fatalf("viewer token creates issue: %d", code)
	}
	if code, _ := outsider.do("GET", "/api/issues/WEB-1", nil); code != 404 {
		t.Fatalf("outsider token reads issue: %d", code)
	}
	if code, _ := outsider.do("GET", "/api/users", nil); code != 403 {
		t.Fatalf("outsider token lists users: %d", code)
	}
}

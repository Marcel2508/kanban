package main

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
)

// glHook posts a GitLab webhook delivery.
func glHook(t *testing.T, e *tenv, key, token, event string, payload any) (int, []byte) {
	t.Helper()
	var body []byte
	switch p := payload.(type) {
	case []byte:
		body = p
	default:
		var err error
		if body, err = json.Marshal(payload); err != nil {
			t.Fatal(err)
		}
	}
	req, _ := http.NewRequest("POST", e.srv.URL+"/api/webhooks/gitlab/"+key, bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("X-Gitlab-Token", token)
	}
	if event != "" {
		req.Header.Set("X-Gitlab-Event", event)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	data, _ := io.ReadAll(res.Body)
	return res.StatusCode, data
}

func mrEvent(title, action, state string, iid int, url string) map[string]any {
	return map[string]any{
		"object_kind": "merge_request",
		"user":        map[string]any{"name": "Gina Git", "username": "gina"},
		"project":     map[string]any{"path_with_namespace": "acme/web"},
		"object_attributes": map[string]any{
			"iid": iid, "title": title, "description": "", "source_branch": "feature/x",
			"state": state, "action": action, "url": url,
		},
	}
}

// setupGitLab enables the integration for WEB (open → Review, merged → Done) and returns the secret.
func setupGitLab(t *testing.T, f *fixture) string {
	t.Helper()
	var sec struct {
		Secret string `json:"secret"`
	}
	f.owner.must("POST", "/api/projects/WEB/gitlab/secret", nil, 200, &sec)
	f.owner.must("PUT", "/api/projects/WEB/gitlab", map[string]any{
		"enabled": true, "open_lane_id": f.lanes[2].ID, "merged_lane_id": f.lanes[3].ID,
	}, 200, nil)
	return sec.Secret
}

func refsOf(t *testing.T, c *client, key string) []IssueRef {
	t.Helper()
	var refs []IssueRef
	c.must("GET", "/api/issues/"+key+"/refs", nil, 200, &refs)
	return refs
}

func TestGitLabSettingsAuthz(t *testing.T) {
	f := newFixture(t)
	var s GitLabSettings
	f.viewer.must("GET", "/api/projects/WEB/gitlab", nil, 200, &s)
	if s.Enabled || s.SecretSet || s.Configured || !s.LinkCommits {
		t.Fatalf("defaults: %+v", s)
	}
	if s.MergedLaneID == nil || *s.MergedLaneID != f.lanes[3].ID {
		t.Fatalf("default merged lane should be the done lane: %+v", s.MergedLaneID)
	}
	if s.WebhookURL != "http://kanban.test/api/webhooks/gitlab/WEB" {
		t.Fatalf("webhook url %q", s.WebhookURL)
	}
	if st, _ := f.outsider.do("GET", "/api/projects/WEB/gitlab", nil); st != 404 {
		t.Fatalf("outsider GET: %d", st)
	}
	for _, c := range []*client{f.member, f.viewer, f.outsider} {
		if st, _ := c.do("PUT", "/api/projects/WEB/gitlab", map[string]any{"enabled": true}); st != 403 && st != 404 {
			t.Fatalf("non-owner PUT: %d", st)
		}
		if st, _ := c.do("POST", "/api/projects/WEB/gitlab/secret", nil); st != 403 && st != 404 {
			t.Fatalf("non-owner rotate: %d", st)
		}
	}

	// lane of another project is rejected
	var other Project
	f.admin.must("POST", "/api/projects", map[string]any{"key": "OPS", "name": "Ops"}, 201, &other)
	var opd projectData
	f.admin.must("GET", "/api/projects/OPS", nil, 200, &opd)
	if st, _ := f.owner.do("PUT", "/api/projects/WEB/gitlab", map[string]any{"open_lane_id": opd.Lanes[0].ID}); st != 400 {
		t.Fatalf("foreign lane: %d", st)
	}
	for _, bad := range []string{"javascript:alert(1)", "ftp://x.test/repo", "not a url"} {
		if st, data := f.owner.do("PUT", "/api/projects/WEB/gitlab", map[string]any{"repo_url": bad}); st != 400 {
			t.Fatalf("repo_url %q: %d %s", bad, st, data)
		}
	}

	f.owner.must("PUT", "/api/projects/WEB/gitlab", map[string]any{
		"enabled": true, "repo_url": "https://gitlab.example.com/acme/web", "open_lane_id": f.lanes[1].ID,
		"merged_lane_id": nil, "link_commits": false,
	}, 200, &s)
	if !s.Enabled || s.RepoURL != "https://gitlab.example.com/acme/web" || s.OpenLaneID == nil || *s.OpenLaneID != f.lanes[1].ID ||
		s.MergedLaneID != nil || s.LinkCommits || !s.Configured {
		t.Fatalf("after update: %+v", s)
	}
	// partial update keeps other fields
	f.owner.must("PUT", "/api/projects/WEB/gitlab", map[string]any{"link_commits": true}, 200, &s)
	if !s.Enabled || s.OpenLaneID == nil || !s.LinkCommits {
		t.Fatalf("partial update: %+v", s)
	}
	// admins are owners everywhere
	f.admin.must("PUT", "/api/projects/WEB/gitlab", map[string]any{"enabled": false}, 200, nil)
}

func TestGitLabSecretRotation(t *testing.T) {
	f := newFixture(t)
	var res struct {
		Secret   string         `json:"secret"`
		Settings GitLabSettings `json:"settings"`
	}
	f.owner.must("POST", "/api/projects/WEB/gitlab/secret", nil, 200, &res)
	if !strings.HasPrefix(res.Secret, "glwh_") || len(res.Secret) < 40 || !res.Settings.SecretSet || !strings.HasPrefix(res.Secret, res.Settings.SecretPrefix) {
		t.Fatalf("rotate: %+v", res)
	}
	var stored string
	f.app.db.QueryRow(`SELECT secret_hash FROM project_gitlab WHERE project_id = ?`, f.pid).Scan(&stored)
	if stored == res.Secret || stored != hashToken(res.Secret) {
		t.Fatal("secret must be stored hashed")
	}
	// GET never returns the secret
	_, data := f.owner.do("GET", "/api/projects/WEB/gitlab", nil)
	if bytes.Contains(data, []byte(res.Secret)) || bytes.Contains(data, []byte(stored)) {
		t.Fatal("settings leak the secret")
	}
	first := res.Secret
	f.owner.must("PUT", "/api/projects/WEB/gitlab", map[string]any{"enabled": true}, 200, nil)
	if st, _ := glHook(t, f.tenv, "WEB", first, "Push Hook", map[string]any{"commits": []any{}}); st != 200 {
		t.Fatalf("first secret: %d", st)
	}
	f.owner.must("POST", "/api/projects/WEB/gitlab/secret", nil, 200, &res)
	if st, _ := glHook(t, f.tenv, "WEB", first, "Push Hook", map[string]any{"commits": []any{}}); st != 401 {
		t.Fatalf("old secret after rotation: %d", st)
	}
	if st, _ := glHook(t, f.tenv, "WEB", res.Secret, "Push Hook", map[string]any{"commits": []any{}}); st != 200 {
		t.Fatalf("new secret: %d", st)
	}
}

func TestGitLabWebhookAuth(t *testing.T) {
	f := newFixture(t)
	empty := map[string]any{"commits": []any{}}
	// not configured at all
	if st, _ := glHook(t, f.tenv, "WEB", "glwh_x", "Push Hook", empty); st != 401 {
		t.Fatalf("unconfigured: %d", st)
	}
	var sec struct {
		Secret string `json:"secret"`
	}
	f.owner.must("POST", "/api/projects/WEB/gitlab/secret", nil, 200, &sec)
	// secret exists but integration disabled
	if st, _ := glHook(t, f.tenv, "WEB", sec.Secret, "Push Hook", empty); st != 401 {
		t.Fatalf("disabled: %d", st)
	}
	f.owner.must("PUT", "/api/projects/WEB/gitlab", map[string]any{"enabled": true}, 200, nil)

	stMissing, bMissing := glHook(t, f.tenv, "WEB", "", "Push Hook", empty)
	stWrong, bWrong := glHook(t, f.tenv, "WEB", sec.Secret+"x", "Push Hook", empty)
	stUnknown, bUnknown := glHook(t, f.tenv, "NOPE", sec.Secret, "Push Hook", empty)
	if stMissing != 401 || stWrong != 401 || stUnknown != 401 {
		t.Fatalf("statuses: missing %d wrong %d unknown %d", stMissing, stWrong, stUnknown)
	}
	if !bytes.Equal(bWrong, bUnknown) || !bytes.Equal(bMissing, bUnknown) {
		t.Fatalf("unknown project distinguishable from bad token: %s vs %s", bWrong, bUnknown)
	}
	// session cookies are no substitute for the token
	if st, _ := f.owner.do("POST", "/api/webhooks/gitlab/WEB", empty); st != 401 {
		t.Fatalf("cookie instead of token: %d", st)
	}
	if st, _ := glHook(t, f.tenv, "WEB", sec.Secret, "Push Hook", empty); st != 200 {
		t.Fatalf("right token: %d", st)
	}
	if st, _ := glHook(t, f.tenv, "web", sec.Secret, "Push Hook", empty); st != 200 {
		t.Fatalf("lowercase key: %d", st)
	}
	// other events are acknowledged and ignored
	st, data := glHook(t, f.tenv, "WEB", sec.Secret, "Pipeline Hook", map[string]any{"x": 1})
	if st != 200 || !bytes.Contains(data, []byte(`"ignored":true`)) {
		t.Fatalf("other event: %d %s", st, data)
	}
	// body limit
	big := append([]byte(`{"commits":[],"pad":"`), bytes.Repeat([]byte("a"), gitlabMaxBody+10)...)
	big = append(big, []byte(`"}`)...)
	if st, _ := glHook(t, f.tenv, "WEB", sec.Secret, "Push Hook", big); st != 413 {
		t.Fatalf("oversized body: %d", st)
	}
	// malformed JSON
	if st, _ := glHook(t, f.tenv, "WEB", sec.Secret, "Merge Request Hook", []byte("{")); st != 400 {
		t.Fatalf("malformed: %d", st)
	}
}

func TestGitLabWebhookRateLimit(t *testing.T) {
	f := newFixture(t)
	last := 0
	for i := 0; i < loginMaxFails+2; i++ {
		last, _ = glHook(t, f.tenv, "WEB", "glwh_wrong", "Push Hook", map[string]any{})
	}
	if last != 429 {
		t.Fatalf("repeated bad tokens should be rate limited, got %d", last)
	}
}

func TestGitLabMergeRequestFlow(t *testing.T) {
	f := newFixture(t)
	secret := setupGitLab(t, f)
	is := f.createIssue(f.member, map[string]any{"title": "Login page"})
	other := f.createIssue(f.member, map[string]any{"title": "Untouched"})
	url := "https://gitlab.example.com/acme/web/-/merge_requests/7"

	// MR opened → Review lane
	st, data := glHook(t, f.tenv, "WEB", secret, "Merge Request Hook", mrEvent(is.Key+": login page", "open", "opened", 7, url))
	if st != 200 || !bytes.Contains(data, []byte(is.Key)) {
		t.Fatalf("open: %d %s", st, data)
	}
	d := f.issue(is.Key)
	if d.LaneID != f.lanes[2].ID {
		t.Fatalf("MR open should move to Review, lane %d", d.LaneID)
	}
	refs := refsOf(t, f.viewer, is.Key)
	if len(refs) != 1 || refs[0].Kind != "merge_request" || refs[0].ExtID != "acme/web!7" || refs[0].State != "opened" ||
		refs[0].URL != url || refs[0].Author != "Gina Git" {
		t.Fatalf("refs after open: %+v", refs)
	}
	var sysActs int
	f.app.db.QueryRow(`SELECT COUNT(*) FROM activities WHERE issue_id = ? AND user_id IS NULL AND field = 'lane'`, is.ID).Scan(&sysActs)
	if sysActs != 1 {
		t.Fatalf("expected one GitLab lane activity, got %d", sysActs)
	}
	if len(refsOf(t, f.viewer, other.Key)) != 0 || f.issue(other.Key).LaneID != f.lanes[0].ID {
		t.Fatal("unrelated issue touched")
	}

	// redelivery is idempotent
	glHook(t, f.tenv, "WEB", secret, "Merge Request Hook", mrEvent(is.Key+": login page", "open", "opened", 7, url))
	f.app.db.QueryRow(`SELECT COUNT(*) FROM activities WHERE issue_id = ? AND user_id IS NULL`, is.ID).Scan(&sysActs)
	if n := len(refsOf(t, f.viewer, is.Key)); n != 1 || sysActs != 1 {
		t.Fatalf("redelivery: refs %d, activities %d", n, sysActs)
	}

	// an MR update must not drag the issue back after a manual move
	f.member.must("PATCH", "/api/issues/"+is.Key, map[string]any{"lane_id": f.lanes[0].ID}, 200, nil)
	glHook(t, f.tenv, "WEB", secret, "Merge Request Hook", mrEvent(is.Key+": login page (v2)", "update", "opened", 7, url))
	if d := f.issue(is.Key); d.LaneID != f.lanes[0].ID {
		t.Fatal("MR update moved the issue")
	}
	if refs := refsOf(t, f.viewer, is.Key); refs[0].Title != is.Key+": login page (v2)" {
		t.Fatalf("title not updated: %+v", refs)
	}

	// merged → Done, same ref row updated
	glHook(t, f.tenv, "WEB", secret, "Merge Request Hook", mrEvent(is.Key+": login page (v2)", "merge", "merged", 7, url))
	d = f.issue(is.Key)
	if d.LaneID != f.lanes[3].ID {
		t.Fatalf("merge should move to Done, lane %d", d.LaneID)
	}
	refs = refsOf(t, f.viewer, is.Key)
	if len(refs) != 1 || refs[0].State != "merged" {
		t.Fatalf("refs after merge: %+v", refs)
	}
	found := false
	for _, a := range d.Activities {
		if a.UserID == nil && a.Field == "lane" && a.NewValue == f.lanes[3].Name {
			found = true
		}
	}
	if !found {
		t.Fatalf("missing merge activity: %+v", d.Activities)
	}

	// key in branch name and description, lowercase, multiple issues
	is2 := f.createIssue(f.member, map[string]any{"title": "Second"})
	ev := mrEvent("Refactor", "open", "opened", 8, "https://gitlab.example.com/acme/web/-/merge_requests/8")
	oa := ev["object_attributes"].(map[string]any)
	oa["source_branch"] = "feature/" + strings.ToLower(is2.Key) + "-refactor"
	oa["description"] = "Closes " + is.Key + ". Not XWEB-99 or WEB-9999."
	_, data = glHook(t, f.tenv, "WEB", secret, "Merge Request Hook", ev)
	if !bytes.Contains(data, []byte(is2.Key)) || !bytes.Contains(data, []byte(is.Key)) {
		t.Fatalf("branch/description keys: %s", data)
	}
	if len(refsOf(t, f.viewer, is.Key)) != 2 {
		t.Fatal("second MR not linked")
	}

	// lane automation disabled → links only
	f.owner.must("PUT", "/api/projects/WEB/gitlab", map[string]any{"open_lane_id": nil, "merged_lane_id": nil}, 200, nil)
	is3 := f.createIssue(f.member, map[string]any{"title": "Third"})
	glHook(t, f.tenv, "WEB", secret, "Merge Request Hook", mrEvent(is3.Key, "merge", "merged", 9, "https://gitlab.example.com/acme/web/-/merge_requests/9"))
	if f.issue(is3.Key).LaneID != f.lanes[0].ID || len(refsOf(t, f.viewer, is3.Key)) != 1 {
		t.Fatal("automation off should only link")
	}
}

func TestGitLabPushCommits(t *testing.T) {
	f := newFixture(t)
	secret := setupGitLab(t, f)
	is := f.createIssue(f.member, map[string]any{"title": "Fix it"})

	// a second project with the same issue number must stay untouched
	f.admin.must("POST", "/api/projects", map[string]any{"key": "OPS", "name": "Ops"}, 201, nil)
	var ops IssueSummary
	f.admin.must("POST", "/api/projects/OPS/issues", map[string]any{"title": "Ops issue"}, 201, &ops)

	push := map[string]any{
		"object_kind": "push",
		"project":     map[string]any{"path_with_namespace": "acme/web"},
		"commits": []any{
			map[string]any{"id": "abc1234def5678", "message": "fix " + strings.ToLower(is.Key) + ": the thing\n\nlong body",
				"url": "https://gitlab.example.com/acme/web/-/commit/abc1234def5678", "author": map[string]any{"name": "Gina"}},
			map[string]any{"id": "bbbbbbbbbbbbbbbb", "message": is.Key + " evil link", "url": "javascript:alert(1)", "author": map[string]any{"name": "Eve"}},
			map[string]any{"id": "cccccccccccccccc", "message": ops.Key + " other project", "url": "https://x.test/c", "author": map[string]any{"name": "O"}},
			map[string]any{"id": "not-a-sha!", "message": is.Key + " bad sha", "url": "https://x.test/d"},
			map[string]any{"id": "dddddddddddddddd", "message": "no key at all", "url": "https://x.test/e"},
		},
	}
	st, data := glHook(t, f.tenv, "WEB", secret, "Push Hook", push)
	if st != 200 {
		t.Fatalf("push: %d %s", st, data)
	}
	refs := refsOf(t, f.member, is.Key)
	if len(refs) != 2 {
		t.Fatalf("expected 2 commit refs, got %+v", refs)
	}
	byID := map[string]IssueRef{}
	for _, r := range refs {
		if r.Kind != "commit" {
			t.Fatalf("kind %q", r.Kind)
		}
		byID[r.ExtID] = r
	}
	if r := byID["abc1234def5678"]; r.Title != "fix "+strings.ToLower(is.Key)+": the thing" || r.Author != "Gina" || !strings.HasPrefix(r.URL, "https://") {
		t.Fatalf("commit ref: %+v", r)
	}
	if r := byID["bbbbbbbbbbbbbbbb"]; r.URL != "" {
		t.Fatalf("javascript: URL must be dropped, got %q", r.URL)
	}
	if n := len(refsOf(t, f.admin, ops.Key)); n != 0 {
		t.Fatalf("cross-project commit linked to %s", ops.Key)
	}
	// pushes never move lanes
	if f.issue(is.Key).LaneID != f.lanes[0].ID {
		t.Fatal("push moved the issue")
	}
	// redelivery idempotent
	glHook(t, f.tenv, "WEB", secret, "Push Hook", push)
	if len(refsOf(t, f.member, is.Key)) != 2 {
		t.Fatal("redelivery duplicated commit refs")
	}

	// link_commits=false → push ignored
	f.owner.must("PUT", "/api/projects/WEB/gitlab", map[string]any{"link_commits": false}, 200, nil)
	is2 := f.createIssue(f.member, map[string]any{"title": "Other"})
	glHook(t, f.tenv, "WEB", secret, "Push Hook", map[string]any{"commits": []any{
		map[string]any{"id": "eeeeeeeeeeeeeeee", "message": is2.Key, "url": "https://x.test/f"},
	}})
	if len(refsOf(t, f.member, is2.Key)) != 0 {
		t.Fatal("commits linked although link_commits is off")
	}

	// refs are only readable with project access
	if st, _ := f.outsider.do("GET", "/api/issues/"+is.Key+"/refs", nil); st != 404 {
		t.Fatalf("outsider refs: %d", st)
	}
	// deleting the issue removes its refs
	f.member.must("DELETE", "/api/issues/"+is.Key, nil, 200, nil)
	var n int
	f.app.db.QueryRow(`SELECT COUNT(*) FROM issue_refs WHERE issue_id = ?`, is.ID).Scan(&n)
	if n != 0 {
		t.Fatal("refs survive issue deletion")
	}
}

func TestGitLabKeyMatching(t *testing.T) {
	re := gitlabKeyRe("WEB")
	cases := map[string][]int64{
		"WEB-1 and web-2":        {1, 2},
		"feature/web-12-login":   {12},
		"XWEB-3 YWEB-4":          nil,
		"WEB-5x WEB-6":           {5, 6},
		"(WEB-7)":                {7},
		"WEB-":                   nil,
		"WEB-8, WEB-8 again":     {8},
		"fix_WEB-9":              {9},
		"WEB-10WEB-11 WEBWEB-12": {10},
		"WEB-1234567890":         nil,
	}
	for in, want := range cases {
		got := gitlabIssueNumbers(re, in)
		if len(got) != len(want) {
			t.Errorf("%q: got %v want %v", in, got, want)
			continue
		}
		for i := range got {
			if got[i] != want[i] {
				t.Errorf("%q: got %v want %v", in, got, want)
			}
		}
	}
}

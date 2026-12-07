// Package gitlab implements the per-project GitLab integration: settings, the webhook
// receiver (merge requests move issues between lanes, commits are linked) and the
// issue references shown in the issue panel.
package gitlab

// GitLab integration (optional, per project).
//
// A project owner enables it in the project settings and generates a webhook
// secret. GitLab then calls POST /api/webhooks/gitlab/{KEY} with the secret in
// X-Gitlab-Token. Issue keys (e.g. WEB-12) found in merge request titles,
// descriptions and source branches or in commit messages link the MR/commit to
// the issue (table issue_refs). Optionally, opening/merging an MR moves the
// issue to a configured lane.

import (
	"crypto/subtle"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"kanban/internal/access"
	"kanban/internal/clock"
	"kanban/internal/domain"
	"kanban/internal/httpx"
	"kanban/internal/notify"
	"kanban/internal/projects"
	"kanban/internal/ratelimit"
	"kanban/internal/realtime"
	"kanban/internal/store"
	"kanban/internal/textx"
	"kanban/internal/tokenutil"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
)

// webhookMaxFails is the number of bad webhook tokens per client IP within the limiter window.
const webhookMaxFails = 10

// Site is the runtime configuration the integration needs (implemented by *settings.Service).
type Site interface {
	ProjectURL(stored string) string // address of a project's links
	ClientIP(r *http.Request) string
}

// Issues resolves an issue key for a user (implemented by *issues.Service).
type Issues interface {
	ForUser(u *domain.User, key string) (*domain.IssueSummary, string, error)
}

// Notifier sends notifications (implemented by *notify.Service).
type Notifier interface {
	Notify(n notify.Notification)
}

// Service serves the GitLab settings, webhook and issue-reference endpoints.
type Service struct {
	DB       *store.DB
	Auth     access.Authorizer
	Issues   Issues
	Site     Site
	Notifier Notifier
	Events   realtime.Publisher
	Clock    clock.Clock
	Limiter  *ratelimit.Limiter
}

const (
	gitlabSecretPrefix   = "glwh_"
	MaxBody              = 1 << 20 // webhook payload limit (1 MB)
	gitlabMaxCommits     = 100
	gitlabMaxIssuesPerEv = 25
)

// Settings is the integration configuration as shown to project owners.
type Settings struct {
	Enabled      bool    `json:"enabled"`
	RepoURL      string  `json:"repo_url"`
	OpenLaneID   *int64  `json:"open_lane_id"`
	MergedLaneID *int64  `json:"merged_lane_id"`
	LinkCommits  bool    `json:"link_commits"`
	SecretSet    bool    `json:"secret_set"`
	SecretPrefix string  `json:"secret_prefix"`
	LastEventAt  *string `json:"last_event_at"`
	WebhookURL   string  `json:"webhook_url"`
	Configured   bool    `json:"configured"` // a settings row exists
}

// IssueRef is a merge request or commit that mentions an issue.
type IssueRef struct {
	ID        int64  `json:"id"`
	Kind      string `json:"kind"` // merge_request | commit
	ExtID     string `json:"ext_id"`
	Title     string `json:"title"`
	URL       string `json:"url"`
	State     string `json:"state"`
	Author    string `json:"author"`
	CreatedAt string `json:"created_at"`
	UpdatedAt string `json:"updated_at"`
}

// gitlabRow is the stored configuration including the secret hash (never sent to clients).
type gitlabRow struct {
	Settings
	secretHash string
}

func (svc *Service) loadGitLab(pid int64) (*gitlabRow, error) {
	var g gitlabRow
	var open, merged sql.NullInt64
	var last sql.NullString
	err := svc.DB.QueryRow(`SELECT enabled, secret_hash, secret_prefix, repo_url, open_lane_id, merged_lane_id, link_commits, last_event_at
		FROM project_gitlab WHERE project_id = ?`, pid).
		Scan(&g.Enabled, &g.secretHash, &g.SecretPrefix, &g.RepoURL, &open, &merged, &g.LinkCommits, &last)
	if errors.Is(err, sql.ErrNoRows) {
		// Defaults: disabled, link commits, merged MRs → first done lane.
		g.LinkCommits = true
		var done int64
		if err := svc.DB.QueryRow(`SELECT id FROM lanes WHERE project_id = ? AND is_done = 1 ORDER BY position, id LIMIT 1`, pid).Scan(&done); err == nil {
			g.MergedLaneID = &done
		}
		return &g, nil
	}
	if err != nil {
		return nil, err
	}
	g.Configured = true
	g.OpenLaneID, g.MergedLaneID, g.LastEventAt = store.NullInt(open), store.NullInt(merged), store.NullStr(last)
	g.SecretSet = g.secretHash != ""
	return &g, nil
}

func (svc *Service) gitlabView(p *domain.Project, g *gitlabRow) Settings {
	s := g.Settings
	s.WebhookURL = svc.Site.ProjectURL(p.BaseURL) + "/api/webhooks/gitlab/" + p.Key
	return s
}

// safeURL returns u when it is an absolute http(s) URL, otherwise "".
func gitlabSafeURL(u string) string {
	u = strings.TrimSpace(u)
	if u == "" || len(u) > 2000 {
		return ""
	}
	parsed, err := url.Parse(u)
	if err != nil || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") {
		return ""
	}
	return parsed.String()
}

func gitlabTruncate(s string, n int) string {
	s = strings.TrimSpace(s)
	if len(s) <= n {
		return s
	}
	// cut on a rune boundary
	for n > 0 && n < len(s) && (s[n]&0xC0) == 0x80 {
		n--
	}
	return s[:n]
}

// ---------- settings ----------

// GetSettings returns the project's GitLab settings. Members and viewers see them read-only, without
// anything of the secret (only whether one is set).
func (svc *Service) GetSettings(w http.ResponseWriter, r *http.Request, u *domain.User) error {
	p, err := svc.Auth.Project(u, r.PathValue("key"))
	if err != nil {
		return err
	}
	g, err := svc.loadGitLab(p.ID)
	if err != nil {
		return err
	}
	view := svc.gitlabView(p, g)
	if !access.CanManage(p.Role) {
		view.SecretPrefix = ""
	}
	httpx.WriteJSON(w, 200, view)
	return nil
}

// UpdateSettings changes the project's GitLab settings (owners).
func (svc *Service) UpdateSettings(w http.ResponseWriter, r *http.Request, u *domain.User) error {
	p, err := svc.Auth.Project(u, r.PathValue("key"))
	if err != nil {
		return err
	}
	if !access.CanManage(p.Role) {
		return httpx.ErrForbidden
	}
	g, err := svc.loadGitLab(p.ID)
	if err != nil {
		return err
	}
	var raw map[string]json.RawMessage
	if err := httpx.Decode(r, &raw); err != nil {
		return err
	}
	if v, ok := raw["enabled"]; ok {
		if json.Unmarshal(v, &g.Enabled) != nil {
			return httpx.BadRequest("enabled must be a boolean")
		}
	}
	if v, ok := raw["link_commits"]; ok {
		if json.Unmarshal(v, &g.LinkCommits) != nil {
			return httpx.BadRequest("link_commits must be a boolean")
		}
	}
	if v, ok := raw["repo_url"]; ok {
		var s string
		if json.Unmarshal(v, &s) != nil {
			return httpx.BadRequest("repo_url must be a string")
		}
		s = strings.TrimSpace(s)
		if s != "" {
			if s = gitlabSafeURL(s); s == "" || len(s) > 500 {
				return httpx.NewError(400, "invalid_url", "repo_url must be an http(s) URL")
			}
		}
		g.RepoURL = s
	}
	for _, f := range []struct {
		key string
		dst **int64
	}{{"open_lane_id", &g.OpenLaneID}, {"merged_lane_id", &g.MergedLaneID}} {
		v, ok := raw[f.key]
		if !ok {
			continue
		}
		id, err := httpx.NullableInt(v)
		if err != nil {
			return err
		}
		if id != nil {
			if err := projects.CheckLane(svc.DB, p.ID, *id); err != nil {
				return err
			}
		}
		*f.dst = id
	}
	if _, err := svc.DB.Exec(`INSERT INTO project_gitlab (project_id, enabled, repo_url, open_lane_id, merged_lane_id, link_commits)
		VALUES (?, ?, ?, ?, ?, ?)
		ON CONFLICT(project_id) DO UPDATE SET enabled = excluded.enabled, repo_url = excluded.repo_url,
			open_lane_id = excluded.open_lane_id, merged_lane_id = excluded.merged_lane_id, link_commits = excluded.link_commits`,
		p.ID, g.Enabled, g.RepoURL, g.OpenLaneID, g.MergedLaneID, g.LinkCommits); err != nil {
		return err
	}
	ng, err := svc.loadGitLab(p.ID)
	if err != nil {
		return err
	}
	svc.Events.Publish(p.ID, realtime.Event{Type: realtime.TypeProject, ActorID: u.ID})
	httpx.WriteJSON(w, 200, svc.gitlabView(p, ng))
	return nil
}

// RotateSecret creates a new webhook secret; the plaintext is returned once.
func (svc *Service) RotateSecret(w http.ResponseWriter, r *http.Request, u *domain.User) error {
	p, err := svc.Auth.Project(u, r.PathValue("key"))
	if err != nil {
		return err
	}
	if !access.CanManage(p.Role) {
		return httpx.ErrForbidden
	}
	secret := gitlabSecretPrefix + tokenutil.RandomHex(24)
	prefix := secret[:len(gitlabSecretPrefix)+6]
	if _, err := svc.DB.Exec(`INSERT INTO project_gitlab (project_id, secret_hash, secret_prefix) VALUES (?, ?, ?)
		ON CONFLICT(project_id) DO UPDATE SET secret_hash = excluded.secret_hash, secret_prefix = excluded.secret_prefix`,
		p.ID, tokenutil.Hash(secret), prefix); err != nil {
		return err
	}
	g, err := svc.loadGitLab(p.ID)
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, 200, map[string]any{
		"secret":   secret, // shown once
		"settings": svc.gitlabView(p, g),
	})
	return nil
}

// ---------- refs ----------

// ListIssueRefs lists the merge requests and commits linked to an issue.
func (svc *Service) ListIssueRefs(w http.ResponseWriter, r *http.Request, u *domain.User) error {
	s, _, err := svc.Issues.ForUser(u, r.PathValue("key"))
	if err != nil {
		return err
	}
	rows, err := svc.DB.Query(`SELECT id, kind, ext_id, title, url, state, author, created_at, updated_at FROM issue_refs
		WHERE issue_id = ? ORDER BY CASE kind WHEN 'merge_request' THEN 0 ELSE 1 END, updated_at DESC, id DESC LIMIT 100`, s.ID)
	if err != nil {
		return err
	}
	defer rows.Close()
	out := []IssueRef{}
	for rows.Next() {
		var ref IssueRef
		if err := rows.Scan(&ref.ID, &ref.Kind, &ref.ExtID, &ref.Title, &ref.URL, &ref.State, &ref.Author, &ref.CreatedAt, &ref.UpdatedAt); err != nil {
			return err
		}
		out = append(out, ref)
	}
	httpx.WriteJSON(w, 200, out)
	return rows.Err()
}

// ---------- webhook ----------

type gitlabMRPayload struct {
	User struct {
		Name     string `json:"name"`
		Username string `json:"username"`
	} `json:"user"`
	Project struct {
		PathWithNamespace string `json:"path_with_namespace"`
	} `json:"project"`
	ObjectAttributes struct {
		IID          int64  `json:"iid"`
		Title        string `json:"title"`
		Description  string `json:"description"`
		SourceBranch string `json:"source_branch"`
		State        string `json:"state"`
		Action       string `json:"action"`
		URL          string `json:"url"`
	} `json:"object_attributes"`
}

type gitlabPushPayload struct {
	Project struct {
		PathWithNamespace string `json:"path_with_namespace"`
	} `json:"project"`
	Commits []struct {
		ID      string `json:"id"`
		Message string `json:"message"`
		URL     string `json:"url"`
		Author  struct {
			Name string `json:"name"`
		} `json:"author"`
	} `json:"commits"`
}

var gitlabSHARe = regexp.MustCompile(`^[0-9a-fA-F]{7,64}$`)

// gitlabKeyRe matches "<KEY>-<n>" not preceded by a letter/digit (case-insensitive).
// \d+ is greedy, so the number always ends at a non-digit; nothing after it is consumed,
// which keeps adjacent references ("WEB-1 WEB-2") matchable.
func gitlabKeyRe(key string) *regexp.Regexp {
	return regexp.MustCompile(`(?i)(?:^|[^A-Za-z0-9])` + regexp.QuoteMeta(key) + `-(\d+)`)
}

func gitlabIssueNumbers(re *regexp.Regexp, texts ...string) []int64 {
	seen := map[int64]bool{}
	var out []int64
	for _, t := range texts {
		for _, m := range re.FindAllStringSubmatch(t, -1) {
			n, err := strconv.ParseInt(m[1], 10, 64)
			if err != nil || len(m[1]) > 9 || seen[n] {
				continue
			}
			seen[n] = true
			out = append(out, n)
			if len(out) >= gitlabMaxIssuesPerEv {
				return out
			}
		}
	}
	return out
}

// dummy hash compared when the project is unknown, so timing matches the known case.
var gitlabDummyHash = tokenutil.Hash(gitlabSecretPrefix + "unknown-project")

// Webhook receives GitLab events (public, authenticated by the X-Gitlab-Token secret).
func (svc *Service) Webhook(w http.ResponseWriter, r *http.Request) error {
	// One answer for unknown project, disabled integration and bad token (no enumeration).
	deny := httpx.NewError(401, "unauthorized", "invalid webhook token")
	ip := svc.Site.ClientIP(r)
	limKey := "gitlab:" + ip
	if svc.Limiter.Blocked(limKey, webhookMaxFails) {
		return httpx.NewError(429, "too_many_attempts", "too many failed attempts, try again later")
	}

	key := strings.ToUpper(strings.TrimSpace(r.PathValue("key")))
	token := r.Header.Get("X-Gitlab-Token")
	var p domain.Project
	var enabled, linkCommits bool
	var secretHash string
	var openLane, mergedLane sql.NullInt64
	err := svc.DB.QueryRow(`SELECT p.id, p.key, g.enabled, g.secret_hash, g.open_lane_id, g.merged_lane_id, g.link_commits
		FROM projects p JOIN project_gitlab g ON g.project_id = p.id WHERE p.key = ?`, key).
		Scan(&p.ID, &p.Key, &enabled, &secretHash, &openLane, &mergedLane, &linkCommits)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	given := tokenutil.Hash(token)
	if err != nil {
		subtle.ConstantTimeCompare([]byte(given), []byte(gitlabDummyHash))
		svc.Limiter.Fail(limKey)
		return deny
	}
	if subtle.ConstantTimeCompare([]byte(given), []byte(secretHash)) != 1 || token == "" || secretHash == "" || !enabled {
		svc.Limiter.Fail(limKey)
		return deny
	}

	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, MaxBody))
	if err != nil {
		var mbe *http.MaxBytesError
		if errors.As(err, &mbe) {
			return httpx.NewError(413, "too_large", "webhook payload too large")
		}
		return httpx.BadRequest("could not read body")
	}
	_, _ = svc.DB.Exec(`UPDATE project_gitlab SET last_event_at = ? WHERE project_id = ?`, clock.Stamp(svc.Clock), p.ID)

	re := gitlabKeyRe(p.Key)
	var touched []string
	switch r.Header.Get("X-Gitlab-Event") {
	case "Merge Request Hook":
		var ev gitlabMRPayload
		if err := json.Unmarshal(body, &ev); err != nil {
			return httpx.BadRequest("invalid merge request payload")
		}
		touched, err = svc.gitlabHandleMR(&p, re, &ev, store.NullInt(openLane), store.NullInt(mergedLane))
		if err != nil {
			return err
		}
	case "Push Hook":
		if !linkCommits {
			break
		}
		var ev gitlabPushPayload
		if err := json.Unmarshal(body, &ev); err != nil {
			return httpx.BadRequest("invalid push payload")
		}
		touched, err = svc.gitlabHandlePush(&p, re, &ev)
		if err != nil {
			return err
		}
	default:
		httpx.WriteJSON(w, 200, map[string]any{"ok": true, "ignored": true})
		return nil
	}
	if touched == nil {
		touched = []string{}
	}
	httpx.WriteJSON(w, 200, map[string]any{"ok": true, "issues": touched})
	return nil
}

type gitlabIssue struct {
	id, laneID int64
	key        string
}

func (svc *Service) gitlabIssues(pid int64, nums []int64) ([]gitlabIssue, error) {
	return svc.gitlabIssuesTx(svc.DB, pid, nums)
}

func gitlabUpsertRef(q store.Querier, now string, issueID int64, kind, extID, title, link, state, author string) error {
	_, err := q.Exec(`INSERT INTO issue_refs (issue_id, kind, ext_id, title, url, state, author, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(issue_id, kind, ext_id) DO UPDATE SET title = excluded.title, url = excluded.url,
			state = excluded.state, author = excluded.author, updated_at = excluded.updated_at`,
		issueID, kind, extID, title, link, state, author, now, now)
	return err
}

var gitlabMRStates = map[string]bool{"opened": true, "merged": true, "closed": true, "locked": true}

func (svc *Service) gitlabHandleMR(p *domain.Project, re *regexp.Regexp, ev *gitlabMRPayload, openLane, mergedLane *int64) ([]string, error) {
	oa := ev.ObjectAttributes
	issues, err := svc.gitlabIssues(p.ID, gitlabIssueNumbers(re, oa.Title, oa.SourceBranch, oa.Description))
	if err != nil || len(issues) == 0 {
		return nil, err
	}
	path := gitlabTruncate(ev.Project.PathWithNamespace, 200)
	extID := fmt.Sprintf("%s!%d", path, oa.IID)
	state := strings.ToLower(oa.State)
	if !gitlabMRStates[state] {
		state = ""
	}
	author := ev.User.Name
	if author == "" {
		author = ev.User.Username
	}
	author = gitlabTruncate(textx.CleanName(author), 100)
	title := gitlabTruncate(textx.CleanTitle(oa.Title), 300)
	link := gitlabSafeURL(oa.URL)

	// Lane automation: only on open/reopen and merge (not on every MR update).
	var target *int64
	switch strings.ToLower(oa.Action) {
	case "open", "reopen":
		target = openLane
	case "merge":
		target = mergedLane
	}
	if target == nil && state == "merged" && strings.ToLower(oa.Action) == "" {
		target = mergedLane
	}

	type move struct {
		issue    gitlabIssue
		old, new string
	}
	var moves []move
	tx, err := svc.DB.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	var keys []string
	for _, is := range issues {
		if err := gitlabUpsertRef(tx, clock.Stamp(svc.Clock), is.id, "merge_request", extID, title, link, state, author); err != nil {
			return nil, err
		}
		keys = append(keys, is.key)
		if target == nil || is.laneID == *target {
			continue
		}
		if err := projects.CheckLane(tx, p.ID, *target); err != nil {
			continue // lane was deleted meanwhile
		}
		res, err := tx.Exec(`UPDATE issues SET lane_id = ?, updated_at = ? WHERE id = ? AND lane_id != ?`, *target, clock.Stamp(svc.Clock), is.id, *target)
		if err != nil {
			return nil, err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			continue
		}
		oldN, newN := projects.LaneName(tx, is.laneID), projects.LaneName(tx, *target)
		if _, err := tx.Exec(`INSERT INTO activities (issue_id, user_id, action, field, old_value, new_value, created_at) VALUES (?, NULL, 'updated', 'lane', ?, ?, ?)`,
			is.id, oldN, newN, clock.Stamp(svc.Clock)); err != nil {
			return nil, err
		}
		moves = append(moves, move{is, oldN, newN})
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	for _, k := range keys {
		svc.Events.Publish(p.ID, realtime.Event{Type: realtime.TypeIssue, IssueKey: k})
	}
	for _, m := range moves {
		svc.Notifier.Notify(notify.Notification{Kind: "status", IssueID: m.issue.id, ActorName: "GitLab", Detail: m.old + " → " + m.new})
	}
	return keys, nil
}

func (svc *Service) gitlabHandlePush(p *domain.Project, re *regexp.Regexp, ev *gitlabPushPayload) ([]string, error) {
	tx, err := svc.DB.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	seen := map[string]bool{}
	var keys []string
	for i, c := range ev.Commits {
		if i >= gitlabMaxCommits {
			break
		}
		if !gitlabSHARe.MatchString(c.ID) {
			continue
		}
		issues, err := svc.gitlabIssuesTx(tx, p.ID, gitlabIssueNumbers(re, c.Message))
		if err != nil {
			return nil, err
		}
		firstLine := c.Message
		if i := strings.IndexAny(firstLine, "\r\n"); i >= 0 {
			firstLine = firstLine[:i]
		}
		for _, is := range issues {
			if err := gitlabUpsertRef(tx, clock.Stamp(svc.Clock), is.id, "commit", strings.ToLower(c.ID), gitlabTruncate(textx.CleanTitle(firstLine), 300),
				gitlabSafeURL(c.URL), "", gitlabTruncate(textx.CleanName(c.Author.Name), 100)); err != nil {
				return nil, err
			}
			if !seen[is.key] {
				seen[is.key] = true
				keys = append(keys, is.key)
			}
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	for _, k := range keys {
		svc.Events.Publish(p.ID, realtime.Event{Type: realtime.TypeIssue, IssueKey: k})
	}
	return keys, nil
}

// gitlabIssuesTx is gitlabIssues inside a transaction (no pool access while holding the write lock).
func (svc *Service) gitlabIssuesTx(q store.Querier, pid int64, nums []int64) ([]gitlabIssue, error) {
	var out []gitlabIssue
	for _, n := range nums {
		var is gitlabIssue
		err := q.QueryRow(`SELECT i.id, i.lane_id, p.key || '-' || i.number FROM issues i JOIN projects p ON p.id = i.project_id
			WHERE i.project_id = ? AND i.number = ?`, pid, n).Scan(&is.id, &is.laneID, &is.key)
		if errors.Is(err, sql.ErrNoRows) {
			continue
		}
		if err != nil {
			return nil, err
		}
		out = append(out, is)
	}
	return out, nil
}

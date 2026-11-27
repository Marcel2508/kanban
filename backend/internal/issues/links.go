package issues

import (
	"database/sql"
	"errors"
	"kanban/internal/access"
	"kanban/internal/domain"
	"kanban/internal/httpx"
	"kanban/internal/realtime"
	"kanban/internal/store"
	"net/http"
	"strings"
)

// Issue links: blocks / duplicates / relates (same project only).
//
// A link is stored once, directed source → target:
//   blocks      source blocks target         (target is "blocked by" source)
//   duplicates  source duplicates target     (target "has duplicate" source)
//   relates     symmetric
//
// The activity log records the link from each side's point of view, using the
// field names blocks|blocked_by|duplicates|duplicated_by|relates.

var linkTypes = map[string]bool{"blocks": true, "duplicates": true, "relates": true}

// inverseLinkField is the activity field shown on the target side.
var inverseLinkField = domain.InverseLinkType

// normalizeLinkType maps UI/agent spellings to (stored type, swap source/target).
func normalizeLinkType(t, direction string) (string, bool, error) {
	t = strings.ToLower(strings.TrimSpace(t))
	swap := strings.EqualFold(strings.TrimSpace(direction), "incoming")
	switch t {
	case "blocked_by", "is_blocked_by":
		t, swap = "blocks", !swap
	case "duplicated_by", "has_duplicate":
		t, swap = "duplicates", !swap
	}
	if !linkTypes[t] {
		return "", false, httpx.BadRequest("type must be blocks, blocked_by, duplicates, duplicated_by or relates")
	}
	if t == "relates" {
		swap = false
	}
	return t, swap, nil
}

func (svc *Service) linksForProject(pid int64) ([]domain.IssueLink, error) {
	rows, err := svc.DB.Query(`SELECT l.id, l.type, l.source_id, l.target_id,
			p.key || '-' || s.number, p.key || '-' || t.number, l.created_at
		FROM issue_links l
		JOIN issues s ON s.id = l.source_id
		JOIN issues t ON t.id = l.target_id
		JOIN projects p ON p.id = s.project_id
		WHERE s.project_id = ? AND t.project_id = ?
		ORDER BY l.id`, pid, pid)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.IssueLink{}
	for rows.Next() {
		var l domain.IssueLink
		if err := rows.Scan(&l.ID, &l.Type, &l.SourceID, &l.TargetID, &l.SourceKey, &l.TargetKey, &l.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, rows.Err()
}

// ListLinks serves GET /api/projects/{key}/links.
func (svc *Service) ListLinks(w http.ResponseWriter, r *http.Request, u *domain.User) error {
	p, err := svc.Auth.Project(u, r.PathValue("key"))
	if err != nil {
		return err
	}
	links, err := svc.linksForProject(p.ID)
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, 200, links)
	return nil
}

// CreateLink links two issues of the same project (blocks, duplicates, relates; "incoming" flips the direction).
func (svc *Service) CreateLink(w http.ResponseWriter, r *http.Request, u *domain.User) error {
	s, role, err := svc.ForUser(u, r.PathValue("key"))
	if err != nil {
		return err
	}
	if !access.CanEdit(role) {
		return httpx.ErrForbidden
	}
	var in struct {
		TargetKey string `json:"target_key"`
		Type      string `json:"type"`
		Direction string `json:"direction"` // "outgoing" (default) | "incoming"
	}
	if err := httpx.Decode(r, &in); err != nil {
		return err
	}
	typ, swap, err := normalizeLinkType(in.Type, in.Direction)
	if err != nil {
		return err
	}
	// The target must be visible to the user and live in the same project.
	t, _, err := svc.ForUser(u, strings.TrimSpace(in.TargetKey))
	if err != nil || t.ProjectID != s.ProjectID {
		return httpx.BadRequest("target issue must be an issue of the same project")
	}
	if t.ID == s.ID {
		return httpx.BadRequest("an issue cannot be linked to itself")
	}
	src, dst := s, t
	if swap {
		src, dst = t, s
	}

	tx, err := svc.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var exists int
	q := `SELECT COUNT(*) FROM issue_links WHERE type = ? AND ((source_id = ? AND target_id = ?)`
	if typ == "relates" {
		q += ` OR (source_id = ? AND target_id = ?)`
	}
	q += `)`
	args := []any{typ, src.ID, dst.ID}
	if typ == "relates" {
		args = append(args, dst.ID, src.ID)
	}
	if err := tx.QueryRow(q, args...).Scan(&exists); err != nil {
		return err
	}
	if exists > 0 {
		return httpx.NewError(409, "link_exists", "these issues are already linked this way")
	}
	now := store.Now()
	res, err := tx.Exec(`INSERT INTO issue_links (source_id, target_id, type, created_by, created_at) VALUES (?, ?, ?, ?, ?)`,
		src.ID, dst.ID, typ, u.ID, now)
	if store.IsUniqueErr(err) {
		return httpx.NewError(409, "link_exists", "these issues are already linked this way")
	}
	if err != nil {
		return err
	}
	id, _ := res.LastInsertId()
	if err := AddActivity(tx, src.ID, u.ID, "link_added", typ, "", dst.Key); err != nil {
		return err
	}
	if err := AddActivity(tx, dst.ID, u.ID, "link_added", inverseLinkField(typ), "", src.Key); err != nil {
		return err
	}
	if _, err := tx.Exec(`UPDATE issues SET updated_at = ? WHERE id IN (?, ?)`, now, src.ID, dst.ID); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	svc.Events.Publish(s.ProjectID, realtime.Event{Type: realtime.TypeIssue, IssueKey: src.Key, ActorID: u.ID})
	svc.Events.Publish(s.ProjectID, realtime.Event{Type: realtime.TypeIssue, IssueKey: dst.Key, ActorID: u.ID})
	httpx.WriteJSON(w, 201, domain.IssueLink{ID: id, Type: typ, SourceID: src.ID, TargetID: dst.ID, SourceKey: src.Key, TargetKey: dst.Key, CreatedAt: now})
	return nil
}

// DeleteLink removes a link.
func (svc *Service) DeleteLink(w http.ResponseWriter, r *http.Request, u *domain.User) error {
	id, err := httpx.PathInt(r, "id")
	if err != nil {
		return err
	}
	var typ string
	var srcID, dstID int64
	err = svc.DB.QueryRow(`SELECT type, source_id, target_id FROM issue_links WHERE id = ?`, id).Scan(&typ, &srcID, &dstID)
	if errors.Is(err, sql.ErrNoRows) {
		return httpx.ErrNotFound
	}
	if err != nil {
		return err
	}
	src, err := IssueByID(svc.DB, srcID)
	if err != nil {
		return err
	}
	dst, err := IssueByID(svc.DB, dstID)
	if err != nil {
		return err
	}
	role, err := svc.Auth.Role(u, src.ProjectID)
	if err != nil {
		return err
	}
	if role == "" {
		return httpx.ErrNotFound
	}
	if !access.CanEdit(role) {
		return httpx.ErrForbidden
	}
	tx, err := svc.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`DELETE FROM issue_links WHERE id = ?`, id); err != nil {
		return err
	}
	if err := AddActivity(tx, src.ID, u.ID, "link_removed", typ, dst.Key, ""); err != nil {
		return err
	}
	if err := AddActivity(tx, dst.ID, u.ID, "link_removed", inverseLinkField(typ), src.Key, ""); err != nil {
		return err
	}
	now := store.Now()
	if _, err := tx.Exec(`UPDATE issues SET updated_at = ? WHERE id IN (?, ?)`, now, src.ID, dst.ID); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	svc.Events.Publish(src.ProjectID, realtime.Event{Type: realtime.TypeIssue, IssueKey: src.Key, ActorID: u.ID})
	svc.Events.Publish(src.ProjectID, realtime.Event{Type: realtime.TypeIssue, IssueKey: dst.Key, ActorID: u.ID})
	httpx.WriteJSON(w, 200, map[string]any{"ok": true})
	return nil
}

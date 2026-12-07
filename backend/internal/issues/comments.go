package issues

import (
	"database/sql"
	"errors"
	"kanban/internal/access"
	"kanban/internal/domain"
	"kanban/internal/httpx"
	"kanban/internal/notify"
	"kanban/internal/realtime"
	"kanban/internal/store"
	"kanban/internal/textx"
	"net/http"
	"regexp"
	"strings"
)

// ---------- comments ----------

var mentionRe = regexp.MustCompile(`(?:^|[^\w@])@([a-zA-Z0-9_.-]{2,32})`)

// MentionedUsers returns ids of active project members mentioned via @username.
func (svc *Service) MentionedUsers(pid int64, body string) []int64 {
	seen := map[string]bool{}
	var ids []int64
	for _, m := range mentionRe.FindAllStringSubmatch(body, -1) {
		name := strings.ToLower(strings.TrimRight(m[1], ".-"))
		if seen[name] {
			continue
		}
		seen[name] = true
		u, err := access.ScanUser(svc.DB.QueryRow(`SELECT `+access.UserCols+` FROM users WHERE username = ? AND is_active = 1`, name))
		if err != nil {
			continue
		}
		if role, _ := svc.Auth.Role(u, pid); role != "" {
			ids = append(ids, u.ID)
		}
	}
	return ids
}

// CreateComment adds a comment; @mentioned project members are notified.
func (svc *Service) CreateComment(w http.ResponseWriter, r *http.Request, u *domain.User) error {
	s, role, err := svc.ForUser(u, r.PathValue("key"))
	if err != nil {
		return err
	}
	if !access.CanEdit(role) {
		return httpx.ErrForbidden
	}
	var in struct {
		Body       string `json:"body"`
		Visibility string `json:"visibility"` // internal (default) | external: a reply to the customer
	}
	if err := httpx.Decode(r, &in); err != nil {
		return err
	}
	body := strings.TrimSpace(in.Body)
	if body == "" {
		return httpx.BadRequest("comment is empty")
	}
	if err := textx.TooLong(body, textx.MaxComment, "comment"); err != nil {
		return err
	}
	switch in.Visibility {
	case "", domain.VisibilityInternal:
		in.Visibility = domain.VisibilityInternal
	case domain.VisibilityExternal:
		if ok, err := IsCustomerTicket(svc.DB, s); err != nil {
			return err
		} else if !ok {
			return errNotCustomerTicket
		}
	default:
		return httpx.BadRequest("visibility must be internal or external")
	}
	mentioned := svc.MentionedUsers(s.ProjectID, body)

	tx, err := svc.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	now := store.Now()
	res, err := tx.Exec(`INSERT INTO comments (issue_id, user_id, body, created_at, updated_at, visibility) VALUES (?, ?, ?, ?, ?, ?)`, s.ID, u.ID, body, now, now, in.Visibility)
	if err != nil {
		return err
	}
	cid, _ := res.LastInsertId()
	if in.Visibility == domain.VisibilityExternal {
		if err := ShareLinkedFiles(tx, s.ID, body); err != nil {
			return err
		}
	}
	if err := AddActivity(tx, s.ID, u.ID, "commented", "", "", ""); err != nil {
		return err
	}
	if err := AddWatcher(tx, s.ID, u.ID); err != nil {
		return err
	}
	for _, id := range mentioned {
		if err := AddWatcher(tx, s.ID, id); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(`UPDATE issues SET updated_at = ? WHERE id = ?`, now, s.ID); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}

	svc.Events.Publish(s.ProjectID, realtime.Event{Type: realtime.TypeIssue, IssueKey: s.Key, ActorID: u.ID})
	if len(mentioned) > 0 {
		svc.Notifier.Notify(notify.Notification{Kind: "mention", IssueID: s.ID, ActorID: u.ID, Recipients: mentioned, Detail: body})
	}
	svc.Notifier.Notify(notify.Notification{Kind: "comment", IssueID: s.ID, ActorID: u.ID, Detail: body, Exclude: mentioned})
	if in.Visibility == domain.VisibilityExternal && svc.CustomerMail != nil {
		svc.CustomerMail.Replied(s.ID, cid)
	}

	httpx.WriteJSON(w, 201, domain.Comment{ID: cid, UserID: &u.ID, UserName: u.Name, Body: body, CreatedAt: now, UpdatedAt: now, Visibility: in.Visibility})
	return nil
}

func (svc *Service) commentForUser(u *domain.User, id int64) (int64, *int64, *domain.IssueSummary, string, error) {
	var issueID int64
	var author sql.NullInt64
	err := svc.DB.QueryRow(`SELECT issue_id, user_id FROM comments WHERE id = ?`, id).Scan(&issueID, &author)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil, nil, "", httpx.ErrNotFound
	}
	if err != nil {
		return 0, nil, nil, "", err
	}
	s, err := IssueByID(svc.DB, issueID)
	if err != nil {
		return 0, nil, nil, "", err
	}
	role, err := svc.Auth.Role(u, s.ProjectID)
	if err != nil {
		return 0, nil, nil, "", err
	}
	if role == "" {
		return 0, nil, nil, "", httpx.ErrNotFound
	}
	return id, store.NullInt(author), s, role, nil
}

// UpdateComment edits a comment (author only).
func (svc *Service) UpdateComment(w http.ResponseWriter, r *http.Request, u *domain.User) error {
	id, err := httpx.PathInt(r, "id")
	if err != nil {
		return err
	}
	_, author, s, role, err := svc.commentForUser(u, id)
	if err != nil {
		return err
	}
	if author == nil || *author != u.ID || !access.CanEdit(role) {
		return httpx.ErrForbidden
	}
	var in struct {
		Body string `json:"body"`
	}
	if err := httpx.Decode(r, &in); err != nil {
		return err
	}
	body := strings.TrimSpace(in.Body)
	if body == "" {
		return httpx.BadRequest("comment is empty")
	}
	if err := textx.TooLong(body, textx.MaxComment, "comment"); err != nil {
		return err
	}
	if _, err := svc.DB.Exec(`UPDATE comments SET body = ?, updated_at = ? WHERE id = ?`, body, store.Now(), id); err != nil {
		return err
	}
	// an edited reply to the customer may link further files
	if store.ScalarString(svc.DB, `SELECT visibility FROM comments WHERE id = ?`, &id) == domain.VisibilityExternal {
		if err := ShareLinkedFiles(svc.DB, s.ID, body); err != nil {
			return err
		}
	}
	svc.Events.Publish(s.ProjectID, realtime.Event{Type: realtime.TypeIssue, IssueKey: s.Key, ActorID: u.ID})
	httpx.WriteJSON(w, 200, map[string]any{"ok": true})
	return nil
}

// DeleteComment removes a comment (author or owner).
func (svc *Service) DeleteComment(w http.ResponseWriter, r *http.Request, u *domain.User) error {
	id, err := httpx.PathInt(r, "id")
	if err != nil {
		return err
	}
	_, author, s, role, err := svc.commentForUser(u, id)
	if err != nil {
		return err
	}
	isAuthor := author != nil && *author == u.ID && access.CanEdit(role)
	if !isAuthor && !access.CanManage(role) {
		return httpx.ErrForbidden
	}
	if _, err := svc.DB.Exec(`DELETE FROM comments WHERE id = ?`, id); err != nil {
		return err
	}
	svc.Events.Publish(s.ProjectID, realtime.Event{Type: realtime.TypeIssue, IssueKey: s.Key, ActorID: u.ID})
	httpx.WriteJSON(w, 200, map[string]any{"ok": true})
	return nil
}

package notify

import (
	"database/sql"
	"fmt"
	"kanban/internal/clock"
	"kanban/internal/domain"
	"kanban/internal/httpx"
	"kanban/internal/realtime"
	"kanban/internal/store"
	"kanban/internal/textx"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// In-app notifications (bell).
//
// Rows are created by Send for every eligible recipient,
// independent of the e-mail preference. Visibility is re-checked at read time:
// notifications for projects the user can no longer see are hidden.

const (
	DetailMax             = 300                 // detail text length (runes) stored per notification
	notificationRetention = 90 * 24 * time.Hour // read notifications are kept this long
	PerUserCap            = 500                 // newest N notifications are kept per user
	notificationsPageMax  = 100
	MarkReadMaxIDs        = 500 // ids per mark-read request
)

// add stores one in-app notification and pings the user's live streams.
// Errors are logged, never returned: notifications must not break the triggering action.
func (svc *Service) add(userID, issueID, actorID int64, actorName, kind, detail string) {
	var actor any
	if actorID > 0 {
		actor = actorID
	}
	kind = textx.Truncate(kind, 40)
	_, err := svc.DB.Exec(`INSERT INTO notifications (user_id, issue_id, actor_id, actor_name, kind, detail, created_at) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		userID, issueID, actor, textx.Truncate(textx.CleanLine(actorName), 120), kind, textx.Truncate(detail, DetailMax), clock.Stamp(svc.Clock))
	if err != nil {
		log.Printf("notification for user %d: %v", userID, err)
		return
	}
	svc.Events.PublishUser(userID, realtime.Event{Type: realtime.TypeNotification, ActorID: actorID})
}

// visibilityClause restricts rows to issues of projects the user can currently see.
func visibilityClause(u *domain.User) (string, []any) {
	if u.IsAdmin {
		return "", nil
	}
	return ` AND i.project_id IN (SELECT project_id FROM project_members WHERE user_id = ?)`, []any{u.ID}
}

func (svc *Service) unreadCount(u *domain.User) (int, error) {
	vis, vargs := visibilityClause(u)
	var n int
	err := svc.DB.QueryRow(`SELECT COUNT(*) FROM notifications n JOIN issues i ON i.id = n.issue_id
		WHERE n.user_id = ? AND n.read_at IS NULL`+vis, append([]any{u.ID}, vargs...)...).Scan(&n)
	return n, err
}

// List serves GET /api/notifications?limit=50&before=<id>&unread=1.
func (svc *Service) List(w http.ResponseWriter, r *http.Request, u *domain.User) error {
	q := r.URL.Query()
	limit := 50
	if v := q.Get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 {
			return httpx.BadRequest("invalid limit")
		}
		limit = min(n, notificationsPageMax)
	}
	where := `WHERE n.user_id = ?`
	args := []any{u.ID}
	if v := q.Get("before"); v != "" {
		id, err := strconv.ParseInt(v, 10, 64)
		if err != nil {
			return httpx.BadRequest("invalid before")
		}
		where += ` AND n.id < ?`
		args = append(args, id)
	}
	if q.Get("unread") == "1" || q.Get("unread") == "true" {
		where += ` AND n.read_at IS NULL`
	}
	vis, vargs := visibilityClause(u)
	where += vis
	args = append(args, vargs...)

	rows, err := svc.DB.Query(`SELECT n.id, n.kind, p.key || '-' || i.number, i.title, p.key, n.actor_id, n.actor_name, n.detail, n.read_at IS NOT NULL, n.created_at
		FROM notifications n JOIN issues i ON i.id = n.issue_id JOIN projects p ON p.id = i.project_id
		`+where+` ORDER BY n.id DESC LIMIT ?`, append(args, limit)...)
	if err != nil {
		return err
	}
	defer rows.Close()
	items := []domain.NotificationItem{}
	for rows.Next() {
		var it domain.NotificationItem
		var actor sql.NullInt64
		if err := rows.Scan(&it.ID, &it.Kind, &it.IssueKey, &it.IssueTitle, &it.ProjectKey, &actor, &it.ActorName, &it.Detail, &it.Read, &it.CreatedAt); err != nil {
			return err
		}
		it.ActorID = store.NullInt(actor)
		items = append(items, it)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	unread, err := svc.unreadCount(u)
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, 200, map[string]any{"unread": unread, "items": items, "has_more": len(items) == limit})
	return nil
}

// MarkRead serves POST /api/notifications/read {ids: [..]} | {all: true}.
func (svc *Service) MarkRead(w http.ResponseWriter, r *http.Request, u *domain.User) error {
	var in struct {
		IDs []int64 `json:"ids"`
		All bool    `json:"all"`
	}
	if err := httpx.Decode(r, &in); err != nil {
		return err
	}
	now := clock.Stamp(svc.Clock)
	switch {
	case in.All:
		if _, err := svc.DB.Exec(`UPDATE notifications SET read_at = ? WHERE user_id = ? AND read_at IS NULL`, now, u.ID); err != nil {
			return err
		}
	case len(in.IDs) > 0:
		if len(in.IDs) > MarkReadMaxIDs {
			return httpx.BadRequest(fmt.Sprintf("at most %d ids", MarkReadMaxIDs))
		}
		ph := strings.TrimSuffix(strings.Repeat("?,", len(in.IDs)), ",")
		args := []any{now, u.ID}
		for _, id := range in.IDs {
			args = append(args, id)
		}
		// user_id in the WHERE clause: other users' ids are silently ignored.
		if _, err := svc.DB.Exec(`UPDATE notifications SET read_at = ? WHERE user_id = ? AND read_at IS NULL AND id IN (`+ph+`)`, args...); err != nil {
			return err
		}
	default:
		return httpx.BadRequest("pass ids or all")
	}
	unread, err := svc.unreadCount(u)
	if err != nil {
		return err
	}
	// Keep other open tabs of this user in sync.
	svc.Events.PublishUser(u.ID, realtime.Event{Type: realtime.TypeNotification, ActorID: u.ID})
	httpx.WriteJSON(w, 200, map[string]any{"unread": unread})
	return nil
}

// Prune deletes read notifications older than the retention period and keeps at most
// PerUserCap rows per user. It runs hourly from the server's cleanup loop.
func Prune(db store.Querier, now time.Time) error {
	cutoff := now.UTC().Add(-notificationRetention).Format(time.RFC3339)
	if _, err := db.Exec(`DELETE FROM notifications WHERE read_at IS NOT NULL AND created_at < ?`, cutoff); err != nil {
		return err
	}
	_, err := db.Exec(`DELETE FROM notifications WHERE id IN (
		SELECT id FROM (SELECT id, ROW_NUMBER() OVER (PARTITION BY user_id ORDER BY id DESC) AS rn FROM notifications) WHERE rn > ?
	)`, PerUserCap)
	return err
}

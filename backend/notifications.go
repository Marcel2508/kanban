package main

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// In-app notifications (bell) and the per-user live stream.
//
// Rows are created by sendNotification (mail.go) for every eligible recipient,
// independent of the e-mail preference. Visibility is re-checked at read time:
// notifications for projects the user can no longer see are hidden.

const (
	notificationDetailMax   = 300
	notificationRetention   = 90 * 24 * time.Hour // read notifications are kept this long
	notificationsPerUserCap = 500                 // newest N are kept per user
	notificationsPageMax    = 100
	markReadMaxIDs          = 500
)

type NotificationItem struct {
	ID         int64  `json:"id"`
	Kind       string `json:"kind"`
	IssueKey   string `json:"issue_key"`
	IssueTitle string `json:"issue_title"`
	ProjectKey string `json:"project_key"`
	ActorID    *int64 `json:"actor_id"`
	ActorName  string `json:"actor_name"`
	Detail     string `json:"detail"`
	Read       bool   `json:"read"`
	CreatedAt  string `json:"created_at"`
}

func truncateRunes(s string, n int) string {
	s = strings.TrimSpace(s)
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	r := []rune(s)
	return strings.TrimSpace(string(r[:n])) + "…"
}

// addNotification stores one in-app notification and pings the user's live streams.
// Errors are logged, never returned: notifications must not break the triggering action.
func (a *App) addNotification(userID, issueID, actorID int64, actorName, kind, detail string) {
	var actor any
	if actorID > 0 {
		actor = actorID
	}
	kind = truncateRunes(kind, 40)
	_, err := a.db.Exec(`INSERT INTO notifications (user_id, issue_id, actor_id, actor_name, kind, detail, created_at) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		userID, issueID, actor, truncateRunes(cleanLine(actorName), 120), kind, truncateRunes(detail, notificationDetailMax), nowStr())
	if err != nil {
		log.Printf("notification for user %d: %v", userID, err)
		return
	}
	a.hub.publishUser(userID, Event{Type: "notification", ActorID: actorID})
}

// cleanLine removes control characters (names end up in UI lines).
func cleanLine(s string) string {
	return strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f {
			return ' '
		}
		return r
	}, s)
}

// visibilityClause restricts rows to issues of projects the user can currently see.
func visibilityClause(u *User) (string, []any) {
	if u.IsAdmin {
		return "", nil
	}
	return ` AND i.project_id IN (SELECT project_id FROM project_members WHERE user_id = ?)`, []any{u.ID}
}

func (a *App) unreadCount(u *User) (int, error) {
	vis, vargs := visibilityClause(u)
	var n int
	err := a.db.QueryRow(`SELECT COUNT(*) FROM notifications n JOIN issues i ON i.id = n.issue_id
		WHERE n.user_id = ? AND n.read_at IS NULL`+vis, append([]any{u.ID}, vargs...)...).Scan(&n)
	return n, err
}

// GET /api/notifications?limit=50&before=<id>&unread=1
func (a *App) listNotifications(w http.ResponseWriter, r *http.Request, u *User) error {
	q := r.URL.Query()
	limit := 50
	if v := q.Get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 {
			return badRequest("invalid limit")
		}
		limit = min(n, notificationsPageMax)
	}
	where := `WHERE n.user_id = ?`
	args := []any{u.ID}
	if v := q.Get("before"); v != "" {
		id, err := strconv.ParseInt(v, 10, 64)
		if err != nil {
			return badRequest("invalid before")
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

	rows, err := a.db.Query(`SELECT n.id, n.kind, p.key || '-' || i.number, i.title, p.key, n.actor_id, n.actor_name, n.detail, n.read_at IS NOT NULL, n.created_at
		FROM notifications n JOIN issues i ON i.id = n.issue_id JOIN projects p ON p.id = i.project_id
		`+where+` ORDER BY n.id DESC LIMIT ?`, append(args, limit)...)
	if err != nil {
		return err
	}
	defer rows.Close()
	items := []NotificationItem{}
	for rows.Next() {
		var it NotificationItem
		var actor sql.NullInt64
		if err := rows.Scan(&it.ID, &it.Kind, &it.IssueKey, &it.IssueTitle, &it.ProjectKey, &actor, &it.ActorName, &it.Detail, &it.Read, &it.CreatedAt); err != nil {
			return err
		}
		it.ActorID = nullInt(actor)
		items = append(items, it)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	unread, err := a.unreadCount(u)
	if err != nil {
		return err
	}
	writeJSON(w, 200, map[string]any{"unread": unread, "items": items, "has_more": len(items) == limit})
	return nil
}

// POST /api/notifications/read {ids: [..]} | {all: true}
func (a *App) markNotificationsRead(w http.ResponseWriter, r *http.Request, u *User) error {
	var in struct {
		IDs []int64 `json:"ids"`
		All bool    `json:"all"`
	}
	if err := decode(r, &in); err != nil {
		return err
	}
	now := nowStr()
	switch {
	case in.All:
		if _, err := a.db.Exec(`UPDATE notifications SET read_at = ? WHERE user_id = ? AND read_at IS NULL`, now, u.ID); err != nil {
			return err
		}
	case len(in.IDs) > 0:
		if len(in.IDs) > markReadMaxIDs {
			return badRequest(fmt.Sprintf("at most %d ids", markReadMaxIDs))
		}
		ph := strings.TrimSuffix(strings.Repeat("?,", len(in.IDs)), ",")
		args := []any{now, u.ID}
		for _, id := range in.IDs {
			args = append(args, id)
		}
		// user_id in the WHERE clause: other users' ids are silently ignored.
		if _, err := a.db.Exec(`UPDATE notifications SET read_at = ? WHERE user_id = ? AND read_at IS NULL AND id IN (`+ph+`)`, args...); err != nil {
			return err
		}
	default:
		return badRequest("pass ids or all")
	}
	unread, err := a.unreadCount(u)
	if err != nil {
		return err
	}
	// Keep other open tabs of this user in sync.
	a.hub.publishUser(u.ID, Event{Type: "notification", ActorID: u.ID})
	writeJSON(w, 200, map[string]any{"unread": unread})
	return nil
}

// GET /api/me/events — personal Server-Sent Events stream ({type:"notification"}).
func (a *App) userEvents(w http.ResponseWriter, r *http.Request, u *User) error {
	if !a.hub.acquire(u.ID) {
		return errStatus(429, "too_many_streams", "too many open event streams")
	}
	defer a.hub.release(u.ID)
	rc := http.NewResponseController(w)
	_ = rc.SetReadDeadline(time.Time{})
	_ = rc.SetWriteDeadline(time.Time{})
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(200)
	fmt.Fprint(w, "retry: 3000\n: connected\n\n")
	if err := rc.Flush(); err != nil {
		return nil
	}

	ch := a.hub.subscribeUser(u.ID)
	defer a.hub.unsubscribeUser(u.ID, ch)
	ping := time.NewTicker(25 * time.Second)
	defer ping.Stop()
	for {
		select {
		case <-r.Context().Done():
			return nil
		case e, ok := <-ch:
			if !ok {
				return nil
			}
			b, _ := json.Marshal(e)
			fmt.Fprintf(w, "data: %s\n\n", b)
			if rc.Flush() != nil {
				return nil
			}
		case <-ping.C:
			// The session/token must still be valid and belong to the same active user.
			if cu, err := a.currentUser(r); err != nil || cu == nil || cu.ID != u.ID {
				return nil
			}
			fmt.Fprint(w, ": ping\n\n")
			if rc.Flush() != nil {
				return nil
			}
		}
	}
}

// pruneNotifications deletes read notifications older than the retention period
// and keeps at most notificationsPerUserCap rows per user. Called from cleanupLoop.
func pruneNotifications(db *DB) error {
	cutoff := time.Now().UTC().Add(-notificationRetention).Format(time.RFC3339)
	if _, err := db.Exec(`DELETE FROM notifications WHERE read_at IS NOT NULL AND created_at < ?`, cutoff); err != nil {
		return err
	}
	_, err := db.Exec(`DELETE FROM notifications WHERE id IN (
		SELECT id FROM (SELECT id, ROW_NUMBER() OVER (PARTITION BY user_id ORDER BY id DESC) AS rn FROM notifications) WHERE rn > ?
	)`, notificationsPerUserCap)
	return err
}

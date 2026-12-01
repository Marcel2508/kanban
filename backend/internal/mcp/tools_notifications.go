package mcp

// Tools for the caller's in-app notifications (the bell in the UI) and for watching issues.

import (
	"errors"
	"kanban/internal/domain"
	"net/url"
	"strconv"
	"strings"
)

var toolListNotifications = tool{
	Name: "list_notifications", Title: "List notifications", ReadOnly: true,
	Description: "Your in-app notifications, newest first: issues assigned to you, @mentions, comments and status changes on issues you watch. " +
		"Each has an id (for mark_notifications_read), kind (assigned, mention, comment, status), issue key and title, who did it and a detail (comment text or old → new status). " +
		"Also returns the unread count; has_more means older ones exist (pass the last id as before).",
	Schema: obj(nil, map[string]any{
		"unread_only": p("boolean", "Only unread notifications (default false)"),
		"limit":       p("integer", "Maximum number, 1–100 (default 30)"),
		"before":      p("integer", "Only notifications older than this id (paging)"),
	}),
	Run: func(c *session, a args) (any, error) {
		q := url.Values{}
		q.Set("limit", strconv.Itoa(min(max(a.int("limit", 30), 1), 100)))
		if a.bool("unread_only") {
			q.Set("unread", "1")
		}
		if a.present("before") {
			id, err := a.id("before")
			if err != nil {
				return nil, err
			}
			q.Set("before", strconv.FormatInt(id, 10))
		}
		var res struct {
			Unread  int                       `json:"unread"`
			Items   []domain.NotificationItem `json:"items"`
			HasMore bool                      `json:"has_more"`
		}
		if err := c.api("GET", "/notifications?"+q.Encode(), nil, &res); err != nil {
			return nil, err
		}
		items := make([]map[string]any, 0, len(res.Items))
		for _, it := range res.Items {
			v := map[string]any{"id": it.ID, "kind": it.Kind, "issue": it.IssueKey, "issue_title": it.IssueTitle,
				"by": it.ActorName, "read": it.Read, "created_at": it.CreatedAt, "url": c.b.AppURL() + "/i/" + it.IssueKey}
			if it.Detail != "" {
				v["detail"] = it.Detail
			}
			items = append(items, v)
		}
		return map[string]any{"unread": res.Unread, "notifications": items, "has_more": res.HasMore}, nil
	},
}

var toolMarkNotificationsRead = tool{
	Name: "mark_notifications_read", Title: "Mark notifications read",
	Description: "Marks your notifications as read: the given ids (from list_notifications) or all of them. Returns the remaining unread count.",
	Schema: obj(nil, map[string]any{
		"ids": map[string]any{"type": "array", "items": map[string]any{"type": "integer"}, "description": "Notification ids (up to 500)"},
		"all": p("boolean", "Mark all notifications read"),
	}),
	Run: func(c *session, a args) (any, error) {
		body := map[string]any{}
		switch {
		case a.bool("all"):
			body["all"] = true
		case a.present("ids"):
			raw, ok := a["ids"].([]any)
			if !ok {
				return nil, errors.New("ids must be a list of notification ids")
			}
			ids := make([]int64, 0, len(raw))
			for i := range raw {
				id, err := args{"id": raw[i]}.id("id")
				if err != nil {
					return nil, errors.New("ids must be a list of notification ids")
				}
				ids = append(ids, id)
			}
			if len(ids) == 0 {
				return nil, errors.New("ids is empty; pass notification ids or all: true")
			}
			body["ids"] = ids
		default:
			return nil, errors.New("pass ids or all: true")
		}
		var res struct {
			Unread int `json:"unread"`
		}
		if err := c.api("POST", "/notifications/read", body, &res); err != nil {
			return nil, err
		}
		return map[string]any{"unread": res.Unread}, nil
	},
}

var toolWatchIssue = tool{
	Name: "watch_issue", Title: "Watch / unwatch issue",
	Description: "Starts or stops watching an issue for you: watchers are notified about comments and status changes (in the app and by e-mail, per their settings). " +
		"Creating, commenting on or being assigned to an issue makes you a watcher automatically. get_issue shows the watchers.",
	Schema: obj([]string{"issue_key"}, map[string]any{
		"issue_key": p("string", "Issue key, e.g. WEB-42"),
		"watch":     p("boolean", "true to watch (default), false to stop watching"),
	}),
	Run: func(c *session, a args) (any, error) {
		key, err := a.req("issue_key")
		if err != nil {
			return nil, err
		}
		method := "POST"
		if w, ok := a["watch"].(bool); ok && !w {
			method = "DELETE"
		}
		var res struct {
			Watching bool `json:"watching"`
		}
		if err := c.api(method, "/issues/"+url.PathEscape(key)+"/watch", nil, &res); err != nil {
			return nil, err
		}
		return map[string]any{"issue": strings.ToUpper(key), "watching": res.Watching}, nil
	},
}

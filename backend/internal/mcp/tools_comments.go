package mcp

// Tools that add, edit and delete comments.

import (
	"fmt"
	"kanban/internal/domain"
	"net/url"
	"strings"
)

var toolAddComment = tool{
	Name: "add_comment", Title: "Add comment",
	Description: "Adds a Markdown comment to an issue. Mention users with @username to notify them. Comments are internal notes; " +
		"on a customer ticket (an epic with a customer on a support board) visibility \"external\" sends it to the customer as a reply.",
	Schema: obj([]string{"issue_key", "body"}, map[string]any{
		"issue_key":  p("string", "Issue key, e.g. WEB-42"),
		"body":       p("string", "Comment text (Markdown)"),
		"visibility": map[string]any{"type": "string", "enum": []string{"internal", "external"}, "description": "internal (default): team only; external: reply to the customer (customer tickets only)"},
	}),
	Run: func(c *session, a args) (any, error) {
		key, err := a.req("issue_key")
		if err != nil {
			return nil, err
		}
		body, err := a.req("body")
		if err != nil {
			return nil, err
		}
		in := map[string]any{"body": body}
		if v, ok := a.str("visibility"); ok && v != "" {
			in["visibility"] = v
		}
		var cm domain.Comment
		if err := c.api("POST", "/issues/"+url.PathEscape(key)+"/comments", in, &cm); err != nil {
			return nil, err
		}
		return map[string]any{"comment_id": cm.ID, "issue_key": strings.ToUpper(key), "created_at": cm.CreatedAt, "visibility": cm.Visibility}, nil
	},
}

var toolUpdateComment = tool{
	Name: "update_comment", Title: "Edit comment",
	Description: "Replaces the text of a comment. Only the comment's author can edit it. Comment ids are listed by get_issue.",
	Schema: obj([]string{"comment_id", "body"}, map[string]any{
		"comment_id": p("integer", "Comment id (from get_issue)"),
		"body":       p("string", "New comment text (Markdown)"),
	}),
	Run: func(c *session, a args) (any, error) {
		id, err := a.id("comment_id")
		if err != nil {
			return nil, err
		}
		body, err := a.req("body")
		if err != nil {
			return nil, err
		}
		if err := c.api("PATCH", fmt.Sprintf("/comments/%d", id), map[string]any{"body": body}, nil); err != nil {
			return nil, err
		}
		return map[string]any{"updated": id}, nil
	},
}

var toolDeleteComment = tool{
	Name: "delete_comment", Title: "Delete comment", Destructive: true,
	Description: "Deletes a comment. Allowed for its author and for project owners. Cannot be undone.",
	Schema:      obj([]string{"comment_id"}, map[string]any{"comment_id": p("integer", "Comment id (from get_issue)")}),
	Run: func(c *session, a args) (any, error) {
		id, err := a.id("comment_id")
		if err != nil {
			return nil, err
		}
		if err := c.api("DELETE", fmt.Sprintf("/comments/%d", id), nil, nil); err != nil {
			return nil, err
		}
		return map[string]any{"deleted": id}, nil
	},
}

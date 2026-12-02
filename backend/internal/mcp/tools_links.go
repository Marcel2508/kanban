package mcp

// Tools for issue links (blocks / duplicates / relates).

import (
	"fmt"
	"kanban/internal/domain"
	"net/url"
	"strings"
)

var toolLinkIssues = tool{
	Name: "link_issues", Title: "Link issues",
	Description: "Links two issues, also of different projects (you need edit rights on issue_key and read access to other_key). type: blocks (issue_key blocks other_key), blocked_by (issue_key is blocked by other_key), duplicates, duplicated_by, relates.",
	Schema: obj([]string{"issue_key", "type", "other_key"}, map[string]any{
		"issue_key": p("string", "Issue key, e.g. WEB-42"),
		"type":      map[string]any{"type": "string", "enum": []string{"blocks", "blocked_by", "duplicates", "duplicated_by", "relates"}, "description": "Link type from issue_key's point of view"},
		"other_key": p("string", "The other issue (any project you can see)"),
	}),
	Run: func(c *session, a args) (any, error) {
		key, err := a.req("issue_key")
		if err != nil {
			return nil, err
		}
		typ, err := a.req("type")
		if err != nil {
			return nil, err
		}
		other, err := a.req("other_key")
		if err != nil {
			return nil, err
		}
		var l domain.IssueLink
		if err := c.api("POST", "/issues/"+url.PathEscape(key)+"/links", map[string]any{"target_key": other, "type": typ}, &l); err != nil {
			return nil, err
		}
		return map[string]any{"linked": map[string]any{"source": l.SourceKey, "type": l.Type, "target": l.TargetKey}}, nil
	},
}

var toolUnlinkIssues = tool{
	Name: "unlink_issues", Title: "Unlink issues",
	Description: "Removes the link(s) between two issues. Pass type (from issue_key's point of view) to remove only that link; without type all links between the two issues are removed.",
	Schema: obj([]string{"issue_key", "other_key"}, map[string]any{
		"issue_key": p("string", "Issue key, e.g. WEB-42"),
		"other_key": p("string", "The other issue"),
		"type":      map[string]any{"type": "string", "enum": []string{"blocks", "blocked_by", "duplicates", "duplicated_by", "relates"}, "description": "Only remove links of this type (default: any type between the two issues)"},
	}),
	Run: func(c *session, a args) (any, error) {
		key, err := a.req("issue_key")
		if err != nil {
			return nil, err
		}
		other, err := a.req("other_key")
		if err != nil {
			return nil, err
		}
		typ, _ := a.str("type")
		b, err := c.bundle(projectOfIssue(key))
		if err != nil {
			return nil, err
		}
		var links []domain.IssueLink
		if err := c.api("GET", "/projects/"+url.PathEscape(b.Project.Key)+"/links", nil, &links); err != nil {
			return nil, err
		}
		removed := []string{}
		for _, l := range links {
			var persp string
			switch {
			case strings.EqualFold(l.SourceKey, key) && strings.EqualFold(l.TargetKey, other):
				persp = l.Type
			case strings.EqualFold(l.TargetKey, key) && strings.EqualFold(l.SourceKey, other):
				persp = domain.InverseLinkType(l.Type)
			default:
				continue
			}
			if typ != "" && !strings.EqualFold(typ, persp) {
				continue
			}
			if err := c.api("DELETE", fmt.Sprintf("/links/%d", l.ID), nil, nil); err != nil {
				return nil, err
			}
			removed = append(removed, persp)
		}
		if len(removed) == 0 {
			return nil, fmt.Errorf("no matching link between %s and %s", strings.ToUpper(key), strings.ToUpper(other))
		}
		return map[string]any{"removed": removed}, nil
	},
}

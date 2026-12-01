package mcp

// Tools for the sprint life cycle.

import (
	"errors"
	"fmt"
	"kanban/internal/domain"
	"net/url"
	"strings"
)

var toolCreateSprint = tool{
	Name: "create_sprint", Title: "Create sprint",
	Description: "Creates a planned sprint in a project (the project must use sprints for the board to show it).",
	Schema: obj([]string{"project_key"}, map[string]any{
		"project_key": p("string", "Project key"),
		"name":        p("string", "Sprint name (default: auto-numbered)"),
		"goal":        p("string", "Sprint goal"),
		"start_date":  p("string", "YYYY-MM-DD"),
		"end_date":    p("string", "YYYY-MM-DD"),
	}),
	Run: func(c *session, a args) (any, error) {
		key, err := a.req("project_key")
		if err != nil {
			return nil, err
		}
		body := map[string]any{}
		for _, f := range []string{"name", "goal", "start_date", "end_date"} {
			if s, ok := a.str(f); ok {
				body[f] = s
			}
		}
		var s domain.Sprint
		if err := c.api("POST", "/projects/"+url.PathEscape(strings.ToUpper(key))+"/sprints", body, &s); err != nil {
			return nil, err
		}
		return map[string]any{"created": s}, nil
	},
}

var toolStartSprint = tool{
	Name: "start_sprint", Title: "Start sprint",
	Description: "Starts a planned sprint. Only one sprint per project can be active.",
	Schema: obj([]string{"project_key", "sprint"}, map[string]any{
		"project_key": p("string", "Project key"),
		"sprint":      p("string", "Sprint name or id"),
		"start_date":  p("string", "YYYY-MM-DD (default today)"),
		"end_date":    p("string", "YYYY-MM-DD (default +14 days)"),
	}),
	Run: func(c *session, a args) (any, error) {
		key, err := a.req("project_key")
		if err != nil {
			return nil, err
		}
		ref, err := a.req("sprint")
		if err != nil {
			return nil, err
		}
		b, err := c.bundle(key)
		if err != nil {
			return nil, err
		}
		sp, err := b.sprint(ref)
		if err != nil {
			return nil, err
		}
		body := map[string]any{}
		for _, f := range []string{"start_date", "end_date"} {
			if s, ok := a.str(f); ok {
				body[f] = s
			}
		}
		var s domain.Sprint
		if err := c.api("POST", fmt.Sprintf("/sprints/%d/start", sp.ID), body, &s); err != nil {
			return nil, err
		}
		return map[string]any{"started": s}, nil
	},
}

var toolUpdateSprint = tool{
	Name: "update_sprint", Title: "Update sprint",
	Description: "Renames a sprint or changes its goal or dates (planned, active or closed sprints). Only the fields you pass are changed; null clears a date.",
	Schema: obj([]string{"project_key", "sprint"}, map[string]any{
		"project_key": p("string", "Project key"),
		"sprint":      p("string", `Sprint name or id, or "active"`),
		"name":        p("string", "New name"),
		"goal":        p("string", "New sprint goal (empty string clears it)"),
		"start_date":  pNullable("YYYY-MM-DD, or null to clear"),
		"end_date":    pNullable("YYYY-MM-DD, or null to clear"),
	}),
	Run: func(c *session, a args) (any, error) {
		key, err := a.req("project_key")
		if err != nil {
			return nil, err
		}
		ref, err := a.req("sprint")
		if err != nil {
			return nil, err
		}
		b, err := c.bundle(key)
		if err != nil {
			return nil, err
		}
		sp, err := b.sprint(ref)
		if err != nil {
			return nil, err
		}
		body := map[string]any{}
		if s, ok := a.str("name"); ok {
			body["name"] = s
		}
		if a.present("goal") {
			s, _ := a.str("goal")
			body["goal"] = s
		}
		for _, f := range []string{"start_date", "end_date"} {
			if a.present(f) {
				if a.isNull(f) {
					body[f] = nil
				} else {
					body[f], _ = a.str(f)
				}
			}
		}
		if len(body) == 0 {
			return nil, errors.New("nothing to update: pass name, goal, start_date or end_date")
		}
		var s domain.Sprint
		if err := c.api("PATCH", fmt.Sprintf("/sprints/%d", sp.ID), body, &s); err != nil {
			return nil, err
		}
		return map[string]any{"updated": s}, nil
	},
}

var toolCompleteSprint = tool{
	Name: "complete_sprint", Title: "Complete sprint",
	Description: "Completes the active sprint. Unfinished issues move to the backlog or to a planned sprint.",
	Schema: obj([]string{"project_key"}, map[string]any{
		"project_key":  p("string", "Project key"),
		"move_open_to": p("string", `"backlog" (default) or the name/id of a planned sprint`),
	}),
	Run: func(c *session, a args) (any, error) {
		key, err := a.req("project_key")
		if err != nil {
			return nil, err
		}
		b, err := c.bundle(key)
		if err != nil {
			return nil, err
		}
		active, err := b.sprint("active")
		if err != nil {
			return nil, err
		}
		body := map[string]any{"move_to": nil}
		if s, ok := a.str("move_open_to"); ok && s != "" && !strings.EqualFold(s, "backlog") {
			target, err := b.sprint(s)
			if err != nil {
				return nil, err
			}
			body["move_to"] = target.ID
		}
		if err := c.api("POST", fmt.Sprintf("/sprints/%d/complete", active.ID), body, nil); err != nil {
			return nil, err
		}
		return map[string]any{"completed": active.Name}, nil
	},
}

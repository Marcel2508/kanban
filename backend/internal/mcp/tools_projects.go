package mcp

// Tools about the caller and projects.

import (
	"kanban/internal/domain"
	"net/url"
)

var toolWhoami = tool{
	Name: "whoami", Title: "Current user", ReadOnly: true,
	Description: "Returns the user this token belongs to and the projects they can access, with their role per project.",
	Schema:      obj(nil, map[string]any{}),
	Run: func(c *session, _ args) (any, error) {
		var me struct {
			User     domain.User       `json:"user"`
			Projects []*domain.Project `json:"projects"`
		}
		if err := c.api("GET", "/me", nil, &me); err != nil {
			return nil, err
		}
		ps := []map[string]any{}
		for _, p := range me.Projects {
			ps = append(ps, map[string]any{"key": p.Key, "name": p.Name, "role": p.Role, "uses_sprints": p.UseSprints, "support_board": p.IsSupport})
		}
		return map[string]any{"username": me.User.Username, "name": me.User.Name, "email": me.User.Email, "is_admin": me.User.IsAdmin, "projects": ps}, nil
	},
}

var toolListProjects = tool{
	Name: "list_projects", Title: "List projects", ReadOnly: true,
	Description: "Lists all projects you can access.",
	Schema:      obj(nil, map[string]any{}),
	Run: func(c *session, _ args) (any, error) {
		var ps []*domain.Project
		if err := c.api("GET", "/projects", nil, &ps); err != nil {
			return nil, err
		}
		out := []map[string]any{}
		for _, p := range ps {
			out = append(out, map[string]any{"key": p.Key, "name": p.Name, "description": p.Description, "your_role": p.Role, "uses_sprints": p.UseSprints, "support_board": p.IsSupport})
		}
		return map[string]any{"projects": out}, nil
	},
}

var toolGetProject = tool{
	Name: "get_project", Title: "Get project", ReadOnly: true,
	Description: "Project details: workflow statuses (lanes, in board order), members with roles, sprints, versions, labels, issue types (is_epic marks the epic type) and epics with status, dates, target version and progress. Call this before creating or updating issues to learn valid status names and usernames.",
	Schema:      obj([]string{"project_key"}, map[string]any{"project_key": p("string", "Project key, e.g. WEB")}),
	Run: func(c *session, a args) (any, error) {
		key, err := a.req("project_key")
		if err != nil {
			return nil, err
		}
		b, err := c.bundle(key)
		if err != nil {
			return nil, err
		}
		lanes := []map[string]any{}
		for _, l := range b.Lanes {
			lanes = append(lanes, map[string]any{"name": l.Name, "is_done": l.IsDone, "wip_limit": l.WipLimit})
		}
		members := []map[string]any{}
		for _, m := range b.Members {
			if m.IsActive {
				members = append(members, map[string]any{"username": m.Username, "name": m.Name, "role": m.Role})
			}
		}
		sprints := []map[string]any{}
		for _, s := range b.Sprints {
			sprints = append(sprints, map[string]any{"id": s.ID, "name": s.Name, "state": s.State, "goal": s.Goal, "start_date": s.StartDate, "end_date": s.EndDate})
		}
		versions := []map[string]any{}
		for _, v := range b.Versions {
			versions = append(versions, map[string]any{"name": v.Name, "released": v.Released, "release_date": v.ReleaseDate, "description": v.Description})
		}
		labels := []map[string]any{}
		for _, l := range b.Labels {
			labels = append(labels, labelView(*l))
		}
		types := []map[string]any{}
		for _, t := range b.Types {
			types = append(types, typeView(*t))
		}
		var epics []map[string]any
		if b.epicType() != nil {
			// All epics, also those that keep a closed sprint as history.
			var issues []domain.IssueSummary
			if err := c.api("GET", "/projects/"+url.PathEscape(b.Project.Key)+"/issues?include_closed=1", nil, &issues); err != nil {
				return nil, err
			}
			epics = []map[string]any{}
			for _, i := range issues {
				if b.isEpicType(i.TypeID) {
					epics = append(epics, epicView(b, i))
				}
			}
		}
		out := map[string]any{
			"versions": versions, "labels": labels, "issue_types": types,
			"key": b.Project.Key, "name": b.Project.Name, "description": b.Project.Description,
			"uses_sprints": b.Project.UseSprints, "support_board": b.Project.IsSupport, "your_role": b.Project.Role,
			"estimation_unit": b.Project.Estimation,
			"statuses":        lanes, "members": members, "sprints": sprints,
			"url": c.base + "/p/" + b.Project.Key + "/board",
		}
		if epics != nil {
			out["epics"] = epics
		}
		return out, nil
	},
}

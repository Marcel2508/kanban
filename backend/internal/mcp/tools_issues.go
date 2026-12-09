package mcp

// Tools that read and change issues.

import (
	"errors"
	"fmt"
	"kanban/internal/domain"
	"net/url"
	"slices"
	"strconv"
	"strings"
)

var toolListIssues = tool{
	Name: "list_issues", Title: "List issues", ReadOnly: true,
	Description: "Lists issues of a project in priority/rank order with optional filters. By default issues in done statuses are excluded and closed sprints are never included. " +
		"Epics (is_epic) never have a sprint, so they appear with sprint \"backlog\" unless you also filter by type or epic.",
	Schema: obj([]string{"project_key"}, map[string]any{
		"project_key":  p("string", "Project key, e.g. WEB"),
		"status":       p("string", "Only this status (lane name)"),
		"assignee":     p("string", `Username, "me", or "none" for unassigned`),
		"sprint":       p("string", `Sprint name or id, "active", or "backlog" (no sprint)`),
		"priority":     prioritySchema,
		"version":      p("string", `Version name, or "none" for issues without version`),
		"label":        p("string", `Only issues with this label (name), or "none" for issues without labels`),
		"type":         p("string", `Only issues of this type (name, e.g. Bug), or "none"`),
		"epic":         p("string", `Only issues of this epic (issue key, e.g. WEB-7; subtasks count with their parent), or "none" for issues without epic (epics themselves excluded)`),
		"text":         p("string", "Case-insensitive substring of the title or key"),
		"include_done": p("boolean", "Include issues in done statuses (default false)"),
		"top_level":    p("boolean", "Exclude subtasks (default false)"),
		"blocked":      p("boolean", "true: only issues blocked by an unfinished issue; false: only unblocked ones"),
		"limit":        p("integer", "Max results (default 50, max 200)"),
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
		var issues []domain.IssueSummary
		if err := c.api("GET", "/projects/"+url.PathEscape(b.Project.Key)+"/issues", nil, &issues); err != nil {
			return nil, err
		}
		var laneID, assignee, sprintID int64 = -1, -1, -1
		wantBacklog, wantUnassigned := false, false
		if s, ok := a.str("status"); ok && s != "" {
			l, err := b.lane(s)
			if err != nil {
				return nil, err
			}
			laneID = l.ID
		}
		if s, ok := a.str("assignee"); ok && s != "" {
			if strings.EqualFold(s, "none") {
				wantUnassigned = true
			} else {
				m, err := b.member(s, c.user)
				if err != nil {
					return nil, err
				}
				assignee = m.UserID
			}
		}
		if s, ok := a.str("sprint"); ok && s != "" {
			if strings.EqualFold(s, "backlog") {
				wantBacklog = true
			} else {
				sp, err := b.sprint(s)
				if err != nil {
					return nil, err
				}
				sprintID = sp.ID
			}
		}
		var versionID int64 = -1
		wantNoVersion := false
		if s, ok := a.str("version"); ok && s != "" {
			if strings.EqualFold(s, "none") {
				wantNoVersion = true
			} else {
				v, err := b.version(s)
				if err != nil {
					return nil, err
				}
				versionID = v.ID
			}
		}
		var labelID int64 = -1
		wantNoLabel := false
		if s, ok := a.str("label"); ok && s != "" {
			if strings.EqualFold(s, "none") {
				wantNoLabel = true
			} else if l := b.label(s); l != nil {
				labelID = l.ID
			} else {
				return nil, fmt.Errorf("unknown label %q; existing: %s", s, strings.Join(b.labelNames(allLabelIDs(b)), ", "))
			}
		}
		var typeID int64 = -1
		wantNoType := false
		if s, ok := a.str("type"); ok && s != "" {
			if strings.EqualFold(s, "none") {
				wantNoType = true
			} else {
				t, err := b.issueType(s)
				if err != nil {
					return nil, err
				}
				typeID = t.ID
			}
		}
		var epicID int64 = -1
		wantNoEpic := false
		if s, ok := a.str("epic"); ok && s != "" {
			if strings.EqualFold(s, "none") {
				wantNoEpic = true
			} else {
				if epicID, err = c.epicID(b, s); err != nil {
					return nil, err
				}
			}
		}
		// Subtasks belong to their parent's epic.
		byID := make(map[int64]*domain.IssueSummary, len(issues))
		for i := range issues {
			byID[issues[i].ID] = &issues[i]
		}
		epicOf := func(i domain.IssueSummary) *int64 {
			if i.ParentID != nil {
				if p, ok := byID[*i.ParentID]; ok {
					return p.EpicID
				}
			}
			return i.EpicID
		}
		lc, err := c.linkContext(b)
		if err != nil {
			return nil, err
		}
		_, filterBlocked := a["blocked"].(bool)
		wantBlocked := a.bool("blocked")
		prio, _ := a.str("priority")
		text, _ := a.str("text")
		text = strings.ToLower(text)
		limit := min(max(a.int("limit", 50), 1), 200)
		out := []agentIssue{}
		total := 0
		sum := 0.0
		for _, i := range issues {
			l := b.laneByID(i.LaneID)
			switch {
			case laneID >= 0 && i.LaneID != laneID,
				laneID < 0 && !a.bool("include_done") && l != nil && l.IsDone,
				assignee >= 0 && (i.AssigneeID == nil || *i.AssigneeID != assignee),
				wantUnassigned && i.AssigneeID != nil,
				sprintID >= 0 && (i.SprintID == nil || *i.SprintID != sprintID),
				wantBacklog && i.SprintID != nil,
				versionID >= 0 && (i.VersionID == nil || *i.VersionID != versionID),
				wantNoVersion && i.VersionID != nil,
				labelID >= 0 && !slices.Contains(i.LabelIDs, labelID),
				wantNoLabel && len(i.LabelIDs) > 0,
				typeID >= 0 && (i.TypeID == nil || *i.TypeID != typeID),
				wantNoType && i.TypeID != nil,
				epicID >= 0 && (epicOf(i) == nil || *epicOf(i) != epicID),
				wantNoEpic && (epicOf(i) != nil || b.isEpicType(i.TypeID)),
				prio != "" && i.Priority != prio,
				text != "" && !strings.Contains(strings.ToLower(i.Title), text) && !strings.Contains(strings.ToLower(i.Key), text),
				a.bool("top_level") && i.ParentID != nil,
				filterBlocked && (len(lc.blockedBy(i.ID)) > 0) != wantBlocked:
				continue
			}
			total++
			if i.Estimate != nil {
				sum += *i.Estimate
			}
			if len(out) < limit {
				v := c.view(b, i)
				v.BlockedBy = lc.blockedBy(i.ID)
				out = append(out, v)
			}
		}
		return map[string]any{"total": total, "returned": len(out), "estimate_sum": sum, "estimation_unit": b.Project.Estimation, "issues": out}, nil
	},
}

var toolGetIssue = tool{
	Name: "get_issue", Title: "Get issue", ReadOnly: true,
	Description: "Full issue: description (Markdown), status, assignee, subtasks, links, comments, attachments, watchers (watching: whether you watch it), " +
		"GitLab merge requests and commits that reference it (gitlab_refs, when there are any) and recent history; its epic (key and title), or for an epic its start/target date, progress and issues (children, closed sprints included).",
	Schema: obj([]string{"issue_key"}, map[string]any{"issue_key": p("string", "Issue key, e.g. WEB-42")}),
	Run: func(c *session, a args) (any, error) {
		key, err := a.req("issue_key")
		if err != nil {
			return nil, err
		}
		return c.issueView(key)
	},
}

var toolSearchIssues = tool{
	Name: "search_issues", Title: "Search issues", ReadOnly: true,
	Description: "Full-text search in titles and descriptions (or an exact issue key) across all accessible projects. Returns up to 30 hits (limit: up to 100), most recently updated first. " +
		"The text must start a word (\"the\" finds \"theme\", not \"whether\"); case is ignored, also for umlauts. Each hit is the issue (status, type, assignee, epic …) plus its project, its epic's title (for subtasks: the parent's epic) " +
		"and, when only the description matched, a snippet of the text around the match. epic narrows the search to one epic's issues (subtasks included) or to issues without epic.",
	Schema: obj([]string{"query"}, map[string]any{
		"query":       p("string", "Search text (min. 2 characters) or issue key"),
		"project_key": p("string", "Restrict to one project"),
		"epic":        p("string", `Only issues of this epic (issue key, e.g. WEB-7; subtasks count with their parent), or "none" for issues without epic (epics themselves excluded)`),
		"limit":       p("integer", "Maximum number of hits, 1–100 (default 30)"),
	}),
	Run: func(c *session, a args) (any, error) {
		q, err := a.req("query")
		if err != nil {
			return nil, err
		}
		path := "/search?q=" + url.QueryEscape(q)
		if pk, ok := a.str("project_key"); ok && pk != "" {
			path += "&project=" + url.QueryEscape(pk)
		}
		if ek, ok := a.str("epic"); ok && ek != "" {
			path += "&epic=" + url.QueryEscape(ek)
		}
		if n := a.int("limit", 0); n != 0 {
			path += "&limit=" + strconv.Itoa(n)
		}
		var hits []domain.SearchHit
		if err := c.api("GET", path, nil, &hits); err != nil {
			return nil, err
		}
		out := []agentSearchHit{}
		for _, h := range hits {
			out = append(out, c.searchView(h))
		}
		return map[string]any{"issues": out}, nil
	},
}

var toolCreateIssue = tool{
	Name: "create_issue", Title: "Create issue",
	Description: "Creates an issue (or a subtask when parent_key is set). Returns the created issue. " +
		"To create an epic, pass the project's epic type as type (is_epic in get_project's issue_types); an epic takes start_date/target_date and version, but no sprint, parent_key or epic.",
	Schema: obj([]string{"project_key", "title"}, map[string]any{
		"project_key": p("string", "Project key, e.g. WEB"),
		"title":       p("string", "Short title"),
		"type":        p("string", "Issue type name (see get_project; default: the project's default type)"),
		"description": p("string", "Markdown description"),
		"status":      p("string", "Lane name (default: first lane)"),
		"priority":    prioritySchema,
		"assignee":    p("string", `Username or "me"`),
		"sprint":      p("string", `Sprint name/id or "active"; omit for backlog. Ignored for subtasks (they follow the parent).`),
		"parent_key":  p("string", "Create as subtask of this issue"),
		"epic":        p("string", "Add it to this epic (issue key of an epic in the same project; not for subtasks or epics)"),
		"start_date":  p("string", "Start date YYYY-MM-DD (epics only, for the roadmap)"),
		"target_date": p("string", "Target date YYYY-MM-DD (epics only, not before start_date)"),
		"version":     p("string", "Target version name (must exist; see get_project / create_version)"),
		"labels":      map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "Label names; unknown ones are created"},
		"estimate":    map[string]any{"type": []string{"number", "null"}, "description": "Estimate in the project's estimation unit (story points or hours, see get_project), e.g. 1, 2, 3, 5, 8, 13. null clears it."},
		"position":    map[string]any{"type": "string", "enum": []string{"top", "bottom"}, "description": "Rank position (default bottom)"},
	}),
	Run: func(c *session, a args) (any, error) {
		key, err := a.req("project_key")
		if err != nil {
			return nil, err
		}
		title, err := a.req("title")
		if err != nil {
			return nil, err
		}
		b, err := c.bundle(key)
		if err != nil {
			return nil, err
		}
		body := map[string]any{"title": title}
		if d, ok := a.str("description"); ok {
			body["description"] = d
		}
		if pr, ok := a.str("priority"); ok && pr != "" {
			body["priority"] = pr
		}
		if pos, ok := a.str("position"); ok {
			body["position"] = pos
		}
		if v, ok := a["estimate"].(float64); ok {
			body["estimate"] = v
		}
		if s, ok := a.str("version"); ok && s != "" {
			v, err := b.version(s)
			if err != nil {
				return nil, err
			}
			body["version_id"] = v.ID
		}
		if s, ok := a.str("status"); ok && s != "" {
			l, err := b.lane(s)
			if err != nil {
				return nil, err
			}
			body["lane_id"] = l.ID
		}
		if names, ok, err := a.strList("labels"); err != nil {
			return nil, err
		} else if ok {
			if body["label_ids"], err = c.labelIDs(b, names); err != nil {
				return nil, err
			}
		}
		if s, ok := a.str("type"); ok && s != "" {
			t, err := b.issueType(s)
			if err != nil {
				return nil, err
			}
			body["type_id"] = t.ID
		}
		if s, ok := a.str("assignee"); ok && s != "" {
			m, err := b.member(s, c.user)
			if err != nil {
				return nil, err
			}
			body["assignee_id"] = m.UserID
		}
		if s, ok := a.str("sprint"); ok && s != "" && !strings.EqualFold(s, "backlog") {
			sp, err := b.sprint(s)
			if err != nil {
				return nil, err
			}
			body["sprint_id"] = sp.ID
		}
		if pk, ok := a.str("parent_key"); ok && pk != "" {
			id, err := c.issueID(pk)
			if err != nil {
				return nil, err
			}
			body["parent_id"] = id
		}
		if ek, ok := a.str("epic"); ok && !a.isNull("epic") {
			id, err := c.epicID(b, ek)
			if err != nil {
				return nil, err
			}
			body["epic_id"] = id
		}
		for _, f := range []string{"start_date", "target_date"} {
			if s, ok := a.str(f); ok && !a.isNull(f) {
				body[f] = s
			}
		}
		var created domain.IssueSummary
		if err := c.api("POST", "/projects/"+url.PathEscape(b.Project.Key)+"/issues", body, &created); err != nil {
			return nil, err
		}
		return map[string]any{"created": c.view(b, created)}, nil
	},
}

var toolUpdateIssue = tool{
	Name: "update_issue", Title: "Update issue",
	Description: "Changes fields of an issue. Only the fields you pass are changed. Pass null for assignee/sprint/parent_key/epic/dates to clear them. " +
		"Changing the type to the epic type takes the issue out of its open sprint, parent and epic (refused if it has subtasks); " +
		"changing an epic to another type takes its issues out of it and clears its dates.",
	Schema: obj([]string{"issue_key"}, map[string]any{
		"issue_key":           p("string", "Issue key, e.g. WEB-42"),
		"title":               p("string", "New title"),
		"type":                pNullable("Issue type name (see get_project), or null for none"),
		"description":         p("string", "New Markdown description (replaces the old one)"),
		"status":              p("string", "Lane name to move the issue to"),
		"priority":            prioritySchema,
		"assignee":            pNullable(`Username, "me", or null to unassign`),
		"sprint":              pNullable(`Sprint name/id, "active", or null for backlog`),
		"parent_key":          pNullable("Make it a subtask of this issue (it leaves its epic), or null to detach it (it keeps its former parent's epic unless you pass epic)"),
		"epic":                pNullable(`Move it into this epic (issue key of an epic in the same project), or null/"none" to take it out of its epic`),
		"start_date":          pNullable(`Start date YYYY-MM-DD (epics only), or null/"none" to clear`),
		"start_after_release": map[string]any{"type": "boolean", "description": "Epics only: true starts the epic the day after the release before its version's (replaces start_date, follows when releases move); false turns it off. A start_date turns it off too."},
		"target_date":         pNullable(`Target date YYYY-MM-DD (epics only, not before the start date), or null/"none" to clear`),
		"version":             pNullable("Target version name, or null to clear"),
		"labels":              map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "The issue's complete new set of label names (replaces the old set; [] removes all). Unknown names are created."},
		"estimate":            map[string]any{"type": []string{"number", "null"}, "description": "Estimate in the project's estimation unit (story points or hours, see get_project), e.g. 1, 2, 3, 5, 8, 13. null clears it."},
	}),
	Run: func(c *session, a args) (any, error) {
		key, err := a.req("issue_key")
		if err != nil {
			return nil, err
		}
		b, err := c.bundle(projectOfIssue(key))
		if err != nil {
			return nil, err
		}
		body := map[string]any{}
		for _, f := range []string{"title", "description", "priority"} {
			if s, ok := a.str(f); ok {
				body[f] = s
			}
		}
		if s, ok := a.str("status"); ok && s != "" {
			l, err := b.lane(s)
			if err != nil {
				return nil, err
			}
			body["lane_id"] = l.ID
		}
		if names, ok, err := a.strList("labels"); err != nil {
			return nil, err
		} else if ok {
			if body["label_ids"], err = c.labelIDs(b, names); err != nil {
				return nil, err
			}
		}
		if a.present("type") {
			if a.isNull("type") {
				body["type_id"] = nil
			} else {
				s, _ := a.str("type")
				t, err := b.issueType(s)
				if err != nil {
					return nil, err
				}
				body["type_id"] = t.ID
			}
		}
		if a.present("assignee") {
			if a.isNull("assignee") {
				body["assignee_id"] = nil
			} else {
				s, _ := a.str("assignee")
				m, err := b.member(s, c.user)
				if err != nil {
					return nil, err
				}
				body["assignee_id"] = m.UserID
			}
		}
		if a.present("sprint") {
			s, _ := a.str("sprint")
			if a.isNull("sprint") || strings.EqualFold(s, "backlog") {
				body["sprint_id"] = nil
			} else {
				sp, err := b.sprint(s)
				if err != nil {
					return nil, err
				}
				body["sprint_id"] = sp.ID
			}
		}
		if a.present("parent_key") {
			if a.isNull("parent_key") {
				body["parent_id"] = nil
			} else {
				pk, _ := a.str("parent_key")
				id, err := c.issueID(pk)
				if err != nil {
					return nil, err
				}
				body["parent_id"] = id
			}
		}
		if a.present("epic") {
			if a.isNull("epic") {
				body["epic_id"] = nil
			} else {
				ek, _ := a.str("epic")
				id, err := c.epicID(b, ek)
				if err != nil {
					return nil, err
				}
				body["epic_id"] = id
			}
		}
		for _, f := range []string{"start_date", "target_date"} {
			if a.present(f) {
				if a.isNull(f) {
					body[f] = nil
				} else {
					body[f], _ = a.str(f)
				}
			}
		}
		if a.present("start_after_release") {
			on, ok := a["start_after_release"].(bool)
			if !ok {
				return nil, errors.New("start_after_release must be true or false")
			}
			body["start_after_release"] = on
		}
		if a.present("version") {
			if a.isNull("version") {
				body["version_id"] = nil
			} else {
				s, _ := a.str("version")
				v, err := b.version(s)
				if err != nil {
					return nil, err
				}
				body["version_id"] = v.ID
			}
		}
		if a.present("estimate") {
			if v, ok := a["estimate"].(float64); ok {
				body["estimate"] = v
			} else if a.isNull("estimate") {
				body["estimate"] = nil
			} else {
				return nil, errors.New("estimate must be a number or null")
			}
		}
		if len(body) == 0 {
			return nil, errors.New("nothing to update: pass at least one field")
		}
		var d domain.IssueDetail
		if err := c.api("PATCH", "/issues/"+url.PathEscape(key), body, &d); err != nil {
			return nil, err
		}
		return map[string]any{"updated": c.view(b, d.IssueSummary)}, nil
	},
}

var toolRankIssue = tool{
	Name: "rank_issue", Title: "Reorder issue",
	Description: "Changes an issue's priority order (rank) in backlog and board: put it at the top/bottom, or directly before/after another issue. Optionally also changes its status.",
	Schema: obj([]string{"issue_key"}, map[string]any{
		"issue_key": p("string", "Issue to move"),
		"position":  map[string]any{"type": "string", "enum": []string{"top", "bottom"}, "description": "Move to the top or bottom of the project's rank order"},
		"before":    p("string", "Place directly before this issue key"),
		"after":     p("string", "Place directly after this issue key"),
		"status":    p("string", "Optional new lane name"),
	}),
	Run: func(c *session, a args) (any, error) {
		key, err := a.req("issue_key")
		if err != nil {
			return nil, err
		}
		b, err := c.bundle(projectOfIssue(key))
		if err != nil {
			return nil, err
		}
		var all []domain.IssueSummary
		if err := c.api("GET", "/projects/"+url.PathEscape(b.Project.Key)+"/issues", nil, &all); err != nil {
			return nil, err
		}
		find := func(k string) (*domain.IssueSummary, error) {
			for i := range all {
				if strings.EqualFold(all[i].Key, k) {
					return &all[i], nil
				}
			}
			return nil, fmt.Errorf("issue %s not found in %s", k, b.Project.Key)
		}
		self, err := find(key)
		if err != nil {
			return nil, err
		}
		body := map[string]any{}
		pos, _ := a.str("position")
		before, _ := a.str("before")
		after, _ := a.str("after")
		switch {
		case before != "":
			x, err := find(before)
			if err != nil {
				return nil, err
			}
			body["next_id"] = x.ID
		case after != "":
			x, err := find(after)
			if err != nil {
				return nil, err
			}
			body["prev_id"] = x.ID
		case pos == "top":
			for _, x := range all {
				if x.ID != self.ID {
					body["next_id"] = x.ID
					break
				}
			}
		case pos == "bottom":
			for i := len(all) - 1; i >= 0; i-- {
				if all[i].ID != self.ID {
					body["prev_id"] = all[i].ID
					break
				}
			}
		}
		if s, ok := a.str("status"); ok && s != "" {
			l, err := b.lane(s)
			if err != nil {
				return nil, err
			}
			body["lane_id"] = l.ID
		}
		if len(body) == 0 {
			return nil, errors.New("pass position, before, after or status")
		}
		var moved domain.IssueSummary
		if err := c.api("POST", "/issues/"+url.PathEscape(self.Key)+"/move", body, &moved); err != nil {
			return nil, err
		}
		return map[string]any{"moved": c.view(b, moved)}, nil
	},
}

var toolDeleteIssue = tool{
	Name: "delete_issue", Title: "Delete issue", Destructive: true,
	Description: "Permanently deletes an issue including its subtasks, comments and attachments. Cannot be undone. Deleting an epic keeps its issues; they just leave the epic.",
	Schema:      obj([]string{"issue_key"}, map[string]any{"issue_key": p("string", "Issue key, e.g. WEB-42")}),
	Run: func(c *session, a args) (any, error) {
		key, err := a.req("issue_key")
		if err != nil {
			return nil, err
		}
		if err := c.api("DELETE", "/issues/"+url.PathEscape(key), nil, nil); err != nil {
			return nil, err
		}
		return map[string]any{"deleted": strings.ToUpper(key)}, nil
	},
}

var toolCloneIssue = tool{
	Name: "clone_issue", Title: "Clone issue",
	Description: "Creates a copy of an issue in the first lane: title, description, type, priority, estimate, version, labels, sprint, parent, epic and roadmap dates are copied; " +
		"assignee, comments, attachments, links and history are not. The copy is linked to the original (relates). Returns the new issue.",
	Schema: obj([]string{"issue_key"}, map[string]any{
		"issue_key": p("string", "Issue key, e.g. WEB-42"),
		"subtasks":  p("boolean", "Also copy its subtasks (default false; ignored when the issue is itself a subtask)"),
	}),
	Run: func(c *session, a args) (any, error) {
		key, err := a.req("issue_key")
		if err != nil {
			return nil, err
		}
		b, err := c.bundle(projectOfIssue(key))
		if err != nil {
			return nil, err
		}
		var created domain.IssueSummary
		if err := c.api("POST", "/issues/"+url.PathEscape(key)+"/clone", map[string]any{"subtasks": a.bool("subtasks")}, &created); err != nil {
			return nil, err
		}
		return map[string]any{"created": c.view(b, created)}, nil
	},
}

func allLabelIDs(b *projectBundle) []int64 {
	ids := make([]int64, len(b.Labels))
	for i, l := range b.Labels {
		ids[i] = l.ID
	}
	return ids
}

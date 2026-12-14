package mcp

// Agent-friendly views: issues are presented with names (status, usernames, sprint and
// version names) instead of internal IDs.

import (
	"fmt"
	"kanban/internal/domain"
	"net/url"
	"strings"
)

type agentIssue struct {
	Key       string   `json:"key"`
	Title     string   `json:"title"`
	Type      string   `json:"type,omitempty"`
	Status    string   `json:"status"`
	Done      bool     `json:"done"`
	Priority  string   `json:"priority"`
	Estimate  *float64 `json:"estimate,omitempty"`
	Assignee  *string  `json:"assignee"`
	Reporter  *string  `json:"reporter,omitempty"`
	Sprint    *string  `json:"sprint,omitempty"`
	Version   *string  `json:"version,omitempty"`
	Labels    []string `json:"labels,omitempty"`
	Parent    *string  `json:"parent,omitempty"`
	Epic      *string  `json:"epic,omitempty"` // key of the issue's epic
	IsEpic    bool     `json:"is_epic,omitempty"`
	StartDate *string  `json:"start_date,omitempty"` // epics only
	// the start is "from the previous release" (StartDate is then the computed day, if any)
	StartAfterRelease bool     `json:"start_after_release,omitempty"`
	TargetDate        *string  `json:"target_date,omitempty"`
	Progress          string   `json:"progress,omitempty"` // an epic's issues done
	Subtasks          string   `json:"subtasks,omitempty"`
	Comments          int      `json:"comments,omitempty"`
	Attachments       int      `json:"attachments,omitempty"`
	UpdatedAt         string   `json:"updated_at"`
	BlockedBy         []string `json:"blocked_by,omitempty"`
	URL               string   `json:"url"`
}

func (c *session) view(b *projectBundle, i domain.IssueSummary) agentIssue {
	v := agentIssue{
		Key: i.Key, Title: i.Title, Priority: i.Priority, Estimate: i.Estimate,
		Assignee: b.username(i.AssigneeID), Reporter: b.username(i.ReporterID),
		Sprint: b.sprintName(i.SprintID), Version: b.versionName(i.VersionID), Parent: i.ParentKey,
		Epic: i.EpicKey, StartDate: i.StartDate, TargetDate: i.TargetDate,
		Labels: b.labelNames(i.LabelIDs), Type: b.typeName(i.TypeID),
		Comments: i.CommentCount, Attachments: i.AttachmentCount,
		UpdatedAt: i.UpdatedAt, URL: c.base + "/i/" + i.Key,
	}
	if i.StartAfterRelease {
		v.StartAfterRelease, v.StartDate = true, releaseStart(b, i)
	}
	if l := b.laneByID(i.LaneID); l != nil {
		v.Status, v.Done = l.Name, l.IsDone
	}
	if i.SubtaskCount > 0 {
		v.Subtasks = fmt.Sprintf("%d/%d done", i.SubtaskDone, i.SubtaskCount)
	}
	if b.isEpicType(i.TypeID) {
		v.IsEpic = true
		v.Progress = epicProgress(i)
	}
	return v
}

// agentSearchHit is a search_issues hit: the issue plus where it lives and why it matched.
type agentSearchHit struct {
	agentIssue
	Project   string  `json:"project"`
	EpicTitle *string `json:"epic_title,omitempty"` // for subtasks: their parent's epic
	Snippet   string  `json:"snippet,omitempty"`    // description text around the match (title didn't match)
}

// searchView renders a hit with the project's names; if the project can't be loaded, the names the
// search itself returned stand in (status, type, assignee).
func (c *session) searchView(h domain.SearchHit) agentSearchHit {
	v := agentSearchHit{Project: h.ProjectName, EpicTitle: h.EpicTitle, Snippet: h.Snippet}
	if b, err := c.bundle(projectOfIssue(h.Key)); err == nil {
		v.agentIssue = c.view(b, h.IssueSummary)
		return v
	}
	v.agentIssue = agentIssue{
		Key: h.Key, Title: h.Title, Status: h.Status, Done: h.StatusTone == "done", Priority: h.Priority,
		Assignee: h.AssigneeName, Parent: h.ParentKey, Epic: h.EpicKey, IsEpic: h.IsEpic,
		UpdatedAt: h.UpdatedAt, URL: c.base + "/i/" + h.Key,
	}
	if h.TypeName != nil {
		v.Type = *h.TypeName
	}
	return v
}

func epicProgress(i domain.IssueSummary) string {
	return fmt.Sprintf("%d/%d issues done", i.ChildDone, i.ChildCount)
}

// epicView is the compact form of an epic in get_project.
func epicView(b *projectBundle, i domain.IssueSummary) map[string]any {
	status, done := "", false
	if l := b.laneByID(i.LaneID); l != nil {
		status, done = l.Name, l.IsDone
	}
	m := map[string]any{"key": i.Key, "title": i.Title, "status": status, "done": done,
		"start_date": i.StartDate, "target_date": i.TargetDate, "version": b.versionName(i.VersionID),
		"progress": epicProgress(i)}
	if i.StartAfterRelease {
		m["start_date"], m["start_after_release"] = releaseStart(b, i), true
	}
	return m
}

// releaseStart is the computed start of an epic "from the previous release" (nil when there is none).
func releaseStart(b *projectBundle, i domain.IssueSummary) *string {
	if d := domain.ReleaseStart(i.VersionID, b.Versions); d != "" {
		return &d
	}
	return nil
}

// linkContext loads the project's links plus a lookup of all its issues (incl. closed sprints); the
// other-project end of a link comes with the link (Foreign).
type linkContext struct {
	links  []domain.IssueLink
	issues map[int64]domain.IssueSummary
	b      *projectBundle
}

func (c *session) linkContext(b *projectBundle) (*linkContext, error) {
	lc := &linkContext{b: b, issues: map[int64]domain.IssueSummary{}}
	if err := c.api("GET", "/projects/"+url.PathEscape(b.Project.Key)+"/links", nil, &lc.links); err != nil {
		return nil, err
	}
	var all []domain.IssueSummary
	if err := c.api("GET", "/projects/"+url.PathEscape(b.Project.Key)+"/issues?include_closed=1", nil, &all); err != nil {
		return nil, err
	}
	for _, i := range all {
		lc.issues[i.ID] = i
	}
	return lc, nil
}

// blockedBy lists the keys of unfinished issues that block the given issue.
func (lc *linkContext) blockedBy(id int64) []string {
	var out []string
	for _, l := range lc.links {
		if l.Type != "blocks" || l.TargetID != id {
			continue
		}
		if f := l.Foreign; f != nil && strings.EqualFold(f.Key, l.SourceKey) {
			if !f.Done {
				out = append(out, l.SourceKey) // a blocker in another project
			}
			continue
		}
		src, ok := lc.issues[l.SourceID]
		if !ok {
			continue
		}
		if lane := lc.b.laneByID(src.LaneID); lane != nil && lane.IsDone {
			continue
		}
		out = append(out, l.SourceKey)
	}
	return out
}

// linksOf describes all links of an issue from its own point of view.
func (lc *linkContext) linksOf(id int64) []map[string]any {
	out := []map[string]any{}
	for _, l := range lc.links {
		var otherID int64
		var otherKey, typ string
		switch {
		case l.SourceID == id:
			otherID, otherKey, typ = l.TargetID, l.TargetKey, l.Type
		case l.TargetID == id:
			otherID, otherKey, typ = l.SourceID, l.SourceKey, domain.InverseLinkType(l.Type)
		default:
			continue
		}
		if f := l.Foreign; f != nil && strings.EqualFold(f.Key, otherKey) {
			if f.Hidden {
				out = append(out, map[string]any{"type": typ, "key": f.Key, "hidden": true, "done": f.Done})
			} else {
				out = append(out, map[string]any{"type": typ, "key": f.Key, "title": f.Title, "status": f.Status, "project": f.ProjectName})
			}
			continue
		}
		other, ok := lc.issues[otherID]
		if !ok {
			continue
		}
		status := ""
		if lane := lc.b.laneByID(other.LaneID); lane != nil {
			status = lane.Name
		}
		out = append(out, map[string]any{"type": typ, "key": other.Key, "title": other.Title, "status": status})
	}
	return out
}

func (c *session) issueView(key string) (any, error) {
	var d domain.IssueDetail
	if err := c.api("GET", "/issues/"+url.PathEscape(key), nil, &d); err != nil {
		return nil, err
	}
	b, err := c.bundle(d.ProjectKey)
	if err != nil {
		return nil, err
	}
	subs := make([]agentIssue, 0, len(d.Subtasks))
	for _, s := range d.Subtasks {
		subs = append(subs, c.view(b, s))
	}
	type comment struct {
		ID        int64  `json:"id"`
		Author    string `json:"author"`
		Body      string `json:"body"`
		CreatedAt string `json:"created_at"`
		EditedAt  string `json:"edited_at,omitempty"`
		// Visibility is set for replies to and from the customer (customer tickets): external.
		Visibility string `json:"visibility,omitempty"`
		Customer   bool   `json:"by_customer,omitempty"`
	}
	comments := make([]comment, 0, len(d.Comments))
	for _, cm := range d.Comments {
		author := cm.UserName
		if u := b.username(cm.UserID); u != nil {
			author = *u
		}
		edited := ""
		if cm.UpdatedAt != "" && cm.UpdatedAt != cm.CreatedAt {
			edited = cm.UpdatedAt
		}
		vis := ""
		if cm.Visibility == domain.VisibilityExternal {
			vis = cm.Visibility
		}
		comments = append(comments, comment{cm.ID, author, cm.Body, cm.CreatedAt, edited, vis, cm.ByCustomer})
	}
	atts := make([]map[string]any, 0, len(d.Attachments))
	for _, at := range d.Attachments {
		atts = append(atts, attachmentView(c, at))
	}
	history := []string{}
	for i, ac := range d.Activities {
		if i >= 20 {
			break
		}
		line := ac.CreatedAt + " " + ac.UserName + " " + ac.Action
		if ac.Action == "link_changed" {
			// field: the new type, old_value: the old one, new_value: the other issue
			line += fmt.Sprintf(" %s: %s → %s", ac.NewValue, ac.OldValue, ac.Field)
		} else {
			if ac.Field != "" {
				line += " " + ac.Field
			}
			if ac.OldValue != "" || ac.NewValue != "" {
				line += fmt.Sprintf(": %q → %q", ac.OldValue, ac.NewValue)
			}
		}
		history = append(history, line)
	}
	view := c.view(b, d.IssueSummary)
	links := []map[string]any{}
	lc, lcErr := c.linkContext(b)
	if lcErr == nil {
		view.BlockedBy = lc.blockedBy(d.ID)
		links = lc.linksOf(d.ID)
	}
	out := map[string]any{
		"issue":          view,
		"links":          links,
		"description":    d.Description,
		"subtasks":       subs,
		"comments":       comments,
		"attachments":    atts,
		"recent_history": history,
		"your_role":      d.Role,
	}
	if d.CustomerID != nil {
		contacts := []string{}
		for _, ct := range d.Contacts {
			if ct.Email == "" { // hidden from viewers
				contacts = append(contacts, ct.Name)
			} else {
				contacts = append(contacts, ct.Name+" <"+ct.Email+">")
			}
		}
		out["customer_ticket"] = map[string]any{"customer": d.CustomerName, "contacts": contacts}
	}
	watchers, watching := []string{}, false
	for _, id := range d.WatcherIDs {
		watching = watching || (c.user != nil && id == c.user.ID)
		if u := b.username(&id); u != nil {
			watchers = append(watchers, *u)
		}
	}
	out["watchers"], out["watching"] = watchers, watching
	// GitLab merge requests and commits that mention the issue (only when there are any).
	var refs []struct {
		Kind   string `json:"kind"`
		ExtID  string `json:"ext_id"`
		Title  string `json:"title"`
		URL    string `json:"url"`
		State  string `json:"state"`
		Author string `json:"author"`
	}
	if err := c.api("GET", "/issues/"+url.PathEscape(d.Key)+"/refs", nil, &refs); err == nil && len(refs) > 0 {
		out["gitlab_refs"] = refs
	}
	if d.EpicKey != nil {
		epic := map[string]any{"key": *d.EpicKey}
		if lcErr == nil && d.EpicID != nil {
			if e, ok := lc.issues[*d.EpicID]; ok {
				epic["title"] = e.Title
			}
		}
		out["epic"] = epic
	}
	if view.IsEpic {
		children := make([]map[string]any, 0, len(d.Children))
		for _, ch := range d.Children {
			cv := c.view(b, ch)
			children = append(children, map[string]any{"key": cv.Key, "title": cv.Title, "status": cv.Status, "done": cv.Done})
		}
		out["children"] = children
	}
	return out, nil
}

package mcp

// Name → ID resolution. Agents address lanes, users, sprints and versions by name;
// these helpers translate them using the project bundle (GET /api/projects/{key}).

import (
	"errors"
	"fmt"
	"kanban/internal/domain"
	"strconv"
	"strings"
)

// projectBundle is the JSON of GET /api/projects/{key}.
type projectBundle struct {
	Project  domain.Project      `json:"project"`
	Lanes    []domain.Lane       `json:"lanes"`
	Members  []domain.Member     `json:"members"`
	Sprints  []*domain.Sprint    `json:"sprints"`
	Versions []*domain.Version   `json:"versions"`
	Labels   []*domain.Label     `json:"labels"`
	Types    []*domain.IssueType `json:"issue_types"`
}

func projectOfIssue(issueKey string) string {
	if i := strings.LastIndex(issueKey, "-"); i > 0 {
		return strings.ToUpper(issueKey[:i])
	}
	return ""
}

func (b *projectBundle) lane(name string) (*domain.Lane, error) {
	for i := range b.Lanes {
		if strings.EqualFold(b.Lanes[i].Name, name) || strconv.FormatInt(b.Lanes[i].ID, 10) == name {
			return &b.Lanes[i], nil
		}
	}
	names := make([]string, len(b.Lanes))
	for i, l := range b.Lanes {
		names[i] = l.Name
	}
	return nil, fmt.Errorf("unknown status %q; valid: %s", name, strings.Join(names, ", "))
}

func (b *projectBundle) laneByID(id int64) *domain.Lane {
	for i := range b.Lanes {
		if b.Lanes[i].ID == id {
			return &b.Lanes[i]
		}
	}
	return nil
}

func (b *projectBundle) member(ref string, me *domain.User) (*domain.Member, error) {
	ref = strings.TrimPrefix(strings.TrimSpace(ref), "@")
	if strings.EqualFold(ref, "me") {
		ref = me.Username
	}
	for i := range b.Members {
		m := &b.Members[i]
		if strings.EqualFold(m.Username, ref) || strings.EqualFold(m.Email, ref) || strconv.FormatInt(m.UserID, 10) == ref {
			return m, nil
		}
	}
	return nil, fmt.Errorf("unknown user %q in project %s (use a username from get_project)", ref, b.Project.Key)
}

func (b *projectBundle) username(id *int64) *string {
	if id == nil {
		return nil
	}
	for _, m := range b.Members {
		if m.UserID == *id {
			s := m.Username
			return &s
		}
	}
	s := "user#" + strconv.FormatInt(*id, 10)
	return &s
}

func (b *projectBundle) sprint(ref string) (*domain.Sprint, error) {
	ref = strings.TrimSpace(ref)
	for _, s := range b.Sprints {
		if strings.EqualFold(ref, "active") && s.State == "active" {
			return s, nil
		}
		if strings.EqualFold(s.Name, ref) || strconv.FormatInt(s.ID, 10) == ref {
			return s, nil
		}
	}
	if strings.EqualFold(ref, "active") {
		return nil, errors.New("project has no active sprint")
	}
	return nil, fmt.Errorf("unknown sprint %q", ref)
}

func (b *projectBundle) version(ref string) (*domain.Version, error) {
	ref = strings.TrimSpace(ref)
	for _, v := range b.Versions {
		if strings.EqualFold(v.Name, ref) || strconv.FormatInt(v.ID, 10) == ref {
			return v, nil
		}
	}
	names := make([]string, len(b.Versions))
	for i, v := range b.Versions {
		names[i] = v.Name
	}
	return nil, fmt.Errorf("unknown version %q; existing: %s (create it with create_version)", ref, strings.Join(names, ", "))
}

func (b *projectBundle) versionName(id *int64) *string {
	if id == nil {
		return nil
	}
	for _, v := range b.Versions {
		if v.ID == *id {
			n := v.Name
			return &n
		}
	}
	return nil
}

func (b *projectBundle) sprintName(id *int64) *string {
	if id == nil {
		return nil
	}
	for _, s := range b.Sprints {
		if s.ID == *id {
			n := s.Name
			return &n
		}
	}
	return nil
}

// label resolves a label by name, or else by id. A name always wins, so a label called "12"
// is never mistaken for the label with id 12.
func (b *projectBundle) label(ref string) *domain.Label {
	if l := b.labelByName(ref); l != nil {
		return l
	}
	for _, l := range b.Labels {
		if strconv.FormatInt(l.ID, 10) == strings.TrimSpace(ref) {
			return l
		}
	}
	return nil
}

// labelByName resolves a label by name only (whitespace normalized like the server does).
func (b *projectBundle) labelByName(name string) *domain.Label {
	name = strings.Join(strings.Fields(name), " ")
	for _, l := range b.Labels {
		if strings.EqualFold(l.Name, name) {
			return l
		}
	}
	return nil
}

// labelNames maps label ids to names (unknown ids are skipped).
func (b *projectBundle) labelNames(ids []int64) []string {
	out := []string{}
	for _, id := range ids {
		for _, l := range b.Labels {
			if l.ID == id {
				out = append(out, l.Name)
			}
		}
	}
	return out
}

func (b *projectBundle) issueType(ref string) (*domain.IssueType, error) {
	ref = strings.Join(strings.Fields(ref), " ")
	for _, t := range b.Types { // names first, as for labels
		if strings.EqualFold(t.Name, ref) {
			return t, nil
		}
	}
	for _, t := range b.Types {
		if strconv.FormatInt(t.ID, 10) == ref {
			return t, nil
		}
	}
	names := make([]string, len(b.Types))
	for i, t := range b.Types {
		names[i] = t.Name
	}
	return nil, fmt.Errorf("unknown type %q; valid: %s", ref, strings.Join(names, ", "))
}

// isEpicType reports whether id is the project's epic type.
func (b *projectBundle) isEpicType(id *int64) bool {
	if id == nil {
		return false
	}
	for _, t := range b.Types {
		if t.ID == *id {
			return t.IsEpic
		}
	}
	return false
}

// hasEpicType reports whether the project has an epic type.
func (b *projectBundle) hasEpicType() bool {
	for _, t := range b.Types {
		if t.IsEpic {
			return true
		}
	}
	return false
}

// epic resolves an epic by issue key among the project's issues.
func (b *projectBundle) epic(issues []domain.IssueSummary, key string) (*domain.IssueSummary, error) {
	key = strings.TrimSpace(key)
	var keys []string
	for i := range issues {
		if !b.isEpicType(issues[i].TypeID) {
			continue
		}
		if strings.EqualFold(issues[i].Key, key) {
			return &issues[i], nil
		}
		keys = append(keys, issues[i].Key)
	}
	if len(keys) == 0 {
		return nil, fmt.Errorf("unknown epic %q: project %s has no epics", key, b.Project.Key)
	}
	return nil, fmt.Errorf("unknown epic %q; epics: %s", key, strings.Join(keys, ", "))
}

func (b *projectBundle) typeName(id *int64) string {
	if id == nil {
		return ""
	}
	for _, t := range b.Types {
		if t.ID == *id {
			return t.Name
		}
	}
	return ""
}

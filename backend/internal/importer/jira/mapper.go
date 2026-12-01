package jira

import (
	"context"
	"encoding/json"
	"fmt"
	"kanban/internal/importer"
	"math"
	"path"
	"sort"
	"strings"
)

// Mapping of fetched Jira data into the importer bundle.

type sprintVal struct {
	ID           string
	Name         string
	State        string // active | planned | closed
	Goal         string
	StartDate    string
	EndDate      string
	CompleteDate string
}

type mapper struct {
	s        *Source
	statuses map[string]*statusInfo
	versions map[string]bool

	users   map[string]*importer.User
	sprints map[string]*importer.Sprint
	issues  []importer.Issue
	rank    map[string]string     // issue id → lexorank
	byKey   map[string]string     // key → id
	info    map[string]*issueInfo // issue id → hierarchy data, resolved in finish
	links   []importer.Link
	linkSet map[string]bool

	rawSP   map[string]*float64 // issue id → story points
	rawTime map[string]*float64 // issue id → original estimate (seconds)

	unknownPriorities map[string]bool
	multiVersions     int
	otherParents      int // parent is neither the epic nor a sub-task parent
	nestedEpics       int // epic below an epic
	subtaskEpics      int // sub-task with an Epic Link of its own
	epicOutside       int // Epic Link to an epic that is not imported
	droppedParents    int
}

// issueInfo is what the epic resolution in finish needs to know about an issue.
type issueInfo struct {
	typ        apiIssueType
	parentID   string        // parent of a non-sub-task (Cloud: epic or higher level)
	parentType *apiIssueType // the parent's type, if Jira sent it with the parent
	epicKey    string        // legacy "Epic Link" custom field
	start, due string        // an epic's start / target date (YYYY-MM-DD, may be empty)
}

func newMapper(s *Source, statuses map[string]*statusInfo, versions []importer.Version) *mapper {
	m := &mapper{
		s: s, statuses: statuses, versions: map[string]bool{},
		users: map[string]*importer.User{}, sprints: map[string]*importer.Sprint{}, rank: map[string]string{},
		byKey: map[string]string{}, info: map[string]*issueInfo{}, linkSet: map[string]bool{},
		rawSP: map[string]*float64{}, rawTime: map[string]*float64{}, unknownPriorities: map[string]bool{},
	}
	for _, v := range versions {
		m.versions[v.ExternalID] = true
	}
	return m
}

func (m *mapper) user(u *apiUser) string {
	id := u.id()
	if id == "" {
		return ""
	}
	if _, ok := m.users[id]; !ok {
		active := true
		if u.Active != nil {
			active = *u.Active
		}
		m.users[id] = &importer.User{ExternalID: id, Name: u.DisplayName, Email: unmaskEmail(u.EmailAddress), Username: u.Name, Active: active}
	} else if m.users[id].Email == "" && u.EmailAddress != "" {
		m.users[id].Email = unmaskEmail(u.EmailAddress)
	}
	return id
}

// text converts a description or comment; att maps attachment file names of the issue to their
// ids, so that wiki images and attachment links point to the imported files.
func (m *mapper) text(raw json.RawMessage, att map[string]string) string {
	if m.s.api != "3" {
		var str string
		if json.Unmarshal(raw, &str) == nil {
			return wikiConv{att: att}.markdown(str)
		}
	}
	return linkADFMedia(adfToMarkdown(raw), att) // some v2 fields may still carry ADF on Cloud
}

// linkADFMedia points the "📎 name" references the ADF conversion leaves for media nodes to the
// issue's attachment of that name (ADF media ids are Atlassian media ids, not attachment ids).
func linkADFMedia(md string, att map[string]string) string {
	if len(att) == 0 || !strings.Contains(md, "📎 ") {
		return md
	}
	names := make([]string, 0, len(att))
	for n := range att {
		names = append(names, n)
	}
	sort.Slice(names, func(i, j int) bool { return len(names[i]) > len(names[j]) }) // longest first
	// one pass, longest names first: a replacement is never matched again
	pairs := make([]string, 0, 2*len(names))
	for _, n := range names {
		if isImageName(n) {
			pairs = append(pairs, "📎 "+n, "!["+mdLinkText(n)+"](attachment:"+att[n]+")")
		} else {
			pairs = append(pairs, "📎 "+n, "[📎 "+mdLinkText(n)+"](attachment:"+att[n]+")")
		}
	}
	return strings.NewReplacer(pairs...).Replace(md)
}

func isImageName(n string) bool {
	switch strings.ToLower(path.Ext(n)) {
	case ".png", ".jpg", ".jpeg", ".gif", ".webp":
		return true
	}
	return false
}

func (m *mapper) addIssue(ctx context.Context, is apiIssue) error {
	var f apiFields
	if err := json.Unmarshal(is.Fields, &f); err != nil {
		return fmt.Errorf("jira: issue %s: %w", is.Key, err)
	}
	var custom map[string]json.RawMessage
	_ = json.Unmarshal(is.Fields, &custom)

	m.byKey[is.Key] = is.ID
	st, ok := m.statuses[f.Status.ID]
	if !ok && f.Status.ID != "" { // status not listed for the project (e.g. changed workflow): add it
		st = &statusInfo{
			Status: importer.Status{ExternalID: f.Status.ID, Name: f.Status.Name, IsDone: f.Status.StatusCategory.Key == "done"},
			cat:    categoryRank(f.Status.StatusCategory.Key),
			order:  len(m.statuses),
		}
		m.statuses[f.Status.ID] = st
	}

	prio, prioID := "", ""
	if f.Priority != nil {
		prio, prioID = f.Priority.Name, f.Priority.ID
	}
	mapped, known := mapPriority(prioID, prio)
	if !known && !m.unknownPriorities[prio] {
		m.unknownPriorities[prio] = true
	}

	// attachments by file name (the newest wins, as in Jira's own rendering)
	att := map[string]string{}
	for _, a := range f.Attachment {
		att[a.Filename] = a.ID
	}
	// components become labels too; sub-task issue types are structure, not a type of their own
	labels := append([]string{}, f.Labels...)
	for _, c := range f.Components {
		if n := strings.TrimSpace(c.Name); n != "" {
			labels = append(labels, n)
		}
	}
	typ := f.IssueType.Name
	if f.IssueType.Subtask {
		typ = ""
	}

	out := importer.Issue{
		ExternalID:  is.ID,
		Key:         is.Key,
		Number:      keyNumber(is.Key),
		Title:       strings.TrimSpace(f.Summary),
		Description: m.text(f.Description, att),
		StatusID:    f.Status.ID,
		Priority:    mapped,
		Type:        typ,
		AssigneeID:  m.user(f.Assignee),
		ReporterID:  m.user(f.Reporter),
		Labels:      labels,
		CreatedAt:   normalizeTime(f.Created),
		UpdatedAt:   normalizeTime(f.Updated),
	}
	if out.Title == "" {
		out.Title = is.Key
	}

	// hierarchy: only real subtasks become subtasks; epic children (parent or legacy Epic Link)
	// and other parents are resolved in finish, once all issue types are known
	inf := &issueInfo{typ: f.IssueType, due: f.DueDate}
	// dates: "Start date" (else Advanced Roadmaps' "Target start"), due date (else "Target end")
	date := func(id string) string {
		var v *string
		if id != "" && json.Unmarshal(custom[id], &v) == nil && v != nil {
			return normalizeDate(*v)
		}
		return ""
	}
	if inf.start = date(m.s.f.StartDate); inf.start == "" {
		inf.start = date(m.s.f.TargetStart)
	}
	if normalizeDate(inf.due) == "" {
		inf.due = date(m.s.f.TargetEnd)
	}
	if f.Parent != nil && f.Parent.ID != "" {
		if f.IssueType.Subtask {
			out.ParentID = f.Parent.ID
		} else {
			inf.parentID = f.Parent.ID
			if f.Parent.Fields != nil {
				inf.parentType = f.Parent.Fields.IssueType
			}
		}
	}
	if m.s.f.EpicLink != "" {
		var epicKey string
		if json.Unmarshal(custom[m.s.f.EpicLink], &epicKey) == nil && epicKey != "" {
			inf.epicKey = epicKey
		}
	}
	m.info[is.ID] = inf

	// versions
	if len(f.FixVersions) > 0 {
		if m.versions[f.FixVersions[0].ID] {
			out.VersionID = f.FixVersions[0].ID
		}
		if len(f.FixVersions) > 1 {
			m.multiVersions++
		}
	}

	// sprints
	if m.s.f.Sprint != "" {
		if vals := parseSprints(custom[m.s.f.Sprint]); len(vals) > 0 {
			for _, v := range vals {
				if _, ok := m.sprints[v.ID]; !ok {
					m.sprints[v.ID] = &importer.Sprint{ExternalID: v.ID, Name: v.Name, Goal: v.Goal, State: v.State,
						StartDate: normalizeDate(v.StartDate), EndDate: normalizeDate(v.EndDate), ClosedAt: normalizeTime(v.CompleteDate)}
				}
			}
			out.SprintID = pickSprint(vals).ID
		}
	}

	// estimates (unit decided in finish)
	for _, id := range m.s.f.StoryPoints {
		var sp *float64
		if json.Unmarshal(custom[id], &sp) == nil && sp != nil {
			m.rawSP[is.ID] = sp
			break
		}
	}
	if f.TimeOriginalEstimate != nil && *f.TimeOriginalEstimate > 0 {
		m.rawTime[is.ID] = f.TimeOriginalEstimate
	}
	if m.s.f.Rank != "" {
		var r string
		if json.Unmarshal(custom[m.s.f.Rank], &r) == nil {
			m.rank[is.ID] = r
		}
	}

	// links (resolved against imported issues in finish)
	for _, l := range f.IssueLinks {
		typ := mapLinkType(l.Type.Name, l.Type.Outward)
		switch {
		case l.OutwardIssue != nil: // this issue <outward> other   e.g. A blocks B
			m.addLink(typ, is.ID, l.OutwardIssue.ID)
		case l.InwardIssue != nil: // other <outward> this issue    e.g. B is blocked by A → A blocks B
			m.addLink(typ, l.InwardIssue.ID, is.ID)
		}
	}

	comments, err := m.s.fetchAllComments(ctx, is.Key, f.Comment)
	if err != nil {
		return err
	}
	for _, c := range comments {
		ic := importer.Comment{ExternalID: c.ID, AuthorID: m.user(c.Author), Body: m.text(c.Body, att), CreatedAt: normalizeTime(c.Created), UpdatedAt: normalizeTime(c.Updated)}
		if c.Author != nil {
			ic.AuthorName = c.Author.DisplayName
		}
		out.Comments = append(out.Comments, ic)
	}
	for _, a := range f.Attachment {
		out.Attachments = append(out.Attachments, importer.Attachment{
			ExternalID: a.ID, Filename: a.Filename, Mime: a.MimeType, Size: a.Size,
			AuthorID: m.user(a.Author), CreatedAt: normalizeTime(a.Created), Fetch: m.s.attachmentFetcher(a.ID, a.Filename, a.Content),
		})
	}
	m.issues = append(m.issues, out)
	return nil
}

func (m *mapper) addLink(typ, src, dst string) {
	if src == "" || dst == "" || src == dst {
		return
	}
	k := typ + "|" + src + "|" + dst
	if typ == "relates" && src > dst { // undirected
		k = typ + "|" + dst + "|" + src
	}
	if m.linkSet[k] {
		return
	}
	m.linkSet[k] = true
	m.links = append(m.links, importer.Link{Type: typ, SourceID: src, TargetID: dst})
}

// resolveEpics picks the epic type and turns the children of epics (Cloud: parent; Server / older
// Cloud: the "Epic Link" field) into epic membership. A Kanban project has one epic type, epics
// cannot belong to an epic and sub-tasks follow their parent's epic: those relations become
// "relates" links instead (as do parents of other levels).
func (m *mapper) resolveEpics(b *importer.Bundle) {
	// Epic types: hierarchy level 1 / named "Epic", plus whatever an Epic Link points to (that
	// field only accepts epics, whatever their localized type name).
	names := map[string]bool{}
	for _, inf := range m.info {
		if inf.typ.isEpic() {
			names[inf.typ.Name] = true
		}
		if inf.parentType != nil && inf.parentType.isEpic() {
			names[inf.parentType.Name] = true
		}
		if id, ok := m.byKey[inf.epicKey]; ok && !m.info[id].typ.Subtask {
			names[m.info[id].typ.Name] = true
		}
	}
	epicType := ""
	if len(names) > 0 {
		sorted := make([]string, 0, len(names))
		for n := range names {
			sorted = append(sorted, n)
		}
		sort.Strings(sorted)
		epicType = sorted[0]
		for _, n := range sorted {
			if strings.EqualFold(n, "epic") {
				epicType = n
				break
			}
		}
		if len(sorted) > 1 {
			m.s.warnf("several Jira issue types are epics (%s) — only %q becomes the epic type; the others are imported as normal types and their children as \"relates\" links",
				strings.Join(sorted, ", "), epicType)
		}
		b.IssueTypes = append(b.IssueTypes, importer.IssueType{Name: epicType, IsEpic: true})
	}
	isEpicType := func(t *apiIssueType) bool { return t != nil && !t.Subtask && epicType != "" && t.Name == epicType }
	typeOf := func(id string, sent *apiIssueType) *apiIssueType {
		if inf, ok := m.info[id]; ok {
			return &inf.typ
		}
		return sent // not imported: what Jira sent along with the parent (Cloud only)
	}

	for i := range m.issues {
		is := &m.issues[i]
		inf := m.info[is.ExternalID]
		epic := isEpicType(&inf.typ)
		if epic {
			is.StartDate, is.TargetDate = inf.start, normalizeDate(inf.due)
		}
		if inf.parentID != "" {
			switch pt := typeOf(inf.parentID, inf.parentType); {
			case isEpicType(pt) && !epic:
				// also when the epic is not part of this import: the writer finds it if an
				// earlier run imported it, and reports it otherwise
				is.EpicID = inf.parentID
			case isEpicType(pt):
				m.addLink("relates", is.ExternalID, inf.parentID)
				m.nestedEpics++
			default:
				m.addLink("relates", is.ExternalID, inf.parentID)
				m.otherParents++
			}
		}
		if inf.epicKey == "" || is.EpicID != "" {
			continue
		}
		eid, ok := m.byKey[inf.epicKey]
		switch {
		case !ok:
			m.epicOutside++
		case !isEpicType(typeOf(eid, nil)): // an epic of a second epic type
			m.addLink("relates", is.ExternalID, eid)
			m.otherParents++
		case epic:
			m.addLink("relates", is.ExternalID, eid)
			m.nestedEpics++
		case inf.typ.Subtask:
			m.addLink("relates", is.ExternalID, eid)
			m.subtaskEpics++
		default:
			is.EpicID = eid
		}
	}
}

func (m *mapper) finish(b *importer.Bundle) {
	present := map[string]bool{}
	for _, is := range m.issues {
		present[is.ExternalID] = true
	}

	m.resolveEpics(b)

	// estimation unit: story points win, else original estimates in hours
	unit := "points"
	if len(m.rawSP) == 0 && len(m.rawTime) > 0 {
		unit = "hours"
	}
	b.Project.Estimation = unit

	for i := range m.issues {
		is := &m.issues[i]
		if is.ParentID != "" && !present[is.ParentID] {
			is.ParentID = ""
			m.droppedParents++
		}
		if unit == "points" {
			is.Estimate = m.rawSP[is.ExternalID]
		} else if t := m.rawTime[is.ExternalID]; t != nil {
			h := math.Round(*t/3600*100) / 100
			is.Estimate = &h
		}
	}

	// order: lexorank where present, then creation order
	created := map[string]int{}
	for i, is := range m.issues {
		created[is.ExternalID] = i
	}
	order := append([]importer.Issue{}, m.issues...)
	sort.SliceStable(order, func(i, j int) bool {
		ri, rj := m.rank[order[i].ExternalID], m.rank[order[j].ExternalID]
		if (ri == "") != (rj == "") {
			return ri != "" // ranked issues first
		}
		if ri != rj {
			return ri < rj
		}
		return created[order[i].ExternalID] < created[order[j].ExternalID]
	})
	pos := map[string]int{}
	for i, is := range order {
		pos[is.ExternalID] = i
	}
	for i := range m.issues {
		m.issues[i].Rank = pos[m.issues[i].ExternalID]
	}
	b.Issues = m.issues

	// links between imported issues only
	for _, l := range m.links {
		if present[l.SourceID] && present[l.TargetID] {
			b.Links = append(b.Links, l)
		}
	}

	// statuses in board order: category (to do → in progress → done), then first appearance
	sts := make([]*statusInfo, 0, len(m.statuses))
	for _, st := range m.statuses {
		sts = append(sts, st)
	}
	sort.Slice(sts, func(i, j int) bool {
		if sts[i].cat != sts[j].cat {
			return sts[i].cat < sts[j].cat
		}
		return sts[i].order < sts[j].order
	})
	for i, st := range sts {
		st.Position = i
		b.Statuses = append(b.Statuses, st.Status)
	}

	// sprints: ordered by start date / name for stable output
	for _, sp := range m.sprints {
		b.Sprints = append(b.Sprints, *sp)
	}
	sort.SliceStable(b.Sprints, func(i, j int) bool {
		a, c := b.Sprints[i], b.Sprints[j]
		if a.StartDate != c.StartDate {
			return a.StartDate != "" && (c.StartDate == "" || a.StartDate < c.StartDate)
		}
		return a.Name < c.Name
	})

	// users
	noEmail := 0
	for _, u := range m.users {
		b.Users = append(b.Users, *u)
		if u.Email == "" {
			noEmail++
		}
	}
	sort.Slice(b.Users, func(i, j int) bool { return b.Users[i].Name < b.Users[j].Name })

	// warnings
	if noEmail > 0 {
		m.s.warnf("%d of %d Jira users have no visible e-mail address (Jira privacy / e-mail visibility settings) — they are matched by username only; use --user-map for the others", noEmail, len(m.users))
	}
	if len(m.unknownPriorities) > 0 {
		names := make([]string, 0, len(m.unknownPriorities))
		for n := range m.unknownPriorities {
			names = append(names, fmt.Sprintf("%q", n))
		}
		sort.Strings(names)
		m.s.warnf("unknown Jira priorities mapped to medium: %s", strings.Join(names, ", "))
	}
	if m.multiVersions > 0 {
		m.s.warnf("%d issues have several fix versions — only the first one is imported", m.multiVersions)
	}
	if m.otherParents > 0 {
		m.s.warnf("%d issues have a parent that is neither the epic type nor a sub-task parent — imported as \"relates\" links (Kanban has epics and one subtask level)", m.otherParents)
	}
	if m.nestedEpics > 0 {
		m.s.warnf("%d epics belong to another epic — epics cannot be nested, imported as \"relates\" links", m.nestedEpics)
	}
	if m.subtaskEpics > 0 {
		m.s.warnf("%d sub-tasks have an Epic Link of their own — sub-tasks follow their parent's epic, imported as \"relates\" links", m.subtaskEpics)
	}
	if m.epicOutside > 0 {
		m.s.warnf("%d issues have an Epic Link to an epic that is not part of the import — imported without epic", m.epicOutside)
	}
	if m.droppedParents > 0 {
		m.s.warnf("%d sub-tasks reference a parent outside the import (filter) — imported as normal issues", m.droppedParents)
	}
}

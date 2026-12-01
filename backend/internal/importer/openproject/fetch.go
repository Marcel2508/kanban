package openproject

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"kanban/internal/importer"
	"math"
	"net/url"
	"strings"
	"time"
)

// Fetch reads the configured project (work packages and their comments, attachments and relations)
// and maps it into a bundle.
func (s *Source) Fetch(ctx context.Context, logf func(format string, args ...any)) (*importer.Bundle, error) {
	cfg := s.cfg
	if err := cfg.validate(); err != nil {
		return nil, err
	}
	if logf == nil {
		logf = func(string, ...any) {}
	}
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	if cfg.Concurrency <= 0 {
		cfg.Concurrency = 4
	}
	c, err := newAPIClient(cfg)
	if err != nil {
		return nil, err
	}

	var proj apiProject
	if err := c.get(ctx, "/api/v3/projects/"+url.PathEscape(cfg.Project), nil, &proj); err != nil {
		var he *httpError
		if errors.As(err, &he) && he.Status == 404 {
			return nil, fmt.Errorf("project %q not found (404): use the identifier from the project URL, and make sure the API key's user is a member", cfg.Project)
		}
		return nil, err
	}
	key := suggestKey(proj.Identifier)
	logf("OpenProject project %q (%s) → suggested key %s", proj.Name, proj.Identifier, key)

	b := &importer.Bundle{
		Source:    "openproject",
		SourceURL: cfg.BaseURL,
		Project: importer.Project{
			ExternalID:  idStr(proj.ID),
			Key:         key,
			Name:        proj.Name,
			Description: cleanMarkdown(proj.Description.Raw, nil, key),
		},
	}
	warn := func(format string, args ...any) { b.Warnings = append(b.Warnings, fmt.Sprintf(format, args...)) }

	// statuses & priorities (global lists)
	statuses := map[int64]apiStatus{}
	if err := c.collect(ctx, "/api/v3/statuses", nil, func(raw json.RawMessage) error {
		var st apiStatus
		if err := json.Unmarshal(raw, &st); err != nil {
			return err
		}
		statuses[st.ID] = st
		return nil
	}); err != nil {
		return nil, fmt.Errorf("statuses: %w", err)
	}
	var prios []apiPriority
	if err := c.collect(ctx, "/api/v3/priorities", nil, func(raw json.RawMessage) error {
		var p apiPriority
		if err := json.Unmarshal(raw, &p); err != nil {
			return err
		}
		prios = append(prios, p)
		return nil
	}); err != nil {
		return nil, fmt.Errorf("priorities: %w", err)
	}
	prioMap := priorityMap(prios)

	// work packages
	filter := `[{"status":{"operator":"*","values":[]}}]`
	if !cfg.IncludeClosed {
		filter = `[{"status":{"operator":"o","values":[]}}]`
	}
	q := url.Values{"filters": {filter}, "sortBy": {`[["id","asc"]]`}}
	var wps []apiWorkPackage
	skippedSince := 0
	if err := c.collect(ctx, "/api/v3/projects/"+idStr(proj.ID)+"/work_packages", q, func(raw json.RawMessage) error {
		var wp apiWorkPackage
		if err := json.Unmarshal(raw, &wp); err != nil {
			return err
		}
		if !cfg.Since.IsZero() {
			if t, err := time.Parse(time.RFC3339, wp.UpdatedAt); err == nil && t.Before(cfg.Since) {
				skippedSince++
				return nil
			}
		}
		wps = append(wps, wp)
		if len(wps)%100 == 0 {
			logf("work packages: %d fetched", len(wps))
		}
		return nil
	}); err != nil {
		return nil, fmt.Errorf("work packages: %w", err)
	}
	logf("work packages: %d to import", len(wps))
	if skippedSince > 0 {
		warn("%d work packages not updated since %s were skipped", skippedSince, cfg.Since.Format("2006-01-02"))
	}
	imported := map[int64]*apiWorkPackage{}
	for i := range wps {
		imported[wps[i].ID] = &wps[i]
	}

	// versions (project + shared versions referenced by work packages)
	versions := map[int64]apiVersion{}
	var versionOrder []int64
	if err := c.collect(ctx, "/api/v3/projects/"+idStr(proj.ID)+"/versions", nil, func(raw json.RawMessage) error {
		var v apiVersion
		if err := json.Unmarshal(raw, &v); err != nil {
			return err
		}
		if _, dup := versions[v.ID]; !dup {
			versions[v.ID] = v
			versionOrder = append(versionOrder, v.ID)
		}
		return nil
	}); err != nil {
		var he *httpError
		if !(errors.As(err, &he) && (he.Status == 403 || he.Status == 404)) {
			return nil, fmt.Errorf("versions: %w", err)
		}
		warn("versions could not be read (%v); work packages are imported without version", err)
	}
	for _, wp := range wps {
		if _, vid, ok := hrefID(wp.Links.Version.Href); ok {
			if _, known := versions[vid]; !known {
				var v apiVersion
				if err := c.getHref(ctx, wp.Links.Version.Href, &v); err != nil {
					v = apiVersion{ID: vid, Name: wp.Links.Version.Title, Status: "open"}
				}
				versions[vid] = v
				versionOrder = append(versionOrder, vid)
			}
		}
	}

	// estimation unit
	anyPoints, anyHours := false, false
	for _, wp := range wps {
		if wp.StoryPoints != nil {
			anyPoints = true
		}
		if wp.EstimatedTime != nil && *wp.EstimatedTime != "" {
			anyHours = true
		}
	}
	switch {
	case anyPoints:
		b.Project.Estimation = "points"
	case anyHours:
		b.Project.Estimation = "hours"
	default:
		b.Project.Estimation = "points"
	}

	// versions → versions and/or sprints
	asSprint := map[int64]bool{}
	dated := func(v apiVersion) bool { return v.StartDate != "" && v.EndDate != "" }
	switch cfg.VersionsAs {
	case "sprints":
		for _, id := range versionOrder {
			asSprint[id] = true
		}
	case "auto":
		if anyPoints {
			n := 0
			for _, id := range versionOrder {
				if dated(versions[id]) {
					asSprint[id] = true
					n++
				}
			}
			if n > 0 {
				warn("%d versions with start and end date were imported as sprints (work packages use story points); use --versions-as versions to keep them as versions", n)
			}
		}
	}
	today := cfg.Now().Format("2006-01-02")
	sprintStates := computeSprintStates(versions, versionOrder, asSprint, today)
	for _, id := range versionOrder {
		v := versions[id]
		if asSprint[id] {
			sp := importer.Sprint{
				ExternalID: idStr(v.ID),
				Name:       v.Name,
				Goal:       strings.TrimSpace(cleanMarkdown(v.Description.Raw, nil, key)),
				State:      sprintStates[id],
				StartDate:  v.StartDate,
				EndDate:    v.EndDate,
			}
			if sp.State == "closed" && v.EndDate != "" {
				sp.ClosedAt = v.EndDate + "T23:59:59Z"
			}
			b.Sprints = append(b.Sprints, sp)
			continue
		}
		b.Versions = append(b.Versions, importer.Version{
			ExternalID:  idStr(v.ID),
			Name:        v.Name,
			Description: cleanMarkdown(v.Description.Raw, nil, key),
			ReleaseDate: v.EndDate,
			Released:    v.Status == "closed",
		})
	}
	if len(b.Sprints) > 0 {
		b.Project.UseSprints = true
	}

	// per-work-package details (comments, attachments, relations) with bounded concurrency
	extras, err := c.fetchDetails(ctx, wps, cfg.Concurrency, logf)
	if err != nil {
		return nil, err
	}

	// users: collect every referenced principal, fetch each user once
	users := map[int64]*importer.User{}
	var userOrder []int64
	unmappable := map[string]int{} // kind → count
	principal := func(l halLink) string {
		kind, id, ok := hrefID(l.Href)
		if !ok {
			return ""
		}
		if kind != "users" {
			unmappable[kind]++
			return ""
		}
		if _, known := users[id]; !known {
			users[id] = &importer.User{ExternalID: idStr(id), Name: l.Title, Active: true}
			userOrder = append(userOrder, id)
		}
		return idStr(id)
	}
	// register references first (cheap), fetch details afterwards
	for i := range wps {
		wp := &wps[i]
		principal(wp.Links.Author)
		principal(assigneeLink(wp))
		for _, a := range extras[i].activities {
			principal(a.Links.User)
		}
		for _, at := range extras[i].attachments {
			principal(at.Links.Author)
		}
	}
	unmappable = map[string]int{} // count again during mapping (per reference)
	logins, noEmail := c.fetchUsers(ctx, users, userOrder, cfg.Concurrency)
	for _, id := range userOrder {
		b.Users = append(b.Users, *users[id])
	}
	if noEmail > 0 {
		warn("%d users have no e-mail in the API response (an admin API key is needed to read e-mails); they are matched by username or left unassigned", noEmail)
	}

	// statuses actually used, in board order
	b.Statuses = boardStatuses(wps, statuses)

	// epics: the type named "Epic" is the epic type; its work packages carry the roadmap dates
	epicTypeName := ""
	for _, wp := range wps {
		if isEpicType(wp.Links.Type.Title) {
			epicTypeName = strings.TrimSpace(wp.Links.Type.Title)
			break
		}
	}
	if epicTypeName != "" {
		b.IssueTypes = append(b.IssueTypes, importer.IssueType{Name: epicTypeName, IsEpic: true})
	}
	isEpic := func(id int64) bool { wp := imported[id]; return wp != nil && isEpicType(wp.Links.Type.Title) }

	// hierarchy: OpenProject allows deep trees, Kanban has epics and one level of subtasks
	parentOf := map[int64]int64{}
	for _, wp := range wps {
		if _, pid, ok := hrefID(wp.Links.Parent.Href); ok {
			parentOf[wp.ID] = pid
		}
	}
	tree := flattenHierarchy(parentOf, imported, isEpic)
	if tree.deep > 0 {
		warn("%d work packages are nested deeper than one level below their epic; they were linked as 'relates to' their parent instead of becoming subtasks", tree.deep)
	}
	if tree.nestedEpics > 0 {
		warn("%d epics have a parent work package; epics cannot be subtasks, so they were linked as 'relates to' their parent", tree.nestedEpics)
	}
	if tree.missing > 0 {
		warn("%d work packages have a parent that is not part of this import; they were imported without parent", tree.missing)
	}

	// issues
	var mentionLogins = func(id int64) (string, bool) {
		l, ok := logins[id]
		return l, ok && l != ""
	}
	for i := range wps {
		wp := &wps[i]
		is := importer.Issue{
			ExternalID:  idStr(wp.ID),
			Key:         fmt.Sprintf("%s-%d", key, wp.ID),
			Number:      wp.ID,
			Title:       strings.TrimSpace(wp.Subject),
			Description: cleanMarkdown(wp.Description.Raw, mentionLogins, key),
			Type:        wp.Links.Type.Title,
			Priority:    "medium",
			ReporterID:  principal(wp.Links.Author),
			AssigneeID:  principal(assigneeLink(wp)),
			Rank:        i,
			CreatedAt:   wp.CreatedAt,
			UpdatedAt:   wp.UpdatedAt,
		}
		if _, sid, ok := hrefID(wp.Links.Status.Href); ok {
			is.StatusID = idStr(sid)
		}
		if _, pid, ok := hrefID(wp.Links.Priority.Href); ok {
			if p, ok := prioMap[pid]; ok {
				is.Priority = p
			}
		}
		if c := strings.TrimSpace(wp.Links.Category.Title); c != "" && wp.Links.Category.Href != "" {
			is.Labels = []string{c} // OpenProject categories become labels
		}
		if p, ok := tree.parent[wp.ID]; ok {
			is.ParentID = idStr(p)
		}
		if e, ok := tree.epic[wp.ID]; ok {
			is.EpicID = idStr(e)
		}
		if isEpic(wp.ID) {
			is.StartDate, is.TargetDate = wp.StartDate, wp.DueDate
		}
		if _, vid, ok := hrefID(wp.Links.Version.Href); ok {
			if asSprint[vid] {
				is.SprintID = idStr(vid)
			} else {
				is.VersionID = idStr(vid)
			}
		}
		switch b.Project.Estimation {
		case "points":
			if wp.StoryPoints != nil {
				v := *wp.StoryPoints
				is.Estimate = &v
			}
		case "hours":
			if wp.EstimatedTime != nil && *wp.EstimatedTime != "" {
				if h, err := parseISODurationHours(*wp.EstimatedTime); err == nil {
					h = math.Round(h*100) / 100
					is.Estimate = &h
				}
			}
		}
		for _, a := range extras[i].activities {
			author := principal(a.Links.User)
			is.Comments = append(is.Comments, importer.Comment{
				ExternalID: idStr(a.ID),
				AuthorID:   author,
				AuthorName: a.Links.User.Title,
				Body:       cleanMarkdown(a.Comment.Raw, mentionLogins, key),
				CreatedAt:  a.CreatedAt,
				UpdatedAt:  a.UpdatedAt,
			})
		}
		for _, at := range extras[i].attachments {
			at := at
			is.Attachments = append(is.Attachments, importer.Attachment{
				ExternalID: idStr(at.ID),
				Filename:   at.FileName,
				Mime:       at.ContentType,
				Size:       at.FileSize,
				AuthorID:   principal(at.Links.Author),
				CreatedAt:  at.CreatedAt,
				Fetch:      c.attachmentFetcher(at.Links.DownloadLocation.Href, at.ID),
			})
		}
		b.Issues = append(b.Issues, is)
	}
	for kind, n := range unmappable {
		label := kind
		switch kind {
		case "groups":
			label = "groups"
		case "placeholder_users":
			label = "placeholder users"
		}
		warn("%d references to %s (assignee/author) cannot be mapped to a person and were left empty", n, label)
	}

	// relations
	var rels []apiRelation
	for _, ex := range extras {
		rels = append(rels, ex.relations...)
	}
	links, outside := mapRelations(rels, imported)
	links = append(links, tree.links...)
	b.Links = dedupeLinks(links)
	if outside > 0 {
		warn("%d relations point to work packages outside this import and were skipped", outside)
	}
	return b, nil
}

package jira

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"kanban/internal/importer"
	"net/url"
	"strconv"
	"strings"
)

// API calls: instance detection, field discovery, statuses, versions, issues and comments.

// Fetch reads the configured project and maps it into a bundle.
func (s *Source) Fetch(ctx context.Context, logf func(format string, args ...any)) (*importer.Bundle, error) {
	s.logf = logf
	if s.logf == nil {
		s.logf = func(string, ...any) {}
	}
	if err := s.detect(ctx); err != nil {
		return nil, err
	}
	s.logf("Jira %s, REST API v%s, project %s", map[bool]string{true: "Cloud", false: "Server/Data Center"}[s.cloud], s.api, s.cfg.Project)

	b := &importer.Bundle{Source: "jira", SourceURL: s.http.Base().String()}

	var proj struct {
		ID          string `json:"id"`
		Key         string `json:"key"`
		Name        string `json:"name"`
		Description string `json:"description"`
	}
	if err := s.getJSON(ctx, s.v("/project/"+url.PathEscape(s.cfg.Project)), nil, &proj); err != nil {
		return nil, err
	}
	b.Project = importer.Project{ExternalID: proj.ID, Key: proj.Key, Name: proj.Name, Description: strings.TrimSpace(proj.Description)}

	if err := s.discoverFields(ctx); err != nil {
		return nil, err
	}
	statuses, err := s.fetchStatuses(ctx)
	if err != nil {
		return nil, err
	}
	versions, err := s.fetchVersions(ctx)
	if err != nil {
		return nil, err
	}
	b.Versions = versions
	issues, err := s.fetchIssues(ctx)
	if err != nil {
		return nil, err
	}
	s.logf("fetched %d issues", len(issues))

	m := newMapper(s, statuses, versions)
	for _, is := range issues {
		if err := m.addIssue(ctx, is); err != nil {
			return nil, err
		}
	}
	m.finish(b)

	b.Project.UseSprints = len(b.Sprints) > 0 || s.hasScrumBoard(ctx)
	b.Warnings = append(b.Warnings, s.warnings...)
	return b, nil
}

// v builds an API path for the detected version.
func (s *Source) v(path string) string { return "/rest/api/" + s.api + path }

func (s *Source) detect(ctx context.Context) error {
	var info struct {
		DeploymentType string `json:"deploymentType"`
		Version        string `json:"version"`
	}
	err := s.getJSON(ctx, "/rest/api/2/serverInfo", nil, &info)
	switch {
	case err == nil:
		s.cloud = strings.EqualFold(info.DeploymentType, "cloud")
	default:
		var he *httpError
		if errors.As(err, &he) && (he.Status == 401 || he.Status == 403) {
			return err
		}
		if errors.As(err, &he) && he.Status == 404 {
			return fmt.Errorf("jira: %s does not look like a Jira instance (no /rest/api/2/serverInfo) — check --url", s.http.Base())
		}
		// serverInfo unreachable for another reason: fall back to the host name.
		h := strings.ToLower(s.http.Base().Hostname())
		s.cloud = strings.HasSuffix(h, ".atlassian.net") || strings.HasSuffix(h, ".jira.com")
		if !s.cloud {
			return err
		}
	}
	switch s.cfg.API {
	case "3":
		if !s.cloud {
			return errors.New("jira: REST API v3 is only available on Jira Cloud — use --api 2")
		}
		s.api = "3"
	case "2":
		s.api = "2"
	default:
		s.api = map[bool]string{true: "3", false: "2"}[s.cloud]
	}
	return nil
}

func (s *Source) discoverFields(ctx context.Context) error {
	var fields []struct {
		ID     string `json:"id"`
		Name   string `json:"name"`
		Custom bool   `json:"custom"`
		Schema struct {
			Type   string `json:"type"`
			Custom string `json:"custom"`
		} `json:"schema"`
	}
	if err := s.getJSON(ctx, s.v("/field"), nil, &fields); err != nil {
		return err
	}
	for _, f := range fields {
		name := strings.ToLower(strings.TrimSpace(f.Name))
		switch {
		case f.Schema.Custom == "com.pyxis.greenhopper.jira:gh-sprint" || (s.f.Sprint == "" && name == "sprint" && f.Custom):
			if s.f.Sprint == "" || f.Schema.Custom == "com.pyxis.greenhopper.jira:gh-sprint" {
				s.f.Sprint = f.ID
			}
		case f.Schema.Custom == "com.pyxis.greenhopper.jira:gh-lexo-rank" || (s.f.Rank == "" && name == "rank" && f.Custom):
			s.f.Rank = f.ID
		case f.Schema.Custom == "com.pyxis.greenhopper.jira:gh-epic-link":
			s.f.EpicLink = f.ID
		case f.Schema.Custom == "com.atlassian.jpo:jpo-custom-field-baseline-start":
			s.f.TargetStart = f.ID
		case f.Schema.Custom == "com.atlassian.jpo:jpo-custom-field-baseline-end":
			s.f.TargetEnd = f.ID
		case f.Custom && f.Schema.Type == "date" && startDateNames[name] && s.f.StartDate == "":
			s.f.StartDate = f.ID
		case storyPointNames[name]:
			s.f.StoryPoints = append(s.f.StoryPoints, f.ID)
		}
	}
	return nil
}

// startDateNames are the (lower-case) names of Jira's start date field (Cloud: "Start date").
var startDateNames = map[string]bool{"start date": true, "startdatum": true, "start": true, "beginn": true}

// storyPointNames are the (lower-case) names of story point fields, also in German instances.
var storyPointNames = map[string]bool{
	"story points": true, "story point estimate": true, "story-points": true, "storypoints": true,
	"story punkte": true, "story-punkte": true, "storypunkte": true, "story point-schätzung": true,
}

type statusInfo struct {
	importer.Status
	cat   int
	order int
}

func categoryRank(key string) int {
	switch key {
	case "new":
		return 0
	case "done":
		return 2
	}
	return 1 // indeterminate / unknown
}

func (s *Source) fetchStatuses(ctx context.Context) (map[string]*statusInfo, error) {
	var types []struct {
		Name     string      `json:"name"`
		Statuses []apiStatus `json:"statuses"`
	}
	if err := s.getJSON(ctx, s.v("/project/"+url.PathEscape(s.cfg.Project)+"/statuses"), nil, &types); err != nil {
		return nil, err
	}
	out := map[string]*statusInfo{}
	n := 0
	for _, t := range types {
		for _, st := range t.Statuses {
			if _, ok := out[st.ID]; ok {
				continue
			}
			out[st.ID] = &statusInfo{
				Status: importer.Status{ExternalID: st.ID, Name: st.Name, IsDone: st.StatusCategory.Key == "done"},
				cat:    categoryRank(st.StatusCategory.Key),
				order:  n,
			}
			n++
		}
	}
	return out, nil
}

func (s *Source) fetchVersions(ctx context.Context) ([]importer.Version, error) {
	var vs []struct {
		ID          string `json:"id"`
		Name        string `json:"name"`
		Description string `json:"description"`
		ReleaseDate string `json:"releaseDate"`
		Released    bool   `json:"released"`
	}
	if err := s.getJSON(ctx, s.v("/project/"+url.PathEscape(s.cfg.Project)+"/versions"), nil, &vs); err != nil {
		return nil, err
	}
	out := make([]importer.Version, 0, len(vs))
	for _, v := range vs {
		out = append(out, importer.Version{ExternalID: v.ID, Name: v.Name, Description: v.Description, ReleaseDate: normalizeDate(v.ReleaseDate), Released: v.Released})
	}
	return out, nil
}

func (s *Source) jql() string {
	q := fmt.Sprintf(`project = "%s"`, s.cfg.Project)
	if s.cfg.Since != "" {
		q += fmt.Sprintf(` AND updated >= "%s"`, s.cfg.Since)
	}
	if extra := strings.TrimSpace(s.cfg.JQL); extra != "" {
		q += " AND (" + extra + ")"
	}
	return q + " ORDER BY created ASC"
}

func (s *Source) fieldList() string {
	f := []string{"summary", "description", "status", "priority", "issuetype", "assignee", "reporter", "parent",
		"created", "updated", "duedate", "labels", "components", "fixVersions", "timeoriginalestimate", "issuelinks", "attachment", "comment"}
	return strings.Join(append(f, s.f.list()...), ",")
}

func (s *Source) fetchIssues(ctx context.Context) ([]apiIssue, error) {
	var all []apiIssue
	progress := func() { s.logf("… %d issues fetched", len(all)) }
	q := url.Values{"jql": {s.jql()}, "fields": {s.fieldList()}, "maxResults": {strconv.Itoa(pageSize)}}
	if s.cloud {
		// Cloud: /search/jql with nextPageToken (the classic /search endpoint is deprecated there).
		token := ""
		for page := 0; page < 100000; page++ {
			if token != "" {
				q.Set("nextPageToken", token)
			}
			var res struct {
				Issues        []apiIssue `json:"issues"`
				NextPageToken string     `json:"nextPageToken"`
				IsLast        *bool      `json:"isLast"`
			}
			if err := s.getJSON(ctx, s.v("/search/jql"), q, &res); err != nil {
				return nil, err
			}
			all = append(all, res.Issues...)
			if len(res.Issues) > 0 {
				progress()
			}
			if res.NextPageToken == "" || (res.IsLast != nil && *res.IsLast) || len(res.Issues) == 0 {
				return all, nil
			}
			token = res.NextPageToken
		}
		return all, nil
	}
	// Server / Data Center: classic startAt pagination.
	for startAt := 0; ; {
		q.Set("startAt", strconv.Itoa(startAt))
		var res struct {
			StartAt int        `json:"startAt"`
			Total   int        `json:"total"`
			Issues  []apiIssue `json:"issues"`
		}
		if err := s.getJSON(ctx, s.v("/search"), q, &res); err != nil {
			return nil, err
		}
		all = append(all, res.Issues...)
		if len(res.Issues) > 0 {
			progress()
		}
		startAt += len(res.Issues)
		if len(res.Issues) == 0 || startAt >= res.Total {
			return all, nil
		}
	}
}

func (s *Source) fetchAllComments(ctx context.Context, key string, first *apiCommentPage) ([]apiComment, error) {
	if first == nil {
		return nil, nil
	}
	out := append([]apiComment{}, first.Comments...)
	if first.Total <= len(out) {
		return out, nil
	}
	seen := map[string]bool{}
	for _, c := range out {
		seen[c.ID] = true
	}
	// The embedded list holds the first page; fetch the rest from the comment endpoint.
	for startAt := len(out); startAt < first.Total; {
		var page apiCommentPage
		q := url.Values{"startAt": {strconv.Itoa(startAt)}, "maxResults": {strconv.Itoa(pageSize)}}
		if err := s.getJSON(ctx, s.v("/issue/"+url.PathEscape(key)+"/comment"), q, &page); err != nil {
			return nil, err
		}
		if len(page.Comments) == 0 {
			break
		}
		for _, c := range page.Comments {
			if !seen[c.ID] {
				seen[c.ID] = true
				out = append(out, c)
			}
		}
		startAt += len(page.Comments)
		if page.Total > first.Total {
			first.Total = page.Total
		}
	}
	return out, nil
}

func (s *Source) hasScrumBoard(ctx context.Context) bool {
	var res struct {
		Values []json.RawMessage `json:"values"`
	}
	q := url.Values{"projectKeyOrId": {s.cfg.Project}, "type": {"scrum"}, "maxResults": {"1"}}
	if err := s.getJSON(ctx, "/rest/agile/1.0/board", q, &res); err != nil {
		return false // Agile API missing or not permitted: no sprints
	}
	return len(res.Values) > 0
}

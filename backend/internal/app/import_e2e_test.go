package app

// End-to-end import tests: emulated source API → adapter → writer → database,
// verified through the public REST API, plus an idempotent second run.

import (
	"context"
	"encoding/base64"
	"kanban/internal/domain"
	"kanban/internal/importer"
	"kanban/internal/importer/jira"
	"kanban/internal/importer/jira/jiratest"
	"kanban/internal/importer/openproject"
	"kanban/internal/importer/openproject/optest"
	"kanban/internal/importer/writer"
	"testing"
	"time"
)

func countAttachments(f *fixture, issues []domain.IssueSummary) int {
	n := 0
	for _, is := range issues {
		n += is.AttachmentCount
	}
	return n
}

func checkImported(t *testing.T, f *fixture, b *importer.Bundle, key string, rep *writer.Report) []domain.IssueSummary {
	t.Helper()
	if rep.ProjectKey != key {
		t.Fatalf("project key = %q, want %q", rep.ProjectKey, key)
	}
	var issues []domain.IssueSummary
	f.admin.must("GET", "/api/projects/"+key+"/issues?include_closed=1", nil, 200, &issues)
	if len(issues) != len(b.Issues) {
		t.Fatalf("imported %d issues, bundle has %d (report %+v)", len(issues), len(b.Issues), rep.Counts["issues"])
	}
	// Every source issue is reachable under its original number (fresh project → numbers are free).
	byNum := map[int64]domain.IssueSummary{}
	for _, is := range issues {
		byNum[is.Number] = is
	}
	comments := 0
	for _, src := range b.Issues {
		if _, ok := byNum[src.Number]; !ok {
			t.Errorf("source issue %s (number %d) not found", src.Key, src.Number)
		}
		comments += len(src.Comments)
	}
	got := 0
	for _, is := range issues {
		got += is.CommentCount
	}
	if got != comments {
		t.Errorf("comments: got %d, bundle has %d", got, comments)
	}
	return issues
}

func TestImportJiraEndToEnd(t *testing.T) {
	f := newFixture(t)
	auth := "Basic " + base64.StdEncoding.EncodeToString([]byte("anna@example.com:cloud-token"))
	fj := jiratest.NewFake(t, "cloud", auth)
	b := fetchJira(t, fj)

	rep, err := f.app.imports.Apply(context.Background(), b, writer.Options{As: "admin", CreateUsers: true}, nil)
	if err != nil {
		t.Fatal(err)
	}
	issues := checkImported(t, f, b, "ABC", rep)

	wantAtt := 0
	for _, is := range b.Issues {
		wantAtt += len(is.Attachments)
	}
	if got := countAttachments(f, issues); got != wantAtt {
		t.Errorf("attachments: got %d, bundle has %d (warnings %v)", got, wantAtt, rep.Warnings)
	}
	if len(b.Links) > 0 && rep.Counts["links"].Created == 0 {
		t.Errorf("no links created, bundle has %d", len(b.Links))
	}

	// Second run with fresh source data: updates only, no duplicates.
	b2 := fetchJira(t, fj)
	rep2, err := f.app.imports.Apply(context.Background(), b2, writer.Options{As: "admin", CreateUsers: true}, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, kind := range []string{"issues", "comments", "attachments", "links"} {
		if c := rep2.Counts[kind]; c != nil && c.Created != 0 {
			t.Errorf("re-run created %d %s", c.Created, kind)
		}
	}
	var again []domain.IssueSummary
	f.admin.must("GET", "/api/projects/ABC/issues?include_closed=1", nil, 200, &again)
	if len(again) != len(issues) {
		t.Errorf("re-run changed issue count %d → %d", len(issues), len(again))
	}
}

func TestImportOpenProjectEndToEnd(t *testing.T) {
	f := newFixture(t)
	op := optest.NewFake(t)
	b, err := opSource(op).Fetch(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	rep, err := f.app.imports.Apply(context.Background(), b, writer.Options{As: "admin", CreateUsers: true, Key: "OPX"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	checkImported(t, f, b, "OPX", rep)

	// Dry run against the existing project must not change anything.
	b2, err := opSource(op).Fetch(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	var before []domain.IssueSummary
	f.admin.must("GET", "/api/projects/OPX/issues?include_closed=1", nil, 200, &before)
	if _, err := f.app.imports.Apply(context.Background(), b2, writer.Options{As: "admin", Into: "OPX", DryRun: true}, nil); err != nil {
		t.Fatal(err)
	}
	var after []domain.IssueSummary
	f.admin.must("GET", "/api/projects/OPX/issues?include_closed=1", nil, 200, &after)
	if len(before) != len(after) {
		t.Errorf("dry run changed issue count %d → %d", len(before), len(after))
	}
}

func fetchJira(t *testing.T, fj *jiratest.Fake) *importer.Bundle {
	t.Helper()
	src, err := jira.NewSource(jira.Config{BaseURL: fj.Srv.URL + "/", Email: "anna@example.com", Token: "cloud-token", Project: "ABC"})
	if err != nil {
		t.Fatal(err)
	}
	b, err := src.Fetch(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func opSource(f *optest.Fake) *openproject.Source {
	return openproject.NewSource(openproject.Config{
		BaseURL: f.API.URL, Token: optest.Token, Project: "website-relaunch",
		VersionsAs: "auto", IncludeClosed: true, Now: optest.Now, RetryBase: time.Millisecond,
	})
}

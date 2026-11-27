// Package jira imports one Jira project into an importer.Bundle. It supports Jira Cloud
// (REST v3 with ADF descriptions, or v2) and Jira Server / Data Center (REST v2 with wiki markup).
// It only reads from Jira and never touches the database.
//
//	kanban import jira --url https://example.atlassian.net --email me@example.com --project ABC   (token via JIRA_TOKEN)
//	kanban import jira --url https://jira.example.com --project ABC                              (PAT via JIRA_TOKEN)
//
// Files: jira.go (configuration and flags), client.go (HTTP access), api.go (wire types),
// fetch.go (API calls), mapper.go (mapping into the bundle), convert.go (small conversions)
// and text.go (ADF and wiki markup → Markdown).
package jira

import (
	"context"
	"encoding/base64"
	"errors"
	"flag"
	"fmt"
	"kanban/internal/importer"
	"kanban/internal/importer/sourcehttp"
	"net/url"
	"os"
	"regexp"
	"strings"
	"time"
)

func init() {
	importer.Register(importer.SourceFactory{
		Name:  "jira",
		Usage: "Jira Cloud or Server/Data Center via the REST API (one project per run)",
		Flags: registerFlags,
	})
}

// Config describes one Jira import.
type Config struct {
	BaseURL string // https://example.atlassian.net or https://jira.example.com[/context]
	Email   string // Cloud: account e-mail (Basic auth with API token); empty → token is a PAT (Bearer)
	Token   string
	Project string // project key, e.g. ABC
	JQL     string // optional extra filter, ANDed with the project
	Since   string // optional YYYY-MM-DD: only issues updated since
	API     string // auto | 2 | 3
}

// registerFlags defines the source flags and returns the constructor called after parsing.
func registerFlags(fs *flag.FlagSet) func() (importer.Source, error) {
	var c Config
	var tokenFile string
	fs.StringVar(&c.BaseURL, "url", "", "Jira URL, e.g. https://example.atlassian.net or https://jira.example.com")
	fs.StringVar(&c.Email, "email", "", "Jira Cloud: account e-mail for the API token (omit for Server/Data Center with a PAT)")
	fs.StringVar(&c.Token, "token", "", "API token (Cloud) or personal access token (Server/DC) — prefer JIRA_TOKEN or --token-file")
	fs.StringVar(&tokenFile, "token-file", "", "read the token from this file")
	fs.StringVar(&c.Project, "project", "", "Jira project key, e.g. ABC (required)")
	fs.StringVar(&c.JQL, "jql", "", "optional extra JQL filter (ANDed with the project)")
	fs.StringVar(&c.Since, "since", "", "optional: only issues updated since YYYY-MM-DD")
	fs.StringVar(&c.API, "api", "auto", "REST API version: auto | 2 | 3 (3 is Jira Cloud only)")
	return func() (importer.Source, error) {
		if c.Token == "" && tokenFile != "" {
			b, err := os.ReadFile(tokenFile)
			if err != nil {
				return nil, fmt.Errorf("--token-file: %w", err)
			}
			c.Token = strings.TrimSpace(string(b))
		}
		if c.Token == "" {
			c.Token = strings.TrimSpace(os.Getenv("JIRA_TOKEN"))
		}
		return NewSource(c)
	}
}

var (
	projectKeyRe = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_]{0,254}$`)
	dateRe       = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`)
)

const (
	pageSize       = 100
	requestTimeout = 90 * time.Second // per API request
	downloadTimout = 15 * time.Minute // per attachment download
	maxAttempts    = 6                // first try + 5 retries
)

// Source fetches one Jira project. Create it with NewSource.
type Source struct {
	cfg  Config
	http *sourcehttp.Client
	// sleep waits between retries; tests replace it to avoid real delays.
	sleep func(ctx context.Context, d time.Duration) error

	// resolved during Fetch
	api   string // "2" | "3"
	cloud bool
	logf  func(format string, args ...any)
	f     fieldIDs

	warnings []string
}

// NewSource validates the configuration and prepares the HTTP client.
func NewSource(c Config) (*Source, error) {
	c.BaseURL = strings.TrimSpace(c.BaseURL)
	c.Project = strings.ToUpper(strings.TrimSpace(c.Project))
	c.API = strings.TrimSpace(c.API)
	if c.API == "" {
		c.API = "auto"
	}
	switch {
	case c.BaseURL == "":
		return nil, errors.New("jira: --url is required")
	case c.Project == "":
		return nil, errors.New("jira: --project is required (Jira project key, e.g. ABC)")
	case !projectKeyRe.MatchString(c.Project):
		return nil, fmt.Errorf("jira: invalid project key %q", c.Project)
	case c.Token == "":
		return nil, errors.New("jira: no token: set JIRA_TOKEN, --token-file or --token")
	case c.Since != "" && !dateRe.MatchString(c.Since):
		return nil, errors.New("jira: --since must be YYYY-MM-DD")
	case c.API != "auto" && c.API != "2" && c.API != "3":
		return nil, errors.New("jira: --api must be auto, 2 or 3")
	}
	u, err := url.Parse(strings.TrimRight(c.BaseURL, "/"))
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" || u.User != nil {
		return nil, fmt.Errorf("jira: invalid --url %q (expected https://host[/path])", c.BaseURL)
	}

	s := &Source{cfg: c, sleep: sourcehttp.SleepContext, logf: func(string, ...any) {}}
	auth := "Bearer " + c.Token
	if c.Email != "" {
		auth = "Basic " + base64.StdEncoding.EncodeToString([]byte(c.Email+":"+c.Token))
	}
	s.http, err = sourcehttp.New(sourcehttp.Options{
		BaseURL:          u,
		Auth:             auth,
		Accept:           "application/json",
		UserAgent:        "kanban-import/1.0",
		ForeignRedirects: allowMediaRedirect,
		MaxAttempts:      maxAttempts,
		Sleep:            func(ctx context.Context, d time.Duration) error { return s.sleep(ctx, d) },
		Logf:             func(f string, a ...any) { s.logf("Jira: "+f, a...) },
	})
	if err != nil {
		return nil, fmt.Errorf("jira: %w", err)
	}
	return s, nil
}

func (s *Source) warnf(format string, args ...any) {
	s.warnings = append(s.warnings, fmt.Sprintf(format, args...))
}

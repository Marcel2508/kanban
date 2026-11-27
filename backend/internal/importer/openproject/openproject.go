// Package openproject imports one OpenProject project (API v3, HAL+JSON) into an importer.Bundle.
// It only fetches and maps; writing happens in the shared import writer.
//
//	kanban import openproject --url https://openproject.example.com --project website-relaunch   (API key via OPENPROJECT_TOKEN)
//
// Files: openproject.go (configuration and flags), client.go (HTTP access and pagination),
// hal.go (wire types), fetch.go (API calls and assembly), mapping.go (mapping helpers)
// and text.go (durations and Markdown cleanup).
package openproject

import (
	"errors"
	"flag"
	"fmt"
	"kanban/internal/importer"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

func init() {
	importer.Register(importer.SourceFactory{
		Name:  "openproject",
		Usage: "import one OpenProject project via API v3 (work packages, comments, attachments, relations, versions/sprints)",
		Flags: registerFlags,
	})
}

// Config describes one OpenProject import.
type Config struct {
	BaseURL       string
	Token         string
	Project       string // identifier or numeric id
	VersionsAs    string // auto | versions | sprints
	IncludeClosed bool
	Since         time.Time // zero = everything

	HTTPClient     *http.Client     // API requests (tests inject)
	DownloadClient *http.Client     // attachment downloads
	Now            func() time.Time // sprint state (tests inject)
	Concurrency    int
	RetryBase      time.Duration
}

// registerFlags defines the source flags and returns the constructor called after parsing.
func registerFlags(fs *flag.FlagSet) func() (importer.Source, error) {
	base := fs.String("url", "", "OpenProject base URL, e.g. https://openproject.example.com")
	token := fs.String("token", "", "API key (prefer --token-file or env OPENPROJECT_TOKEN: flags are visible in the process list)")
	tokenFile := fs.String("token-file", "", "file containing the API key")
	project := fs.String("project", "", "project identifier or numeric id (required)")
	versionsAs := fs.String("versions-as", "auto", "map OpenProject versions to: auto | versions | sprints")
	includeClosed := fs.Bool("include-closed", true, "also import work packages in closed statuses")
	since := fs.String("since", "", "only work packages updated on or after this date (YYYY-MM-DD)")
	return func() (importer.Source, error) {
		cfg := Config{
			BaseURL:       strings.TrimRight(strings.TrimSpace(*base), "/"),
			Project:       strings.TrimSpace(*project),
			VersionsAs:    strings.ToLower(strings.TrimSpace(*versionsAs)),
			IncludeClosed: *includeClosed,
		}
		switch {
		case *token != "":
			cfg.Token = *token
		case *tokenFile != "":
			b, err := os.ReadFile(*tokenFile)
			if err != nil {
				return nil, fmt.Errorf("--token-file: %w", err)
			}
			cfg.Token = strings.TrimSpace(string(b))
		default:
			cfg.Token = strings.TrimSpace(os.Getenv("OPENPROJECT_TOKEN"))
		}
		if *since != "" {
			t, err := time.Parse("2006-01-02", strings.TrimSpace(*since))
			if err != nil {
				return nil, errors.New("--since must be YYYY-MM-DD")
			}
			cfg.Since = t
		}
		if err := cfg.validate(); err != nil {
			return nil, err
		}
		return &Source{cfg: cfg}, nil
	}
}

// validate checks the configuration and fills defaults.
func (c *Config) validate() error {
	u, err := url.Parse(c.BaseURL)
	if c.BaseURL == "" || err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return errors.New("--url must be the http(s) base URL of your OpenProject instance")
	}
	if c.Token == "" {
		return errors.New("API key missing: set OPENPROJECT_TOKEN, --token-file or --token (OpenProject → My account → Access tokens → API)")
	}
	if c.Project == "" {
		return errors.New("--project is required (project identifier from the URL, e.g. 'website-relaunch')")
	}
	switch c.VersionsAs {
	case "", "auto":
		c.VersionsAs = "auto"
	case "versions", "sprints":
	default:
		return errors.New("--versions-as must be auto, versions or sprints")
	}
	return nil
}

// Source fetches one OpenProject project. Create it with NewSource or via the CLI flags.
type Source struct{ cfg Config }

// NewSource returns a source for an already validated configuration.
func NewSource(cfg Config) *Source { return &Source{cfg: cfg} }

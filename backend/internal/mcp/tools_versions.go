package mcp

// Tools for versions (release targets).

import (
	"errors"
	"fmt"
	"kanban/internal/domain"
	"net/url"
	"strings"
)

var toolCreateVersion = tool{
	Name: "create_version", Title: "Create version",
	Description: "Creates a version (release target) in a project, e.g. \"1.4.0\". Issues can then be assigned to it via the version field. " +
		"A version with a release date appears as a release on the roadmap; an epic without a target date of its own is placed at its version's release date.",
	Schema: obj([]string{"project_key", "name"}, map[string]any{
		"project_key":  p("string", "Project key"),
		"name":         p("string", "Version name, e.g. 1.4.0"),
		"description":  p("string", "Optional description / release notes"),
		"release_date": p("string", "Planned release date YYYY-MM-DD"),
	}),
	Run: func(c *session, a args) (any, error) {
		key, err := a.req("project_key")
		if err != nil {
			return nil, err
		}
		name, err := a.req("name")
		if err != nil {
			return nil, err
		}
		body := map[string]any{"name": name}
		for _, f := range []string{"description", "release_date"} {
			if s, ok := a.str(f); ok {
				body[f] = s
			}
		}
		var v domain.Version
		if err := c.api("POST", "/projects/"+url.PathEscape(strings.ToUpper(key))+"/versions", body, &v); err != nil {
			return nil, err
		}
		return map[string]any{"created": v}, nil
	},
}

var toolUpdateVersion = tool{
	Name: "update_version", Title: "Update / release version",
	Description: "Renames a version, changes its release date or description, or marks it as released (released: true). The release date is the version's release on the roadmap.",
	Schema: obj([]string{"project_key", "version"}, map[string]any{
		"project_key":  p("string", "Project key"),
		"version":      p("string", "Current version name"),
		"name":         p("string", "New name"),
		"description":  p("string", "New description"),
		"release_date": pNullable("YYYY-MM-DD or null"),
		"released":     p("boolean", "Mark as released / unreleased"),
	}),
	Run: func(c *session, a args) (any, error) {
		key, err := a.req("project_key")
		if err != nil {
			return nil, err
		}
		ref, err := a.req("version")
		if err != nil {
			return nil, err
		}
		b, err := c.bundle(key)
		if err != nil {
			return nil, err
		}
		v, err := b.version(ref)
		if err != nil {
			return nil, err
		}
		body := map[string]any{}
		for _, f := range []string{"name", "description"} {
			if s, ok := a.str(f); ok {
				body[f] = s
			}
		}
		if a.present("release_date") {
			if a.isNull("release_date") {
				body["release_date"] = nil
			} else {
				s, _ := a.str("release_date")
				body["release_date"] = s
			}
		}
		if r, ok := a["released"].(bool); ok {
			body["released"] = r
		}
		if len(body) == 0 {
			return nil, errors.New("nothing to update")
		}
		var out domain.Version
		if err := c.api("PATCH", fmt.Sprintf("/versions/%d", v.ID), body, &out); err != nil {
			return nil, err
		}
		return map[string]any{"updated": out}, nil
	},
}

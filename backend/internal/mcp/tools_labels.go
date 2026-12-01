package mcp

// Tools for a project's labels and issue types (create, rename/recolour, delete).

import (
	"errors"
	"fmt"
	"net/url"
	"strings"

	"kanban/internal/domain"
)

var (
	colorSchema = map[string]any{"type": "string", "enum": domain.LabelColors, "description": "Colour"}
	iconSchema  = map[string]any{"type": "string", "enum": domain.TypeIcons, "description": "Icon"}
)

func projectPath(key, suffix string) string {
	return "/projects/" + url.PathEscape(strings.ToUpper(key)) + suffix
}

// labelOf resolves a label of the project by name (or id).
func (c *session) labelOf(a args) (*domain.Label, error) {
	key, err := a.req("project_key")
	if err != nil {
		return nil, err
	}
	ref, err := a.req("label")
	if err != nil {
		return nil, err
	}
	b, err := c.bundle(key)
	if err != nil {
		return nil, err
	}
	l := b.label(ref)
	if l == nil {
		names := make([]string, len(b.Labels))
		for i, x := range b.Labels {
			names[i] = x.Name
		}
		return nil, fmt.Errorf("unknown label %q; existing: %s", ref, strings.Join(names, ", "))
	}
	return l, nil
}

// typeOf resolves an issue type of the project by name (or id).
func (c *session) typeOf(a args) (*domain.IssueType, error) {
	key, err := a.req("project_key")
	if err != nil {
		return nil, err
	}
	ref, err := a.req("type")
	if err != nil {
		return nil, err
	}
	b, err := c.bundle(key)
	if err != nil {
		return nil, err
	}
	return b.issueType(ref)
}

// strFields copies the given string arguments into a request body.
func strFields(a args, body map[string]any, fields ...string) {
	for _, f := range fields {
		if s, ok := a.str(f); ok {
			body[f] = s
		}
	}
}

// boolFields copies the given boolean arguments into the request body.
func boolFields(a args, body map[string]any, fields ...string) {
	for _, f := range fields {
		if v, ok := a[f].(bool); ok {
			body[f] = v
		}
	}
}

var toolCreateLabel = tool{
	Name: "create_label", Title: "Create label",
	Description: "Creates a label in a project (members). Labels are also created automatically when create_issue / update_issue name an unknown one.",
	Schema: obj([]string{"project_key", "name"}, map[string]any{
		"project_key": p("string", "Project key"),
		"name":        p("string", "Label name (max 40 characters, unique per project)"),
		"color":       colorSchema,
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
		strFields(a, body, "color")
		var l domain.Label
		if err := c.api("POST", projectPath(key, "/labels"), body, &l); err != nil {
			return nil, err
		}
		return map[string]any{"created": labelView(l)}, nil
	},
}

var toolUpdateLabel = tool{
	Name: "update_label", Title: "Rename / recolour label",
	Description: "Renames a label or changes its colour (members). Issues keep the label.",
	Schema: obj([]string{"project_key", "label"}, map[string]any{
		"project_key": p("string", "Project key"),
		"label":       p("string", "Current label name"),
		"name":        p("string", "New name"),
		"color":       colorSchema,
	}),
	Run: func(c *session, a args) (any, error) {
		l, err := c.labelOf(a)
		if err != nil {
			return nil, err
		}
		body := map[string]any{}
		strFields(a, body, "name", "color")
		if len(body) == 0 {
			return nil, errors.New("nothing to update")
		}
		var out domain.Label
		if err := c.api("PATCH", fmt.Sprintf("/labels/%d", l.ID), body, &out); err != nil {
			return nil, err
		}
		return map[string]any{"updated": labelView(out)}, nil
	},
}

var toolDeleteLabel = tool{
	Name: "delete_label", Title: "Delete label", Destructive: true,
	Description: "Deletes a label; it is removed from every issue (project owners only). Cannot be undone.",
	Schema: obj([]string{"project_key", "label"}, map[string]any{
		"project_key": p("string", "Project key"),
		"label":       p("string", "Label name"),
	}),
	Run: func(c *session, a args) (any, error) {
		l, err := c.labelOf(a)
		if err != nil {
			return nil, err
		}
		if err := c.api("DELETE", fmt.Sprintf("/labels/%d", l.ID), nil, nil); err != nil {
			return nil, err
		}
		return map[string]any{"deleted": l.Name}, nil
	},
}

var toolCreateIssueType = tool{
	Name: "create_issue_type", Title: "Create issue type",
	Description: "Adds an issue type (e.g. Epic, Feature) to a project (project owners only). Icon and colour are guessed from the name when omitted.",
	Schema: obj([]string{"project_key", "name"}, map[string]any{
		"project_key": p("string", "Project key"),
		"name":        p("string", "Type name (max 30 characters, unique per project)"),
		"icon":        iconSchema,
		"color":       colorSchema,
		"is_default":  p("boolean", "Make it the default type for new issues"),
		"is_epic":     p("boolean", "Make it the project's epic type (only one per project; never the default type)"),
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
		strFields(a, body, "icon", "color")
		boolFields(a, body, "is_default", "is_epic")
		var t domain.IssueType
		if err := c.api("POST", projectPath(key, "/issue-types"), body, &t); err != nil {
			return nil, err
		}
		return map[string]any{"created": typeView(t)}, nil
	},
}

var toolUpdateIssueType = tool{
	Name: "update_issue_type", Title: "Update issue type",
	Description: "Renames an issue type, changes its icon, colour or position, or makes it the default for new issues or the project's epic type (project owners only).",
	Schema: obj([]string{"project_key", "type"}, map[string]any{
		"project_key": p("string", "Project key"),
		"type":        p("string", "Current type name"),
		"name":        p("string", "New name"),
		"icon":        iconSchema,
		"color":       colorSchema,
		"position":    p("integer", "Order in pickers (ascending)"),
		"is_default":  map[string]any{"type": "boolean", "enum": []bool{true}, "description": "true: make it the default type (to change the default, set it on another type)"},
		"is_epic":     p("boolean", "true: make it the project's epic type (replaces the previous one, whose issues stop being epics); false: its issues stop being epics"),
		"adopt_links": p("boolean", `With an epic type: turn "relates" links between its epics and top-level issues without epic into epic membership (e.g. after an import)`),
	}),
	Run: func(c *session, a args) (any, error) {
		t, err := c.typeOf(a)
		if err != nil {
			return nil, err
		}
		body := map[string]any{}
		strFields(a, body, "name", "icon", "color")
		if a.present("position") {
			body["position"] = a.int("position", t.Position)
		}
		boolFields(a, body, "is_default", "is_epic", "adopt_links")
		if len(body) == 0 {
			return nil, errors.New("nothing to update")
		}
		var out domain.IssueType
		if err := c.api("PATCH", fmt.Sprintf("/issue-types/%d", t.ID), body, &out); err != nil {
			return nil, err
		}
		return map[string]any{"updated": typeView(out)}, nil
	},
}

var toolDeleteIssueType = tool{
	Name: "delete_issue_type", Title: "Delete issue type", Destructive: true,
	Description: "Deletes an issue type (project owners only); its issues are left without a type. Deleting the default type makes another type the default. Cannot be undone.",
	Schema: obj([]string{"project_key", "type"}, map[string]any{
		"project_key": p("string", "Project key"),
		"type":        p("string", "Type name"),
	}),
	Run: func(c *session, a args) (any, error) {
		t, err := c.typeOf(a)
		if err != nil {
			return nil, err
		}
		if err := c.api("DELETE", fmt.Sprintf("/issue-types/%d", t.ID), nil, nil); err != nil {
			return nil, err
		}
		return map[string]any{"deleted": t.Name}, nil
	},
}

func labelView(l domain.Label) map[string]any {
	return map[string]any{"name": l.Name, "color": l.Color}
}

func typeView(t domain.IssueType) map[string]any {
	return map[string]any{"name": t.Name, "icon": t.Icon, "color": t.Color, "is_default": t.IsDefault, "is_epic": t.IsEpic}
}

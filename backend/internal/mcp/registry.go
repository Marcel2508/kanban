package mcp

// tool is one MCP tool: metadata, JSON schema for its arguments, and the implementation.
// To add a tool, define a `var toolX = tool{…}` in the matching tools_*.go file and list
// it in registry below (the order is the order of tools/list).
type tool struct {
	Name        string
	Title       string
	Description string
	Schema      map[string]any // JSON schema of the arguments (always an object schema)
	ReadOnly    bool
	Destructive bool
	Run         func(c *session, a args) (any, error)
}

// toolRegistry keeps the tools in a fixed order and indexes them by name.
type toolRegistry struct {
	ordered []tool
	byName  map[string]int
}

func newRegistry(tools ...tool) *toolRegistry {
	r := &toolRegistry{ordered: tools, byName: make(map[string]int, len(tools))}
	for i, t := range tools {
		if _, dup := r.byName[t.Name]; dup {
			panic("mcp: duplicate tool " + t.Name)
		}
		r.byName[t.Name] = i
	}
	return r
}

func (r *toolRegistry) lookup(name string) (tool, bool) {
	i, ok := r.byName[name]
	if !ok {
		return tool{}, false
	}
	return r.ordered[i], true
}

// descriptors renders the tools/list entries.
func (r *toolRegistry) descriptors() []map[string]any {
	out := make([]map[string]any, 0, len(r.ordered))
	for _, t := range r.ordered {
		out = append(out, map[string]any{
			"name":        t.Name,
			"title":       t.Title,
			"description": t.Description,
			"inputSchema": t.Schema,
			"annotations": map[string]any{
				"title":           t.Title,
				"readOnlyHint":    t.ReadOnly,
				"destructiveHint": t.Destructive,
				"idempotentHint":  t.ReadOnly,
				"openWorldHint":   false,
			},
		})
	}
	return out
}

// registry holds all tools in tools/list order.
var registry = newRegistry(
	// projects (tools_projects.go)
	toolWhoami, toolListProjects, toolGetProject,
	// issues (tools_issues.go, tools_links.go)
	toolListIssues, toolGetIssue, toolSearchIssues, toolCreateIssue, toolCloneIssue, toolUpdateIssue, toolRankIssue,
	toolLinkIssues, toolUnlinkIssues, toolDeleteIssue,
	// comments and attachments (tools_comments.go, tools_attachments.go)
	toolAddComment, toolUpdateComment, toolDeleteComment,
	toolGetAttachment, toolUploadAttachment, toolCreateUploadLink, toolCreateDownloadLink, toolDeleteAttachment,
	// watching and notifications (tools_notifications.go)
	toolWatchIssue, toolListNotifications, toolMarkNotificationsRead,
	// sprints (tools_sprints.go)
	toolCreateSprint, toolUpdateSprint, toolStartSprint, toolCompleteSprint,
	// versions (tools_versions.go)
	toolCreateVersion, toolUpdateVersion,
	// labels and issue types (tools_labels.go)
	toolCreateLabel, toolUpdateLabel, toolDeleteLabel, toolCreateIssueType, toolUpdateIssueType, toolDeleteIssueType,
)

// ---------- JSON schema helpers ----------

// obj builds an object schema; additional properties are rejected.
func obj(required []string, props map[string]any) map[string]any {
	s := map[string]any{"type": "object", "properties": props, "additionalProperties": false}
	if len(required) > 0 {
		s["required"] = required
	}
	return s
}

// p is a property of the given JSON type with a description.
func p(typ, desc string) map[string]any { return map[string]any{"type": typ, "description": desc} }

// pNullable is a string property that may be null (null clears the field).
func pNullable(desc string) map[string]any {
	return map[string]any{"type": []string{"string", "null"}, "description": desc}
}

var prioritySchema = map[string]any{"type": "string", "enum": []string{"highest", "high", "medium", "low", "lowest"}, "description": "Priority"}

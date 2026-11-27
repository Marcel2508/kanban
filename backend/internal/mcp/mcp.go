// Package mcp implements the Model Context Protocol server (Streamable HTTP transport,
// JSON-RPC 2.0) mounted at /mcp. Tool calls are executed by dispatching internal requests to
// the regular REST API as the authenticated user, so permissions, validation, activity log,
// live updates and notifications behave exactly as in the UI.
package mcp

// MCP (Model Context Protocol) server, Streamable HTTP transport, mounted at /mcp.
//
// Every tool call is executed by dispatching an internal request to the regular
// REST API as the authenticated user. Permissions, validation, activity log,
// live updates and e-mail notifications therefore behave exactly as in the UI.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"kanban/internal/domain"
	"kanban/internal/httpx"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strconv"
	"strings"
)

// ProtocolVersions lists the supported MCP protocol versions, newest first.
var ProtocolVersions = []string{"2025-11-25", "2025-06-18", "2025-03-26", "2024-11-05"}

const mcpServerVersion = "1.0.0"

// mcpMaxBatch bounds JSON-RPC batch size (each call may run several internal requests).
const mcpMaxBatch = 20

type rpcRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

// RPCError is a JSON-RPC 2.0 error object.
type RPCError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type rpcResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  any             `json:"result,omitempty"`
	Error   *RPCError       `json:"error,omitempty"`
}

// Backend is what the MCP server needs from the application.
type Backend interface {
	// AuthenticateToken resolves a personal API token; nil means invalid/expired/inactive.
	AuthenticateToken(token string) (*domain.User, error)
	// APIHandler is the full REST router; tool calls are dispatched to it in-process.
	APIHandler() http.Handler
	AppName() string
	AppURL() string
}

// Server is the MCP endpoint.
type Server struct{ b Backend }

// New returns an MCP server backed by b.
func New(b Backend) *Server { return &Server{b: b} }

// ServeHTTP handles POST /mcp (JSON-RPC requests, notifications and batches).
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		// We do not offer a server-initiated SSE stream.
		w.Header().Set("Allow", "POST")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	// DNS-rebinding protection: browsers send Origin; it must be our own.
	if o := r.Header.Get("Origin"); o != "" && !sameOrigin(o, s.b.AppURL()) {
		http.Error(w, "forbidden origin", http.StatusForbidden)
		return
	}
	token := bearerToken(r)
	var u *domain.User
	var err error
	if token != "" {
		u, err = s.b.AuthenticateToken(token)
	}
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	if u == nil {
		w.Header().Set("WWW-Authenticate", `Bearer realm="kanban", error="invalid_token"`)
		httpx.WriteJSON(w, 401, map[string]string{"error": "unauthorized", "message": "send Authorization: Bearer <API token> (create one in your profile)"})
		return
	}

	body, err := io.ReadAll(io.LimitReader(r.Body, 4<<20))
	if err != nil {
		http.Error(w, "read error", 400)
		return
	}
	body = bytes.TrimSpace(body)
	c := &mcpCall{b: s.b, user: u, auth: "Bearer " + token, ctx: r.Context()}

	if len(body) > 0 && body[0] == '[' {
		var reqs []rpcRequest
		if err := json.Unmarshal(body, &reqs); err != nil {
			httpx.WriteJSON(w, 200, rpcResponse{JSONRPC: "2.0", ID: json.RawMessage("null"), Error: &RPCError{-32700, "parse error"}})
			return
		}
		if len(reqs) > mcpMaxBatch {
			httpx.WriteJSON(w, 200, rpcResponse{JSONRPC: "2.0", ID: json.RawMessage("null"), Error: &RPCError{-32600, fmt.Sprintf("batch too large (max %d)", mcpMaxBatch)}})
			return
		}
		var out []rpcResponse
		for _, req := range reqs {
			if resp := c.handle(req); resp != nil {
				out = append(out, *resp)
			}
		}
		if len(out) == 0 {
			w.WriteHeader(http.StatusAccepted)
			return
		}
		httpx.WriteJSON(w, 200, out)
		return
	}

	var req rpcRequest
	if err := json.Unmarshal(body, &req); err != nil {
		httpx.WriteJSON(w, 200, rpcResponse{JSONRPC: "2.0", ID: json.RawMessage("null"), Error: &RPCError{-32700, "parse error"}})
		return
	}
	resp := c.handle(req)
	if resp == nil {
		w.WriteHeader(http.StatusAccepted) // notification
		return
	}
	httpx.WriteJSON(w, 200, resp)
}

func sameOrigin(origin, appURL string) bool {
	o, err1 := url.Parse(origin)
	a, err2 := url.Parse(appURL)
	if err1 != nil || err2 != nil {
		return false
	}
	return strings.EqualFold(o.Scheme, a.Scheme) && strings.EqualFold(o.Host, a.Host)
}

type mcpCall struct {
	b       Backend
	user    *domain.User
	auth    string
	ctx     context.Context
	bundles map[string]*projectBundle
}

func (c *mcpCall) handle(req rpcRequest) *rpcResponse {
	isNotification := len(req.ID) == 0 || string(req.ID) == "null"
	reply := func(result any, err *RPCError) *rpcResponse {
		if isNotification {
			return nil
		}
		return &rpcResponse{JSONRPC: "2.0", ID: req.ID, Result: result, Error: err}
	}
	if req.JSONRPC != "2.0" {
		return reply(nil, &RPCError{-32600, "invalid request"})
	}
	switch req.Method {
	case "initialize":
		var p struct {
			ProtocolVersion string `json:"protocolVersion"`
		}
		_ = json.Unmarshal(req.Params, &p)
		v := ProtocolVersions[0]
		if slices.Contains(ProtocolVersions, p.ProtocolVersion) {
			v = p.ProtocolVersion
		}
		return reply(map[string]any{
			"protocolVersion": v,
			"capabilities":    map[string]any{"tools": map[string]any{"listChanged": false}},
			"serverInfo":      map[string]any{"name": "kanban", "title": c.b.AppName(), "version": mcpServerVersion},
			"instructions":    mcpInstructions,
		}, nil)
	case "notifications/initialized", "notifications/cancelled":
		return nil
	case "ping":
		return reply(map[string]any{}, nil)
	case "tools/list":
		tools := make([]map[string]any, 0, len(mcpTools))
		for _, t := range mcpTools {
			tools = append(tools, map[string]any{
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
		return reply(map[string]any{"tools": tools}, nil)
	case "tools/call":
		var p struct {
			Name      string         `json:"name"`
			Arguments map[string]any `json:"arguments"`
		}
		if err := json.Unmarshal(req.Params, &p); err != nil {
			return reply(nil, &RPCError{-32602, "invalid params"})
		}
		idx := slices.IndexFunc(mcpTools, func(t mcpTool) bool { return t.Name == p.Name })
		if idx < 0 {
			return reply(nil, &RPCError{-32602, "unknown tool: " + p.Name})
		}
		if p.Arguments == nil {
			p.Arguments = map[string]any{}
		}
		result, err := mcpTools[idx].Run(c, args(p.Arguments))
		if err != nil {
			return reply(map[string]any{
				"content": []map[string]any{{"type": "text", "text": "Error: " + err.Error()}},
				"isError": true,
			}, nil)
		}
		text, _ := json.MarshalIndent(result, "", "  ")
		return reply(map[string]any{
			"content": []map[string]any{{"type": "text", "text": string(text)}},
			"isError": false,
		}, nil)
	default:
		if strings.HasPrefix(req.Method, "notifications/") {
			return nil
		}
		return reply(nil, &RPCError{-32601, "method not found: " + req.Method})
	}
}

const mcpInstructions = `Kanban project tracker. Issues are addressed by keys like "WEB-42" (project key + number).
Workflow states are the project's lanes ("status"); call get_project to see lane names, members and sprints before creating or updating issues.
Users are referenced by username (or "me"). Priorities: highest, high, medium, low, lowest.
Issues can carry a numeric estimate (story points or hours, per project; see estimation_unit in get_project).
If a project uses sprints, the board shows only the active sprint; issues without sprint are in the backlog.
Issues can be assigned to a version (release target); see versions in get_project.
Issues can be linked (blocks, duplicates, relates); get_issue shows links and blocked_by.
Descriptions and comments support Markdown; mention people in comments with @username (they get notified).
You act with the permissions of the token's owner.`

// ---------- internal API dispatch ----------

func (c *mcpCall) api(method, path string, body, out any) error {
	var rdr io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		rdr = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(c.ctx, method, "/api"+path, rdr)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", c.auth)
	req.Header.Set("Content-Type", "application/json")
	req.RemoteAddr = "127.0.0.1:0"
	rec := httptest.NewRecorder()
	c.b.APIHandler().ServeHTTP(rec, req)
	if rec.Code >= 400 {
		var e struct {
			Error   string `json:"error"`
			Message string `json:"message"`
		}
		_ = json.Unmarshal(rec.Body.Bytes(), &e)
		if e.Message == "" {
			e.Message = http.StatusText(rec.Code)
		}
		return fmt.Errorf("%s (%s)", e.Message, e.Error)
	}
	if out != nil {
		return json.Unmarshal(rec.Body.Bytes(), out)
	}
	return nil
}

type projectBundle struct {
	Project  domain.Project    `json:"project"`
	Lanes    []domain.Lane     `json:"lanes"`
	Members  []domain.Member   `json:"members"`
	Sprints  []*domain.Sprint  `json:"sprints"`
	Versions []*domain.Version `json:"versions"`
}

func (c *mcpCall) bundle(key string) (*projectBundle, error) {
	key = strings.ToUpper(strings.TrimSpace(key))
	if key == "" {
		return nil, errors.New("project_key is required")
	}
	if c.bundles == nil {
		c.bundles = map[string]*projectBundle{}
	}
	if b, ok := c.bundles[key]; ok {
		return b, nil
	}
	var b projectBundle
	if err := c.api("GET", "/projects/"+url.PathEscape(key), nil, &b); err != nil {
		return nil, err
	}
	c.bundles[key] = &b
	return &b, nil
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

// ---------- agent-friendly views ----------

type agentIssue struct {
	Key         string   `json:"key"`
	Title       string   `json:"title"`
	Status      string   `json:"status"`
	Done        bool     `json:"done"`
	Priority    string   `json:"priority"`
	Estimate    *float64 `json:"estimate,omitempty"`
	Assignee    *string  `json:"assignee"`
	Reporter    *string  `json:"reporter,omitempty"`
	Sprint      *string  `json:"sprint,omitempty"`
	Version     *string  `json:"version,omitempty"`
	Parent      *string  `json:"parent,omitempty"`
	Subtasks    string   `json:"subtasks,omitempty"`
	Comments    int      `json:"comments,omitempty"`
	Attachments int      `json:"attachments,omitempty"`
	UpdatedAt   string   `json:"updated_at"`
	BlockedBy   []string `json:"blocked_by,omitempty"`
	URL         string   `json:"url"`
}

func (c *mcpCall) view(b *projectBundle, i domain.IssueSummary) agentIssue {
	v := agentIssue{
		Key: i.Key, Title: i.Title, Priority: i.Priority, Estimate: i.Estimate,
		Assignee: b.username(i.AssigneeID), Reporter: b.username(i.ReporterID),
		Sprint: b.sprintName(i.SprintID), Version: b.versionName(i.VersionID), Parent: i.ParentKey,
		Comments: i.CommentCount, Attachments: i.AttachmentCount,
		UpdatedAt: i.UpdatedAt, URL: c.b.AppURL() + "/i/" + i.Key,
	}
	if l := b.laneByID(i.LaneID); l != nil {
		v.Status, v.Done = l.Name, l.IsDone
	}
	if i.SubtaskCount > 0 {
		v.Subtasks = fmt.Sprintf("%d/%d done", i.SubtaskDone, i.SubtaskCount)
	}
	return v
}

// linkContext loads the project's links plus a lookup of all its issues (incl. closed sprints).
type linkContext struct {
	links  []domain.IssueLink
	issues map[int64]domain.IssueSummary
	b      *projectBundle
}

func (c *mcpCall) linkContext(b *projectBundle) (*linkContext, error) {
	lc := &linkContext{b: b, issues: map[int64]domain.IssueSummary{}}
	if err := c.api("GET", "/projects/"+url.PathEscape(b.Project.Key)+"/links", nil, &lc.links); err != nil {
		return nil, err
	}
	var all []domain.IssueSummary
	if err := c.api("GET", "/projects/"+url.PathEscape(b.Project.Key)+"/issues?include_closed=1", nil, &all); err != nil {
		return nil, err
	}
	for _, i := range all {
		lc.issues[i.ID] = i
	}
	return lc, nil
}

// blockedBy lists the keys of unfinished issues that block the given issue.
func (lc *linkContext) blockedBy(id int64) []string {
	var out []string
	for _, l := range lc.links {
		if l.Type != "blocks" || l.TargetID != id {
			continue
		}
		src, ok := lc.issues[l.SourceID]
		if !ok {
			continue
		}
		if lane := lc.b.laneByID(src.LaneID); lane != nil && lane.IsDone {
			continue
		}
		out = append(out, l.SourceKey)
	}
	return out
}

// linksOf describes all links of an issue from its own point of view.
func (lc *linkContext) linksOf(id int64) []map[string]any {
	out := []map[string]any{}
	for _, l := range lc.links {
		var otherID int64
		var typ string
		switch {
		case l.SourceID == id:
			otherID, typ = l.TargetID, l.Type
		case l.TargetID == id:
			otherID, typ = l.SourceID, domain.InverseLinkType(l.Type)
		default:
			continue
		}
		other, ok := lc.issues[otherID]
		if !ok {
			continue
		}
		status := ""
		if lane := lc.b.laneByID(other.LaneID); lane != nil {
			status = lane.Name
		}
		out = append(out, map[string]any{"type": typ, "key": other.Key, "title": other.Title, "status": status})
	}
	return out
}

func (c *mcpCall) issueView(key string) (any, error) {
	var d domain.IssueDetail
	if err := c.api("GET", "/issues/"+url.PathEscape(key), nil, &d); err != nil {
		return nil, err
	}
	b, err := c.bundle(d.ProjectKey)
	if err != nil {
		return nil, err
	}
	subs := make([]agentIssue, 0, len(d.Subtasks))
	for _, s := range d.Subtasks {
		subs = append(subs, c.view(b, s))
	}
	type comment struct {
		ID        int64  `json:"id"`
		Author    string `json:"author"`
		Body      string `json:"body"`
		CreatedAt string `json:"created_at"`
	}
	comments := make([]comment, 0, len(d.Comments))
	for _, cm := range d.Comments {
		author := cm.UserName
		if u := b.username(cm.UserID); u != nil {
			author = *u
		}
		comments = append(comments, comment{cm.ID, author, cm.Body, cm.CreatedAt})
	}
	type attachment struct {
		Filename string `json:"filename"`
		Mime     string `json:"mime"`
		Size     int64  `json:"size"`
		URL      string `json:"url"`
	}
	atts := make([]attachment, 0, len(d.Attachments))
	for _, at := range d.Attachments {
		atts = append(atts, attachment{at.Filename, at.Mime, at.Size, fmt.Sprintf("%s/api/attachments/%d", c.b.AppURL(), at.ID)})
	}
	history := []string{}
	for i, ac := range d.Activities {
		if i >= 20 {
			break
		}
		line := ac.CreatedAt + " " + ac.UserName + " " + ac.Action
		if ac.Field != "" {
			line += " " + ac.Field
		}
		if ac.OldValue != "" || ac.NewValue != "" {
			line += fmt.Sprintf(": %q → %q", ac.OldValue, ac.NewValue)
		}
		history = append(history, line)
	}
	view := c.view(b, d.IssueSummary)
	links := []map[string]any{}
	if lc, err := c.linkContext(b); err == nil {
		view.BlockedBy = lc.blockedBy(d.ID)
		links = lc.linksOf(d.ID)
	}
	return map[string]any{
		"issue":          view,
		"links":          links,
		"description":    d.Description,
		"subtasks":       subs,
		"comments":       comments,
		"attachments":    atts,
		"recent_history": history,
		"your_role":      d.Role,
	}, nil
}

// ---------- argument helpers ----------

type args map[string]any

func (a args) str(k string) (string, bool) {
	v, ok := a[k]
	if !ok || v == nil {
		return "", false
	}
	switch x := v.(type) {
	case string:
		return strings.TrimSpace(x), true
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64), true
	}
	return fmt.Sprint(v), true
}

func (a args) req(k string) (string, error) {
	s, ok := a.str(k)
	if !ok || s == "" {
		return "", fmt.Errorf("%s is required", k)
	}
	return s, nil
}

// present reports whether k was sent at all (null counts as present, meaning "clear").
func (a args) present(k string) bool { _, ok := a[k]; return ok }

func (a args) isNull(k string) bool {
	v, ok := a[k]
	if !ok {
		return false
	}
	if v == nil {
		return true
	}
	s, isStr := v.(string)
	return isStr && (s == "" || strings.EqualFold(s, "none") || strings.EqualFold(s, "null"))
}

func (a args) bool(k string) bool {
	v, _ := a[k].(bool)
	return v
}

func (a args) int(k string, def int) int {
	if v, ok := a[k].(float64); ok {
		return int(v)
	}
	return def
}

// ---------- tools ----------

type mcpTool struct {
	Name        string
	Title       string
	Description string
	Schema      map[string]any
	ReadOnly    bool
	Destructive bool
	Run         func(c *mcpCall, a args) (any, error)
}

func obj(required []string, props map[string]any) map[string]any {
	s := map[string]any{"type": "object", "properties": props, "additionalProperties": false}
	if len(required) > 0 {
		s["required"] = required
	}
	return s
}

func p(typ, desc string) map[string]any { return map[string]any{"type": typ, "description": desc} }

func pNullable(desc string) map[string]any {
	return map[string]any{"type": []string{"string", "null"}, "description": desc}
}

var prioritySchema = map[string]any{"type": "string", "enum": []string{"highest", "high", "medium", "low", "lowest"}, "description": "Priority"}

var mcpTools []mcpTool

func init() {
	mcpTools = []mcpTool{
		{
			Name: "whoami", Title: "Current user", ReadOnly: true,
			Description: "Returns the user this token belongs to and the projects they can access, with their role per project.",
			Schema:      obj(nil, map[string]any{}),
			Run: func(c *mcpCall, _ args) (any, error) {
				var me struct {
					User     domain.User       `json:"user"`
					Projects []*domain.Project `json:"projects"`
				}
				if err := c.api("GET", "/me", nil, &me); err != nil {
					return nil, err
				}
				ps := []map[string]any{}
				for _, p := range me.Projects {
					ps = append(ps, map[string]any{"key": p.Key, "name": p.Name, "role": p.Role, "uses_sprints": p.UseSprints})
				}
				return map[string]any{"username": me.User.Username, "name": me.User.Name, "email": me.User.Email, "is_admin": me.User.IsAdmin, "projects": ps}, nil
			},
		},
		{
			Name: "list_projects", Title: "List projects", ReadOnly: true,
			Description: "Lists all projects you can access.",
			Schema:      obj(nil, map[string]any{}),
			Run: func(c *mcpCall, _ args) (any, error) {
				var ps []*domain.Project
				if err := c.api("GET", "/projects", nil, &ps); err != nil {
					return nil, err
				}
				out := []map[string]any{}
				for _, p := range ps {
					out = append(out, map[string]any{"key": p.Key, "name": p.Name, "description": p.Description, "your_role": p.Role, "uses_sprints": p.UseSprints})
				}
				return map[string]any{"projects": out}, nil
			},
		},
		{
			Name: "get_project", Title: "Get project", ReadOnly: true,
			Description: "Project details: workflow statuses (lanes, in board order), members with roles, and sprints. Call this before creating or updating issues to learn valid status names and usernames.",
			Schema:      obj([]string{"project_key"}, map[string]any{"project_key": p("string", "Project key, e.g. WEB")}),
			Run: func(c *mcpCall, a args) (any, error) {
				key, err := a.req("project_key")
				if err != nil {
					return nil, err
				}
				b, err := c.bundle(key)
				if err != nil {
					return nil, err
				}
				lanes := []map[string]any{}
				for _, l := range b.Lanes {
					lanes = append(lanes, map[string]any{"name": l.Name, "is_done": l.IsDone, "wip_limit": l.WipLimit})
				}
				members := []map[string]any{}
				for _, m := range b.Members {
					if m.IsActive {
						members = append(members, map[string]any{"username": m.Username, "name": m.Name, "role": m.Role})
					}
				}
				sprints := []map[string]any{}
				for _, s := range b.Sprints {
					sprints = append(sprints, map[string]any{"id": s.ID, "name": s.Name, "state": s.State, "goal": s.Goal, "start_date": s.StartDate, "end_date": s.EndDate})
				}
				versions := []map[string]any{}
				for _, v := range b.Versions {
					versions = append(versions, map[string]any{"name": v.Name, "released": v.Released, "release_date": v.ReleaseDate, "description": v.Description})
				}
				return map[string]any{
					"versions": versions,
					"key":      b.Project.Key, "name": b.Project.Name, "description": b.Project.Description,
					"uses_sprints": b.Project.UseSprints, "your_role": b.Project.Role,
					"estimation_unit": b.Project.Estimation,
					"statuses":        lanes, "members": members, "sprints": sprints,
					"url": c.b.AppURL() + "/p/" + b.Project.Key + "/board",
				}, nil
			},
		},
		{
			Name: "list_issues", Title: "List issues", ReadOnly: true,
			Description: "Lists issues of a project in priority/rank order with optional filters. By default issues in done statuses are excluded and closed sprints are never included.",
			Schema: obj([]string{"project_key"}, map[string]any{
				"project_key":  p("string", "Project key, e.g. WEB"),
				"status":       p("string", "Only this status (lane name)"),
				"assignee":     p("string", `Username, "me", or "none" for unassigned`),
				"sprint":       p("string", `Sprint name or id, "active", or "backlog" (no sprint)`),
				"priority":     prioritySchema,
				"version":      p("string", `Version name, or "none" for issues without version`),
				"text":         p("string", "Case-insensitive substring of the title or key"),
				"include_done": p("boolean", "Include issues in done statuses (default false)"),
				"top_level":    p("boolean", "Exclude subtasks (default false)"),
				"blocked":      p("boolean", "true: only issues blocked by an unfinished issue; false: only unblocked ones"),
				"limit":        p("integer", "Max results (default 50, max 200)"),
			}),
			Run: func(c *mcpCall, a args) (any, error) {
				key, err := a.req("project_key")
				if err != nil {
					return nil, err
				}
				b, err := c.bundle(key)
				if err != nil {
					return nil, err
				}
				var issues []domain.IssueSummary
				if err := c.api("GET", "/projects/"+url.PathEscape(b.Project.Key)+"/issues", nil, &issues); err != nil {
					return nil, err
				}
				var laneID, assignee, sprintID int64 = -1, -1, -1
				wantBacklog, wantUnassigned := false, false
				if s, ok := a.str("status"); ok && s != "" {
					l, err := b.lane(s)
					if err != nil {
						return nil, err
					}
					laneID = l.ID
				}
				if s, ok := a.str("assignee"); ok && s != "" {
					if strings.EqualFold(s, "none") {
						wantUnassigned = true
					} else {
						m, err := b.member(s, c.user)
						if err != nil {
							return nil, err
						}
						assignee = m.UserID
					}
				}
				if s, ok := a.str("sprint"); ok && s != "" {
					if strings.EqualFold(s, "backlog") {
						wantBacklog = true
					} else {
						sp, err := b.sprint(s)
						if err != nil {
							return nil, err
						}
						sprintID = sp.ID
					}
				}
				var versionID int64 = -1
				wantNoVersion := false
				if s, ok := a.str("version"); ok && s != "" {
					if strings.EqualFold(s, "none") {
						wantNoVersion = true
					} else {
						v, err := b.version(s)
						if err != nil {
							return nil, err
						}
						versionID = v.ID
					}
				}
				lc, err := c.linkContext(b)
				if err != nil {
					return nil, err
				}
				_, filterBlocked := a["blocked"].(bool)
				wantBlocked := a.bool("blocked")
				prio, _ := a.str("priority")
				text, _ := a.str("text")
				text = strings.ToLower(text)
				limit := min(max(a.int("limit", 50), 1), 200)
				out := []agentIssue{}
				total := 0
				sum := 0.0
				for _, i := range issues {
					l := b.laneByID(i.LaneID)
					switch {
					case laneID >= 0 && i.LaneID != laneID,
						laneID < 0 && !a.bool("include_done") && l != nil && l.IsDone,
						assignee >= 0 && (i.AssigneeID == nil || *i.AssigneeID != assignee),
						wantUnassigned && i.AssigneeID != nil,
						sprintID >= 0 && (i.SprintID == nil || *i.SprintID != sprintID),
						wantBacklog && i.SprintID != nil,
						versionID >= 0 && (i.VersionID == nil || *i.VersionID != versionID),
						wantNoVersion && i.VersionID != nil,
						prio != "" && i.Priority != prio,
						text != "" && !strings.Contains(strings.ToLower(i.Title), text) && !strings.Contains(strings.ToLower(i.Key), text),
						a.bool("top_level") && i.ParentID != nil,
						filterBlocked && (len(lc.blockedBy(i.ID)) > 0) != wantBlocked:
						continue
					}
					total++
					if i.Estimate != nil {
						sum += *i.Estimate
					}
					if len(out) < limit {
						v := c.view(b, i)
						v.BlockedBy = lc.blockedBy(i.ID)
						out = append(out, v)
					}
				}
				return map[string]any{"total": total, "returned": len(out), "estimate_sum": sum, "estimation_unit": b.Project.Estimation, "issues": out}, nil
			},
		},
		{
			Name: "get_issue", Title: "Get issue", ReadOnly: true,
			Description: "Full issue: description (Markdown), status, assignee, subtasks, comments, attachments and recent history.",
			Schema:      obj([]string{"issue_key"}, map[string]any{"issue_key": p("string", "Issue key, e.g. WEB-42")}),
			Run: func(c *mcpCall, a args) (any, error) {
				key, err := a.req("issue_key")
				if err != nil {
					return nil, err
				}
				return c.issueView(key)
			},
		},
		{
			Name: "search_issues", Title: "Search issues", ReadOnly: true,
			Description: "Full-text search in titles and descriptions (or an exact issue key) across all accessible projects. Returns up to 30 hits, most recently updated first.",
			Schema: obj([]string{"query"}, map[string]any{
				"query":       p("string", "Search text (min. 2 characters) or issue key"),
				"project_key": p("string", "Restrict to one project"),
			}),
			Run: func(c *mcpCall, a args) (any, error) {
				q, err := a.req("query")
				if err != nil {
					return nil, err
				}
				path := "/search?q=" + url.QueryEscape(q)
				if pk, ok := a.str("project_key"); ok && pk != "" {
					path += "&project=" + url.QueryEscape(pk)
				}
				var hits []domain.IssueSummary
				if err := c.api("GET", path, nil, &hits); err != nil {
					return nil, err
				}
				out := []agentIssue{}
				for _, h := range hits {
					b, err := c.bundle(projectOfIssue(h.Key))
					if err != nil {
						continue
					}
					out = append(out, c.view(b, h))
				}
				return map[string]any{"issues": out}, nil
			},
		},
		{
			Name: "create_issue", Title: "Create issue",
			Description: "Creates an issue (or a subtask when parent_key is set). Returns the created issue.",
			Schema: obj([]string{"project_key", "title"}, map[string]any{
				"project_key": p("string", "Project key, e.g. WEB"),
				"title":       p("string", "Short title"),
				"description": p("string", "Markdown description"),
				"status":      p("string", "Lane name (default: first lane)"),
				"priority":    prioritySchema,
				"assignee":    p("string", `Username or "me"`),
				"sprint":      p("string", `Sprint name/id or "active"; omit for backlog. Ignored for subtasks (they follow the parent).`),
				"parent_key":  p("string", "Create as subtask of this issue"),
				"version":     p("string", "Target version name (must exist; see get_project / create_version)"),
				"estimate":    map[string]any{"type": []string{"number", "null"}, "description": "Estimate in the project's estimation unit (story points or hours, see get_project), e.g. 1, 2, 3, 5, 8, 13. null clears it."},
				"position":    map[string]any{"type": "string", "enum": []string{"top", "bottom"}, "description": "Rank position (default bottom)"},
			}),
			Run: func(c *mcpCall, a args) (any, error) {
				key, err := a.req("project_key")
				if err != nil {
					return nil, err
				}
				title, err := a.req("title")
				if err != nil {
					return nil, err
				}
				b, err := c.bundle(key)
				if err != nil {
					return nil, err
				}
				body := map[string]any{"title": title}
				if d, ok := a.str("description"); ok {
					body["description"] = d
				}
				if pr, ok := a.str("priority"); ok && pr != "" {
					body["priority"] = pr
				}
				if pos, ok := a.str("position"); ok {
					body["position"] = pos
				}
				if v, ok := a["estimate"].(float64); ok {
					body["estimate"] = v
				}
				if s, ok := a.str("version"); ok && s != "" {
					v, err := b.version(s)
					if err != nil {
						return nil, err
					}
					body["version_id"] = v.ID
				}
				if s, ok := a.str("status"); ok && s != "" {
					l, err := b.lane(s)
					if err != nil {
						return nil, err
					}
					body["lane_id"] = l.ID
				}
				if s, ok := a.str("assignee"); ok && s != "" {
					m, err := b.member(s, c.user)
					if err != nil {
						return nil, err
					}
					body["assignee_id"] = m.UserID
				}
				if s, ok := a.str("sprint"); ok && s != "" && !strings.EqualFold(s, "backlog") {
					sp, err := b.sprint(s)
					if err != nil {
						return nil, err
					}
					body["sprint_id"] = sp.ID
				}
				if pk, ok := a.str("parent_key"); ok && pk != "" {
					var parent domain.IssueSummary
					if err := c.api("GET", "/issues/"+url.PathEscape(pk), nil, &parent); err != nil {
						return nil, err
					}
					body["parent_id"] = parent.ID
				}
				var created domain.IssueSummary
				if err := c.api("POST", "/projects/"+url.PathEscape(b.Project.Key)+"/issues", body, &created); err != nil {
					return nil, err
				}
				return map[string]any{"created": c.view(b, created)}, nil
			},
		},
		{
			Name: "update_issue", Title: "Update issue",
			Description: "Changes fields of an issue. Only the fields you pass are changed. Pass null for assignee/sprint/parent_key to clear them.",
			Schema: obj([]string{"issue_key"}, map[string]any{
				"issue_key":   p("string", "Issue key, e.g. WEB-42"),
				"title":       p("string", "New title"),
				"description": p("string", "New Markdown description (replaces the old one)"),
				"status":      p("string", "Lane name to move the issue to"),
				"priority":    prioritySchema,
				"assignee":    pNullable(`Username, "me", or null to unassign`),
				"sprint":      pNullable(`Sprint name/id, "active", or null for backlog`),
				"parent_key":  pNullable("Make it a subtask of this issue, or null to detach"),
				"version":     pNullable("Target version name, or null to clear"),
				"estimate":    map[string]any{"type": []string{"number", "null"}, "description": "Estimate in the project's estimation unit (story points or hours, see get_project), e.g. 1, 2, 3, 5, 8, 13. null clears it."},
			}),
			Run: func(c *mcpCall, a args) (any, error) {
				key, err := a.req("issue_key")
				if err != nil {
					return nil, err
				}
				b, err := c.bundle(projectOfIssue(key))
				if err != nil {
					return nil, err
				}
				body := map[string]any{}
				for _, f := range []string{"title", "description", "priority"} {
					if s, ok := a.str(f); ok {
						body[f] = s
					}
				}
				if s, ok := a.str("status"); ok && s != "" {
					l, err := b.lane(s)
					if err != nil {
						return nil, err
					}
					body["lane_id"] = l.ID
				}
				if a.present("assignee") {
					if a.isNull("assignee") {
						body["assignee_id"] = nil
					} else {
						s, _ := a.str("assignee")
						m, err := b.member(s, c.user)
						if err != nil {
							return nil, err
						}
						body["assignee_id"] = m.UserID
					}
				}
				if a.present("sprint") {
					s, _ := a.str("sprint")
					if a.isNull("sprint") || strings.EqualFold(s, "backlog") {
						body["sprint_id"] = nil
					} else {
						sp, err := b.sprint(s)
						if err != nil {
							return nil, err
						}
						body["sprint_id"] = sp.ID
					}
				}
				if a.present("parent_key") {
					if a.isNull("parent_key") {
						body["parent_id"] = nil
					} else {
						pk, _ := a.str("parent_key")
						var parent domain.IssueSummary
						if err := c.api("GET", "/issues/"+url.PathEscape(pk), nil, &parent); err != nil {
							return nil, err
						}
						body["parent_id"] = parent.ID
					}
				}
				if a.present("version") {
					if a.isNull("version") {
						body["version_id"] = nil
					} else {
						s, _ := a.str("version")
						v, err := b.version(s)
						if err != nil {
							return nil, err
						}
						body["version_id"] = v.ID
					}
				}
				if a.present("estimate") {
					if v, ok := a["estimate"].(float64); ok {
						body["estimate"] = v
					} else if a.isNull("estimate") {
						body["estimate"] = nil
					} else {
						return nil, errors.New("estimate must be a number or null")
					}
				}
				if len(body) == 0 {
					return nil, errors.New("nothing to update: pass at least one field")
				}
				var d domain.IssueDetail
				if err := c.api("PATCH", "/issues/"+url.PathEscape(key), body, &d); err != nil {
					return nil, err
				}
				return map[string]any{"updated": c.view(b, d.IssueSummary)}, nil
			},
		},
		{
			Name: "rank_issue", Title: "Reorder issue",
			Description: "Changes an issue's priority order (rank) in backlog and board: put it at the top/bottom, or directly before/after another issue. Optionally also changes its status.",
			Schema: obj([]string{"issue_key"}, map[string]any{
				"issue_key": p("string", "Issue to move"),
				"position":  map[string]any{"type": "string", "enum": []string{"top", "bottom"}},
				"before":    p("string", "Place directly before this issue key"),
				"after":     p("string", "Place directly after this issue key"),
				"status":    p("string", "Optional new lane name"),
			}),
			Run: func(c *mcpCall, a args) (any, error) {
				key, err := a.req("issue_key")
				if err != nil {
					return nil, err
				}
				b, err := c.bundle(projectOfIssue(key))
				if err != nil {
					return nil, err
				}
				var all []domain.IssueSummary
				if err := c.api("GET", "/projects/"+url.PathEscape(b.Project.Key)+"/issues", nil, &all); err != nil {
					return nil, err
				}
				find := func(k string) (*domain.IssueSummary, error) {
					for i := range all {
						if strings.EqualFold(all[i].Key, k) {
							return &all[i], nil
						}
					}
					return nil, fmt.Errorf("issue %s not found in %s", k, b.Project.Key)
				}
				self, err := find(key)
				if err != nil {
					return nil, err
				}
				body := map[string]any{}
				pos, _ := a.str("position")
				before, _ := a.str("before")
				after, _ := a.str("after")
				switch {
				case before != "":
					x, err := find(before)
					if err != nil {
						return nil, err
					}
					body["next_id"] = x.ID
				case after != "":
					x, err := find(after)
					if err != nil {
						return nil, err
					}
					body["prev_id"] = x.ID
				case pos == "top":
					for _, x := range all {
						if x.ID != self.ID {
							body["next_id"] = x.ID
							break
						}
					}
				case pos == "bottom":
					for i := len(all) - 1; i >= 0; i-- {
						if all[i].ID != self.ID {
							body["prev_id"] = all[i].ID
							break
						}
					}
				}
				if s, ok := a.str("status"); ok && s != "" {
					l, err := b.lane(s)
					if err != nil {
						return nil, err
					}
					body["lane_id"] = l.ID
				}
				if len(body) == 0 {
					return nil, errors.New("pass position, before, after or status")
				}
				var moved domain.IssueSummary
				if err := c.api("POST", "/issues/"+url.PathEscape(self.Key)+"/move", body, &moved); err != nil {
					return nil, err
				}
				return map[string]any{"moved": c.view(b, moved)}, nil
			},
		},
		{
			Name: "link_issues", Title: "Link issues",
			Description: "Links two issues of the same project. type: blocks (issue_key blocks other_key), blocked_by (issue_key is blocked by other_key), duplicates, duplicated_by, relates.",
			Schema: obj([]string{"issue_key", "type", "other_key"}, map[string]any{
				"issue_key": p("string", "Issue key, e.g. WEB-42"),
				"type":      map[string]any{"type": "string", "enum": []string{"blocks", "blocked_by", "duplicates", "duplicated_by", "relates"}, "description": "Link type from issue_key's point of view"},
				"other_key": p("string", "The other issue (same project)"),
			}),
			Run: func(c *mcpCall, a args) (any, error) {
				key, err := a.req("issue_key")
				if err != nil {
					return nil, err
				}
				typ, err := a.req("type")
				if err != nil {
					return nil, err
				}
				other, err := a.req("other_key")
				if err != nil {
					return nil, err
				}
				var l domain.IssueLink
				if err := c.api("POST", "/issues/"+url.PathEscape(key)+"/links", map[string]any{"target_key": other, "type": typ}, &l); err != nil {
					return nil, err
				}
				return map[string]any{"linked": map[string]any{"source": l.SourceKey, "type": l.Type, "target": l.TargetKey}}, nil
			},
		},
		{
			Name: "unlink_issues", Title: "Unlink issues",
			Description: "Removes the link(s) between two issues. Pass type (from issue_key's point of view) to remove only that link; without type all links between the two issues are removed.",
			Schema: obj([]string{"issue_key", "other_key"}, map[string]any{
				"issue_key": p("string", "Issue key, e.g. WEB-42"),
				"other_key": p("string", "The other issue"),
				"type":      map[string]any{"type": "string", "enum": []string{"blocks", "blocked_by", "duplicates", "duplicated_by", "relates"}},
			}),
			Run: func(c *mcpCall, a args) (any, error) {
				key, err := a.req("issue_key")
				if err != nil {
					return nil, err
				}
				other, err := a.req("other_key")
				if err != nil {
					return nil, err
				}
				typ, _ := a.str("type")
				b, err := c.bundle(projectOfIssue(key))
				if err != nil {
					return nil, err
				}
				var links []domain.IssueLink
				if err := c.api("GET", "/projects/"+url.PathEscape(b.Project.Key)+"/links", nil, &links); err != nil {
					return nil, err
				}
				removed := []string{}
				for _, l := range links {
					var persp string
					switch {
					case strings.EqualFold(l.SourceKey, key) && strings.EqualFold(l.TargetKey, other):
						persp = l.Type
					case strings.EqualFold(l.TargetKey, key) && strings.EqualFold(l.SourceKey, other):
						persp = domain.InverseLinkType(l.Type)
					default:
						continue
					}
					if typ != "" && !strings.EqualFold(typ, persp) {
						continue
					}
					if err := c.api("DELETE", fmt.Sprintf("/links/%d", l.ID), nil, nil); err != nil {
						return nil, err
					}
					removed = append(removed, persp)
				}
				if len(removed) == 0 {
					return nil, fmt.Errorf("no matching link between %s and %s", strings.ToUpper(key), strings.ToUpper(other))
				}
				return map[string]any{"removed": removed}, nil
			},
		},
		{
			Name: "add_comment", Title: "Add comment",
			Description: "Adds a Markdown comment to an issue. Mention users with @username to notify them.",
			Schema: obj([]string{"issue_key", "body"}, map[string]any{
				"issue_key": p("string", "Issue key, e.g. WEB-42"),
				"body":      p("string", "Comment text (Markdown)"),
			}),
			Run: func(c *mcpCall, a args) (any, error) {
				key, err := a.req("issue_key")
				if err != nil {
					return nil, err
				}
				body, err := a.req("body")
				if err != nil {
					return nil, err
				}
				var cm domain.Comment
				if err := c.api("POST", "/issues/"+url.PathEscape(key)+"/comments", map[string]any{"body": body}, &cm); err != nil {
					return nil, err
				}
				return map[string]any{"comment_id": cm.ID, "issue_key": strings.ToUpper(key), "created_at": cm.CreatedAt}, nil
			},
		},
		{
			Name: "delete_issue", Title: "Delete issue", Destructive: true,
			Description: "Permanently deletes an issue including its subtasks, comments and attachments. Cannot be undone.",
			Schema:      obj([]string{"issue_key"}, map[string]any{"issue_key": p("string", "Issue key, e.g. WEB-42")}),
			Run: func(c *mcpCall, a args) (any, error) {
				key, err := a.req("issue_key")
				if err != nil {
					return nil, err
				}
				if err := c.api("DELETE", "/issues/"+url.PathEscape(key), nil, nil); err != nil {
					return nil, err
				}
				return map[string]any{"deleted": strings.ToUpper(key)}, nil
			},
		},
		{
			Name: "create_sprint", Title: "Create sprint",
			Description: "Creates a planned sprint in a project (the project must use sprints for the board to show it).",
			Schema: obj([]string{"project_key"}, map[string]any{
				"project_key": p("string", "Project key"),
				"name":        p("string", "Sprint name (default: auto-numbered)"),
				"goal":        p("string", "Sprint goal"),
				"start_date":  p("string", "YYYY-MM-DD"),
				"end_date":    p("string", "YYYY-MM-DD"),
			}),
			Run: func(c *mcpCall, a args) (any, error) {
				key, err := a.req("project_key")
				if err != nil {
					return nil, err
				}
				body := map[string]any{}
				for _, f := range []string{"name", "goal", "start_date", "end_date"} {
					if s, ok := a.str(f); ok {
						body[f] = s
					}
				}
				var s domain.Sprint
				if err := c.api("POST", "/projects/"+url.PathEscape(strings.ToUpper(key))+"/sprints", body, &s); err != nil {
					return nil, err
				}
				return map[string]any{"created": s}, nil
			},
		},
		{
			Name: "start_sprint", Title: "Start sprint",
			Description: "Starts a planned sprint. Only one sprint per project can be active.",
			Schema: obj([]string{"project_key", "sprint"}, map[string]any{
				"project_key": p("string", "Project key"),
				"sprint":      p("string", "Sprint name or id"),
				"start_date":  p("string", "YYYY-MM-DD (default today)"),
				"end_date":    p("string", "YYYY-MM-DD (default +14 days)"),
			}),
			Run: func(c *mcpCall, a args) (any, error) {
				key, err := a.req("project_key")
				if err != nil {
					return nil, err
				}
				ref, err := a.req("sprint")
				if err != nil {
					return nil, err
				}
				b, err := c.bundle(key)
				if err != nil {
					return nil, err
				}
				sp, err := b.sprint(ref)
				if err != nil {
					return nil, err
				}
				body := map[string]any{}
				for _, f := range []string{"start_date", "end_date"} {
					if s, ok := a.str(f); ok {
						body[f] = s
					}
				}
				var s domain.Sprint
				if err := c.api("POST", fmt.Sprintf("/sprints/%d/start", sp.ID), body, &s); err != nil {
					return nil, err
				}
				return map[string]any{"started": s}, nil
			},
		},
		{
			Name: "complete_sprint", Title: "Complete sprint",
			Description: "Completes the active sprint. Unfinished issues move to the backlog or to a planned sprint.",
			Schema: obj([]string{"project_key"}, map[string]any{
				"project_key":  p("string", "Project key"),
				"move_open_to": p("string", `"backlog" (default) or the name/id of a planned sprint`),
			}),
			Run: func(c *mcpCall, a args) (any, error) {
				key, err := a.req("project_key")
				if err != nil {
					return nil, err
				}
				b, err := c.bundle(key)
				if err != nil {
					return nil, err
				}
				active, err := b.sprint("active")
				if err != nil {
					return nil, err
				}
				body := map[string]any{"move_to": nil}
				if s, ok := a.str("move_open_to"); ok && s != "" && !strings.EqualFold(s, "backlog") {
					target, err := b.sprint(s)
					if err != nil {
						return nil, err
					}
					body["move_to"] = target.ID
				}
				if err := c.api("POST", fmt.Sprintf("/sprints/%d/complete", active.ID), body, nil); err != nil {
					return nil, err
				}
				return map[string]any{"completed": active.Name}, nil
			},
		},
		{
			Name: "create_version", Title: "Create version",
			Description: "Creates a version (release target) in a project, e.g. \"1.4.0\". Issues can then be assigned to it via the version field.",
			Schema: obj([]string{"project_key", "name"}, map[string]any{
				"project_key":  p("string", "Project key"),
				"name":         p("string", "Version name, e.g. 1.4.0"),
				"description":  p("string", "Optional description / release notes"),
				"release_date": p("string", "Planned release date YYYY-MM-DD"),
			}),
			Run: func(c *mcpCall, a args) (any, error) {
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
		},
		{
			Name: "update_version", Title: "Update / release version",
			Description: "Renames a version, changes its release date or description, or marks it as released (released: true).",
			Schema: obj([]string{"project_key", "version"}, map[string]any{
				"project_key":  p("string", "Project key"),
				"version":      p("string", "Current version name"),
				"name":         p("string", "New name"),
				"description":  p("string", "New description"),
				"release_date": pNullable("YYYY-MM-DD or null"),
				"released":     p("boolean", "Mark as released / unreleased"),
			}),
			Run: func(c *mcpCall, a args) (any, error) {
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
		},
	}
}

// bearerToken extracts the token from an "Authorization: Bearer …" header.
func bearerToken(r *http.Request) string {
	h := r.Header.Get("Authorization")
	if len(h) > 7 && strings.EqualFold(h[:7], "Bearer ") {
		return strings.TrimSpace(h[7:])
	}
	return ""
}

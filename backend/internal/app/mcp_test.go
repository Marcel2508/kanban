package app

import (
	"bytes"
	"encoding/json"
	"io"
	"kanban/internal/domain"
	"kanban/internal/mcp"
	"net/http"
	"sort"
	"strings"
	"testing"
)

// mcpClient speaks JSON-RPC to POST /mcp with a Bearer token.
type mcpClient struct {
	t      *testing.T
	e      *tenv
	token  string
	origin string
	nextID int
}

func (f *fixture) mcpFor(c *client) *mcpClient {
	return &mcpClient{t: f.t, e: f.tenv, token: newToken(f.t, c, "mcp")}
}

func (m *mcpClient) post(body []byte) (int, http.Header, []byte) {
	m.t.Helper()
	req, _ := http.NewRequest("POST", m.e.srv.URL+"/mcp", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	if m.token != "" {
		req.Header.Set("Authorization", "Bearer "+m.token)
	}
	if m.origin != "" {
		req.Header.Set("Origin", m.origin)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		m.t.Fatal(err)
	}
	defer res.Body.Close()
	data, _ := io.ReadAll(res.Body)
	return res.StatusCode, res.Header, data
}

type rpcResp struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  json.RawMessage `json:"result"`
	Error   *mcp.RPCError   `json:"error"`
}

func (m *mcpClient) rpc(method string, params any) rpcResp {
	m.t.Helper()
	m.nextID++
	body, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": m.nextID, "method": method, "params": params})
	code, _, data := m.post(body)
	if code != 200 {
		m.t.Fatalf("%s: HTTP %d %s", method, code, data)
	}
	var r rpcResp
	mustJSON(m.t, data, &r)
	if string(r.ID) != itoa(int64(m.nextID)) {
		m.t.Fatalf("%s: id %s, want %d", method, r.ID, m.nextID)
	}
	return r
}

// call runs a tool and returns its text output and isError flag.
func (m *mcpClient) call(tool string, args map[string]any) (string, bool) {
	m.t.Helper()
	r := m.rpc("tools/call", map[string]any{"name": tool, "arguments": args})
	if r.Error != nil {
		m.t.Fatalf("tools/call %s: rpc error %+v", tool, r.Error)
	}
	var res struct {
		Content []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"content"`
		IsError bool `json:"isError"`
	}
	mustJSON(m.t, r.Result, &res)
	if len(res.Content) != 1 || res.Content[0].Type != "text" {
		m.t.Fatalf("tools/call %s: content %+v", tool, res.Content)
	}
	return res.Content[0].Text, res.IsError
}

// ok runs a tool, fails on isError and decodes the JSON text into out.
func (m *mcpClient) ok(tool string, args map[string]any, out any) {
	m.t.Helper()
	text, isErr := m.call(tool, args)
	if isErr {
		m.t.Fatalf("%s(%v) failed: %s", tool, args, text)
	}
	if out != nil {
		mustJSON(m.t, []byte(text), out)
	}
}

func (m *mcpClient) fails(tool string, args map[string]any, contains string) {
	m.t.Helper()
	text, isErr := m.call(tool, args)
	if !isErr || !strings.Contains(strings.ToLower(text), strings.ToLower(contains)) {
		m.t.Fatalf("%s(%v): isError=%v text=%q, want error containing %q", tool, args, isErr, text, contains)
	}
}

func TestMCPTransport(t *testing.T) {
	f := newFixture(t)
	m := f.mcpFor(f.member)
	init := []byte(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"t","version":"1"}}}`)

	t.Run("auth", func(t *testing.T) {
		anon := &mcpClient{t: t, e: f.tenv}
		code, h, _ := anon.post(init)
		if code != 401 || !strings.Contains(h.Get("WWW-Authenticate"), "Bearer") {
			t.Fatalf("no token: %d %v", code, h)
		}
		bad := &mcpClient{t: t, e: f.tenv, token: "kb_invalid"}
		if code, _, _ := bad.post(init); code != 401 {
			t.Fatalf("bad token: %d", code)
		}
		// A browser session cookie is not enough.
		res := f.member.raw("POST", "/mcp", bytes.NewReader(init), "application/json")
		res.Body.Close()
		if res.StatusCode != 401 {
			t.Fatalf("cookie only: %d", res.StatusCode)
		}
	})

	t.Run("method and origin", func(t *testing.T) {
		req, _ := http.NewRequest("GET", f.srv.URL+"/mcp", nil)
		req.Header.Set("Authorization", "Bearer "+m.token)
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode != 405 {
			t.Fatalf("GET /mcp: %d", res.StatusCode)
		}
		evil := &mcpClient{t: t, e: f.tenv, token: m.token, origin: "https://evil.example"}
		if code, _, _ := evil.post(init); code != 403 {
			t.Fatalf("foreign origin: %d", code)
		}
		own := &mcpClient{t: t, e: f.tenv, token: m.token, origin: "http://kanban.test"}
		if code, _, _ := own.post(init); code != 200 {
			t.Fatalf("own origin: %d", code)
		}
	})

	t.Run("initialize", func(t *testing.T) {
		for _, tc := range []struct{ ask, want string }{
			{"2025-06-18", "2025-06-18"},
			{"2024-11-05", "2024-11-05"},
			{"1999-01-01", mcp.ProtocolVersions[0]},
			{"", mcp.ProtocolVersions[0]},
		} {
			r := m.rpc("initialize", map[string]any{"protocolVersion": tc.ask, "capabilities": map[string]any{}})
			var res struct {
				ProtocolVersion string         `json:"protocolVersion"`
				Capabilities    map[string]any `json:"capabilities"`
				ServerInfo      struct {
					Name string `json:"name"`
				} `json:"serverInfo"`
				Instructions string `json:"instructions"`
			}
			mustJSON(t, r.Result, &res)
			if res.ProtocolVersion != tc.want || res.ServerInfo.Name != "kanban" || res.Capabilities["tools"] == nil || res.Instructions == "" {
				t.Fatalf("initialize(%q) = %+v", tc.ask, res)
			}
		}
		if r := m.rpc("ping", nil); r.Error != nil || string(r.Result) != "{}" {
			t.Fatalf("ping = %+v", r)
		}
	})

	t.Run("notifications and errors", func(t *testing.T) {
		code, _, data := m.post([]byte(`{"jsonrpc":"2.0","method":"notifications/initialized"}`))
		if code != 202 || len(bytes.TrimSpace(data)) != 0 {
			t.Fatalf("notification: %d %q", code, data)
		}
		check := func(body string, wantCode int) {
			t.Helper()
			code, _, data := m.post([]byte(body))
			var r rpcResp
			mustJSON(t, data, &r)
			if code != 200 || r.Error == nil || r.Error.Code != wantCode {
				t.Fatalf("%s → %d %s, want rpc error %d", body, code, data, wantCode)
			}
		}
		check(`{not json`, -32700)
		check(`{"jsonrpc":"1.0","id":1,"method":"ping"}`, -32600)
		check(`{"jsonrpc":"2.0","id":1,"method":"resources/list"}`, -32601)
		check(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"drop_database","arguments":{}}}`, -32602)
	})

	t.Run("batch", func(t *testing.T) {
		code, _, data := m.post([]byte(`[
			{"jsonrpc":"2.0","id":"a","method":"ping"},
			{"jsonrpc":"2.0","method":"notifications/initialized"},
			{"jsonrpc":"2.0","id":"b","method":"tools/list"}
		]`))
		var rs []rpcResp
		mustJSON(t, data, &rs)
		if code != 200 || len(rs) != 2 || string(rs[0].ID) != `"a"` || string(rs[1].ID) != `"b"` {
			t.Fatalf("batch: %d %s", code, data)
		}
		code, _, _ = m.post([]byte(`[{"jsonrpc":"2.0","method":"notifications/initialized"}]`))
		if code != 202 {
			t.Fatalf("notification-only batch: %d", code)
		}
	})
}

func TestMCPToolsList(t *testing.T) {
	f := newFixture(t)
	m := f.mcpFor(f.member)
	r := m.rpc("tools/list", map[string]any{})
	var res struct {
		Tools []struct {
			Name        string         `json:"name"`
			Description string         `json:"description"`
			InputSchema map[string]any `json:"inputSchema"`
			Annotations struct {
				ReadOnly    bool `json:"readOnlyHint"`
				Destructive bool `json:"destructiveHint"`
			} `json:"annotations"`
		} `json:"tools"`
	}
	mustJSON(t, r.Result, &res)
	var names []string
	for _, tl := range res.Tools {
		names = append(names, tl.Name)
		if tl.Description == "" || tl.InputSchema["type"] != "object" {
			t.Errorf("tool %s: bad description/schema", tl.Name)
		}
		readOnly := strings.HasPrefix(tl.Name, "get_") || strings.HasPrefix(tl.Name, "list_") || strings.HasPrefix(tl.Name, "search_") || tl.Name == "whoami"
		if tl.Annotations.ReadOnly != readOnly {
			t.Errorf("tool %s: readOnlyHint=%v", tl.Name, tl.Annotations.ReadOnly)
		}
		if tl.Annotations.Destructive != strings.HasPrefix(tl.Name, "delete_") {
			t.Errorf("tool %s: destructiveHint=%v", tl.Name, tl.Annotations.Destructive)
		}
	}
	sort.Strings(names)
	want := []string{"add_comment", "clone_issue", "complete_sprint", "create_download_link", "create_issue", "create_issue_type", "create_label",
		"create_sprint", "create_upload_link", "create_version",
		"delete_attachment", "delete_comment", "delete_issue", "delete_issue_type", "delete_label", "get_attachment", "get_issue", "get_project",
		"link_issues", "list_issues", "list_projects", "rank_issue", "search_issues", "start_sprint", "unlink_issues",
		"update_comment", "update_issue", "update_issue_type", "update_label", "update_version", "upload_attachment", "whoami"}
	if strings.Join(names, ",") != strings.Join(want, ",") {
		t.Fatalf("tools = %v\nwant %v", names, want)
	}
}

func TestMCPIssueTools(t *testing.T) {
	f := newFixture(t) // lanes: To Do, In Progress, Review, Done
	m := f.mcpFor(f.member)

	var who struct {
		Username string `json:"username"`
		Projects []struct {
			Key, Role string
		} `json:"projects"`
	}
	m.ok("whoami", nil, &who)
	if who.Username != "mia" || len(who.Projects) != 1 || who.Projects[0].Role != "member" {
		t.Fatalf("whoami = %+v", who)
	}
	var proj struct {
		Statuses []struct{ Name string } `json:"statuses"`
		Members  []struct{ Username string }
	}
	m.ok("get_project", map[string]any{"project_key": "web"}, &proj)
	if len(proj.Statuses) != 4 || proj.Statuses[1].Name != "In Progress" || len(proj.Members) != 4 {
		t.Fatalf("get_project = %+v", proj)
	}

	type issueOut struct {
		Key      string  `json:"key"`
		Title    string  `json:"title"`
		Status   string  `json:"status"`
		Done     bool    `json:"done"`
		Priority string  `json:"priority"`
		Assignee *string `json:"assignee"`
		Sprint   *string `json:"sprint"`
		Parent   *string `json:"parent"`
		URL      string  `json:"url"`
	}
	var cr struct{ Created issueOut }
	m.ok("create_issue", map[string]any{
		"project_key": "WEB", "title": "Agent issue", "description": "from **MCP**",
		"status": "in progress", "priority": "high", "assignee": "ollie",
	}, &cr)
	a := cr.Created
	if a.Key != "WEB-1" || a.Status != "In Progress" || a.Priority != "high" || a.Assignee == nil || *a.Assignee != "ollie" || a.URL != "http://kanban.test/i/WEB-1" {
		t.Fatalf("created = %+v", a)
	}
	// It is a real issue (REST sees it, with the token owner as reporter).
	d := f.issue("WEB-1")
	if d.Description != "from **MCP**" || d.ReporterID == nil || *d.ReporterID != f.uid["mia"] {
		t.Fatalf("REST view = %+v", d.IssueSummary)
	}
	m.ok("create_issue", map[string]any{"project_key": "WEB", "title": "Second"}, &cr)
	m.ok("create_issue", map[string]any{"project_key": "WEB", "title": "Child", "parent_key": "web-1", "assignee": "me"}, &cr)
	if cr.Created.Parent == nil || *cr.Created.Parent != "WEB-1" || *cr.Created.Assignee != "mia" {
		t.Fatalf("subtask = %+v", cr.Created)
	}

	m.fails("create_issue", map[string]any{"project_key": "WEB", "title": "x", "status": "Nope"}, "unknown status")
	m.fails("create_issue", map[string]any{"project_key": "WEB", "title": "x", "assignee": "otto"}, "unknown user")
	m.fails("create_issue", map[string]any{"project_key": "WEB"}, "title is required")
	m.fails("create_issue", map[string]any{"project_key": "NOPE", "title": "x"}, "not found")

	// update_issue: status by name, assignee me / null, priority.
	var up struct{ Updated issueOut }
	m.ok("update_issue", map[string]any{"issue_key": "WEB-2", "status": "DONE", "assignee": "me", "priority": "lowest"}, &up)
	if up.Updated.Status != "Done" || !up.Updated.Done || *up.Updated.Assignee != "mia" || up.Updated.Priority != "lowest" {
		t.Fatalf("updated = %+v", up.Updated)
	}
	m.ok("update_issue", map[string]any{"issue_key": "WEB-2", "assignee": nil}, &up)
	if up.Updated.Assignee != nil {
		t.Fatalf("assignee not cleared: %v", *up.Updated.Assignee)
	}
	m.ok("update_issue", map[string]any{"issue_key": "WEB-3", "parent_key": nil}, &up)
	if up.Updated.Parent != nil {
		t.Fatal("parent not cleared")
	}
	m.fails("update_issue", map[string]any{"issue_key": "WEB-2"}, "nothing to update")
	m.fails("update_issue", map[string]any{"issue_key": "WEB-2", "priority": "urgent"}, "priority")

	// rank_issue.
	order := func() string { return strings.Join(keysOf(f.listIssues("")), ",") }
	m.ok("rank_issue", map[string]any{"issue_key": "WEB-3", "position": "top"}, nil)
	if got := order(); got != "WEB-3,WEB-1,WEB-2" {
		t.Fatalf("after top: %s", got)
	}
	m.ok("rank_issue", map[string]any{"issue_key": "WEB-3", "after": "WEB-1"}, nil)
	if got := order(); got != "WEB-1,WEB-3,WEB-2" {
		t.Fatalf("after 'after': %s", got)
	}
	m.ok("rank_issue", map[string]any{"issue_key": "WEB-2", "before": "WEB-1", "status": "Review"}, nil)
	if got := order(); got != "WEB-2,WEB-1,WEB-3" || f.issue("WEB-2").LaneID != f.lanes[2].ID {
		t.Fatalf("after 'before'+status: %s", got)
	}
	m.ok("rank_issue", map[string]any{"issue_key": "WEB-2", "position": "bottom"}, nil)
	if got := order(); got != "WEB-1,WEB-3,WEB-2" {
		t.Fatalf("after bottom: %s", got)
	}
	m.fails("rank_issue", map[string]any{"issue_key": "WEB-2"}, "pass position")

	// Comments with mentions notify-watch the mentioned user.
	var cm struct {
		CommentID int64  `json:"comment_id"`
		IssueKey  string `json:"issue_key"`
	}
	m.ok("add_comment", map[string]any{"issue_key": "web-1", "body": "Done by agent, @vic please review"}, &cm)
	if cm.CommentID == 0 || cm.IssueKey != "WEB-1" || !containsID(f.issue("WEB-1").WatcherIDs, f.uid["vic"]) {
		t.Fatalf("add_comment = %+v", cm)
	}

	var gi struct {
		Issue       issueOut `json:"issue"`
		Description string   `json:"description"`
		Comments    []struct {
			Author, Body string
		} `json:"comments"`
		History  []string `json:"recent_history"`
		YourRole string   `json:"your_role"`
	}
	m.ok("get_issue", map[string]any{"issue_key": "WEB-1"}, &gi)
	if gi.Description != "from **MCP**" || len(gi.Comments) != 1 || gi.Comments[0].Author != "mia" || len(gi.History) == 0 || gi.YourRole != "member" {
		t.Fatalf("get_issue = %+v", gi)
	}
	m.fails("get_issue", map[string]any{"issue_key": "WEB-99"}, "not found")

	// list_issues filters.
	type listOut struct {
		Total    int        `json:"total"`
		Returned int        `json:"returned"`
		Issues   []issueOut `json:"issues"`
	}
	list := func(args map[string]any) []string {
		t.Helper()
		args["project_key"] = "WEB"
		var l listOut
		m.ok("list_issues", args, &l)
		var keys []string
		for _, i := range l.Issues {
			keys = append(keys, i.Key)
		}
		return keys
	}
	m.ok("update_issue", map[string]any{"issue_key": "WEB-2", "status": "Done"}, nil)
	cases := []struct {
		args map[string]any
		want string
	}{
		{map[string]any{}, "WEB-1,WEB-3"}, // done excluded
		{map[string]any{"include_done": true}, "WEB-1,WEB-3,WEB-2"},
		{map[string]any{"status": "Done"}, "WEB-2"},
		{map[string]any{"assignee": "me"}, "WEB-3"},
		{map[string]any{"assignee": "ollie"}, "WEB-1"},
		{map[string]any{"assignee": "none", "include_done": true}, "WEB-2"},
		{map[string]any{"priority": "high"}, "WEB-1"},
		{map[string]any{"text": "child"}, "WEB-3"},
		{map[string]any{"text": "web-1"}, "WEB-1"},
		{map[string]any{"sprint": "backlog"}, "WEB-1,WEB-3"},
		{map[string]any{"include_done": true, "limit": 1}, "WEB-1"},
	}
	for _, tc := range cases {
		if got := strings.Join(list(tc.args), ","); got != tc.want {
			t.Errorf("list_issues %v = %s, want %s", tc.args, got, tc.want)
		}
	}
	var l listOut
	m.ok("list_issues", map[string]any{"project_key": "WEB", "include_done": true, "limit": 1}, &l)
	if l.Total != 3 || l.Returned != 1 {
		t.Fatalf("total/returned = %d/%d", l.Total, l.Returned)
	}
	m.fails("list_issues", map[string]any{"project_key": "WEB", "assignee": "ghost"}, "unknown user")

	var sr struct{ Issues []issueOut }
	m.ok("search_issues", map[string]any{"query": "agent"}, &sr)
	if len(sr.Issues) != 1 || sr.Issues[0].Key != "WEB-1" {
		t.Fatalf("search = %+v", sr.Issues)
	}

	m.ok("delete_issue", map[string]any{"issue_key": "WEB-3"}, nil)
	if code, _ := f.member.do("GET", "/api/issues/WEB-3", nil); code != 404 {
		t.Fatalf("deleted issue still there: %d", code)
	}
}

func TestMCPSprintTools(t *testing.T) {
	f := newFixture(t)
	f.owner.must("PATCH", "/api/projects/WEB", map[string]any{"use_sprints": true}, 200, nil)
	m := f.mcpFor(f.member)

	var cs struct{ Created domain.Sprint }
	m.ok("create_sprint", map[string]any{"project_key": "WEB", "name": "Alpha", "goal": "ship"}, &cs)
	m.ok("create_sprint", map[string]any{"project_key": "WEB", "name": "Beta"}, nil)
	m.fails("start_sprint", map[string]any{"project_key": "WEB", "sprint": "Gamma"}, "unknown sprint")
	m.fails("complete_sprint", map[string]any{"project_key": "WEB"}, "no active sprint")

	var st struct{ Started domain.Sprint }
	m.ok("start_sprint", map[string]any{"project_key": "WEB", "sprint": "alpha", "end_date": "2030-12-31"}, &st)
	if st.Started.State != "active" || st.Started.EndDate == nil || *st.Started.EndDate != "2030-12-31" {
		t.Fatalf("started = %+v", st.Started)
	}
	m.fails("start_sprint", map[string]any{"project_key": "WEB", "sprint": "Beta"}, "already active")

	m.ok("create_issue", map[string]any{"project_key": "WEB", "title": "in sprint", "sprint": "active"}, nil)
	m.ok("create_issue", map[string]any{"project_key": "WEB", "title": "done in sprint", "sprint": "Alpha", "status": "Done"}, nil)
	m.ok("create_issue", map[string]any{"project_key": "WEB", "title": "backlog"}, nil)
	m.ok("update_issue", map[string]any{"issue_key": "WEB-3", "sprint": "Beta"}, nil)

	var l struct{ Issues []struct{ Key string } }
	m.ok("list_issues", map[string]any{"project_key": "WEB", "sprint": "active", "include_done": true}, &l)
	if len(l.Issues) != 2 {
		t.Fatalf("active sprint issues = %+v", l.Issues)
	}

	m.ok("complete_sprint", map[string]any{"project_key": "WEB", "move_open_to": "Beta"}, nil)
	if d := f.issue("WEB-1"); d.SprintID == nil || *d.SprintID == cs.Created.ID {
		t.Fatalf("open issue not carried over: %v", d.SprintID)
	}
	m.ok("update_issue", map[string]any{"issue_key": "WEB-1", "sprint": nil}, nil)
	if d := f.issue("WEB-1"); d.SprintID != nil {
		t.Fatal("sprint not cleared")
	}
}

func TestMCPPermissions(t *testing.T) {
	f := newFixture(t)
	f.createIssue(f.member, map[string]any{"title": "existing"})
	f.createIssue(f.member, map[string]any{"title": "another"})

	viewer := f.mcpFor(f.viewer)
	viewer.ok("get_issue", map[string]any{"issue_key": "WEB-1"}, nil)
	viewer.fails("create_issue", map[string]any{"project_key": "WEB", "title": "x"}, "forbidden")
	viewer.fails("update_issue", map[string]any{"issue_key": "WEB-1", "title": "x"}, "forbidden")
	viewer.fails("add_comment", map[string]any{"issue_key": "WEB-1", "body": "x"}, "forbidden")
	viewer.fails("delete_issue", map[string]any{"issue_key": "WEB-1"}, "forbidden")
	viewer.fails("rank_issue", map[string]any{"issue_key": "WEB-2", "position": "top"}, "forbidden")

	outsider := f.mcpFor(f.outsider)
	var lp struct{ Projects []any }
	outsider.ok("list_projects", nil, &lp)
	if len(lp.Projects) != 0 {
		t.Fatalf("outsider projects = %v", lp.Projects)
	}
	outsider.fails("get_project", map[string]any{"project_key": "WEB"}, "not found")
	outsider.fails("get_issue", map[string]any{"issue_key": "WEB-1"}, "not found")
	var sr struct{ Issues []any }
	outsider.ok("search_issues", map[string]any{"query": "existing"}, &sr)
	if len(sr.Issues) != 0 {
		t.Fatalf("outsider search = %v", sr.Issues)
	}
}

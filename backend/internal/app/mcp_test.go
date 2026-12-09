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
	host   string // Host header; "" = the test server's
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
	if m.host != "" {
		req.Host = m.host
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
		"link_issues", "list_issues", "list_notifications", "list_projects", "mark_notifications_read", "rank_issue", "search_issues",
		"start_sprint", "unlink_issues", "update_comment", "update_issue", "update_issue_type", "update_label", "update_sprint", "update_version",
		"upload_attachment", "watch_issue", "whoami"}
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

func TestMCPEpics(t *testing.T) {
	f := newFixture(t)
	m := f.mcpFor(f.member)

	// The owner makes a type the epic type through MCP.
	var ct struct{ Created map[string]any }
	f.mcpFor(f.owner).ok("create_issue_type", map[string]any{"project_key": "WEB", "name": "Epic", "is_epic": true}, &ct)
	if ct.Created["is_epic"] != true {
		t.Fatalf("created type = %v", ct.Created)
	}

	type issueOut struct {
		Key        string  `json:"key"`
		Status     string  `json:"status"`
		Done       bool    `json:"done"`
		Epic       *string `json:"epic"`
		IsEpic     bool    `json:"is_epic"`
		StartDate  *string `json:"start_date"`
		TargetDate *string `json:"target_date"`
		AfterRel   bool    `json:"start_after_release"`
		Progress   string  `json:"progress"`
	}
	var cr struct{ Created issueOut }
	m.ok("create_issue", map[string]any{"project_key": "WEB", "title": "Checkout", "type": "Epic", "start_date": "2027-01-01", "target_date": "2027-03-31"}, &cr)
	if e := cr.Created; e.Key != "WEB-1" || !e.IsEpic || e.StartDate == nil || *e.StartDate != "2027-01-01" || e.TargetDate == nil || *e.TargetDate != "2027-03-31" || e.Progress != "0/0 issues done" {
		t.Fatalf("epic = %+v", e)
	}
	var cart struct{ Created issueOut }
	m.ok("create_issue", map[string]any{"project_key": "WEB", "title": "Cart", "epic": "web-1"}, &cart)
	if c := cart.Created; c.Epic == nil || *c.Epic != "WEB-1" || c.IsEpic || c.Progress != "" || c.StartDate != nil {
		t.Fatalf("issue in epic = %+v", c)
	}
	m.ok("create_issue", map[string]any{"project_key": "WEB", "title": "Payment", "epic": "WEB-1", "status": "Done"}, nil) // WEB-3
	m.ok("create_issue", map[string]any{"project_key": "WEB", "title": "Loose"}, nil)                                      // WEB-4
	m.ok("create_issue", map[string]any{"project_key": "WEB", "title": "Sub", "parent_key": "WEB-2"}, nil)                 // WEB-5

	// The REST API's rules come through as errors.
	m.fails("create_issue", map[string]any{"project_key": "WEB", "title": "x", "parent_key": "WEB-2", "epic": "WEB-1"}, "subtask_epic")
	m.fails("update_issue", map[string]any{"issue_key": "WEB-5", "epic": "WEB-1"}, "subtask_epic")
	m.fails("create_issue", map[string]any{"project_key": "WEB", "title": "x", "epic": "WEB-4"}, `WEB-4 is not an epic (epics are the issues of type "Epic"`)
	m.fails("create_issue", map[string]any{"project_key": "WEB", "title": "x", "type": "Epic", "epic": "WEB-1"}, "epic_nested")
	m.fails("create_issue", map[string]any{"project_key": "WEB", "title": "x", "type": "Epic", "parent_key": "WEB-4"}, "epic_parent")
	m.fails("create_issue", map[string]any{"project_key": "WEB", "title": "x", "start_date": "2027-01-01"}, "epic_dates")
	m.fails("update_issue", map[string]any{"issue_key": "WEB-1", "target_date": "31.12.2027"}, "YYYY-MM-DD")
	m.fails("create_issue", map[string]any{"project_key": "WEB", "title": "x", "epic": "WEB-99"}, "not found")
	m.fails("update_issue", map[string]any{"issue_key": "WEB-4", "start_date": "2027-01-01"}, "epic_dates")
	m.fails("update_issue", map[string]any{"issue_key": "WEB-1", "start_date": "2027-05-01"}, "date_order")
	f.member.must("POST", "/api/projects/WEB/sprints", map[string]any{"name": "S1"}, 201, nil)
	m.fails("update_issue", map[string]any{"issue_key": "WEB-1", "sprint": "S1"}, "epic_sprint")

	// Join and leave an epic; "none" removes it.
	update := func(args map[string]any) issueOut {
		t.Helper()
		var up struct{ Updated issueOut }
		m.ok("update_issue", args, &up)
		return up.Updated
	}
	if u := update(map[string]any{"issue_key": "WEB-4", "epic": "WEB-1"}); u.Epic == nil || *u.Epic != "WEB-1" {
		t.Fatalf("joined = %+v", u)
	}
	if u := update(map[string]any{"issue_key": "WEB-4", "epic": "none"}); u.Epic != nil || f.issue("WEB-4").EpicID != nil {
		t.Fatalf("epic not removed: %+v", u)
	}

	// Dates: cleared with null or "none", then set again.
	if u := update(map[string]any{"issue_key": "WEB-1", "start_date": nil, "target_date": "none"}); u.StartDate != nil || u.TargetDate != nil {
		t.Fatalf("dates not cleared: %+v", u)
	}
	if u := update(map[string]any{"issue_key": "WEB-1", "start_date": "2027-02-01", "target_date": "2027-04-30"}); u.StartDate == nil || *u.StartDate != "2027-02-01" || u.TargetDate == nil || *u.TargetDate != "2027-04-30" {
		t.Fatalf("dates = %+v", u)
	}

	// "From the previous release": the start shown is computed from the versions.
	f.member.must("POST", "/api/projects/WEB/versions", map[string]any{"name": "1.0", "release_date": "2027-01-15"}, 201, nil)
	f.member.must("POST", "/api/projects/WEB/versions", map[string]any{"name": "2.0", "release_date": "2027-04-30"}, 201, nil)
	if u := update(map[string]any{"issue_key": "WEB-1", "version": "2.0", "start_after_release": true}); !u.AfterRel || u.StartDate == nil || *u.StartDate != "2027-01-16" {
		t.Fatalf("after release = %+v", u)
	}
	if d := f.issue("WEB-1"); d.StartDate != nil || !d.StartAfterRelease {
		t.Fatalf("stored = %v %v", d.StartDate, d.StartAfterRelease)
	}
	m.fails("update_issue", map[string]any{"issue_key": "WEB-1", "start_after_release": "yes"}, "true or false")
	if u := update(map[string]any{"issue_key": "WEB-1", "start_after_release": false, "start_date": "2027-02-01"}); u.AfterRel || u.StartDate == nil || *u.StartDate != "2027-02-01" {
		t.Fatalf("own start again = %+v", u)
	}

	// list_issues: filter by epic (subtasks count with their parent) or "none" (epics excluded).
	list := func(args map[string]any) (keys []string, issues []issueOut) {
		t.Helper()
		args["project_key"] = "WEB"
		var l struct{ Issues []issueOut }
		m.ok("list_issues", args, &l)
		for _, i := range l.Issues {
			keys = append(keys, i.Key)
		}
		return keys, l.Issues
	}
	keys, issues := list(map[string]any{"epic": "web-1"})
	if strings.Join(keys, ",") != "WEB-2,WEB-5" || issues[0].Epic == nil || *issues[0].Epic != "WEB-1" {
		t.Fatalf("epic WEB-1 = %v %+v", keys, issues)
	}
	if keys, _ := list(map[string]any{"epic": "WEB-1", "include_done": true}); strings.Join(keys, ",") != "WEB-2,WEB-3,WEB-5" {
		t.Fatalf("epic WEB-1 incl. done = %v", keys)
	}
	if keys, _ := list(map[string]any{"epic": "none"}); strings.Join(keys, ",") != "WEB-4" {
		t.Fatalf("no epic = %v", keys)
	}
	m.fails("list_issues", map[string]any{"project_key": "WEB", "epic": "WEB-4"}, "WEB-4 is not an epic")

	// get_issue: an epic shows dates, progress and its issues; an issue shows its epic.
	var ge struct {
		Issue    issueOut `json:"issue"`
		Children []struct {
			Key, Title, Status string
			Done               bool
		} `json:"children"`
	}
	m.ok("get_issue", map[string]any{"issue_key": "WEB-1"}, &ge)
	if !ge.Issue.IsEpic || ge.Issue.Progress != "1/2 issues done" || ge.Issue.TargetDate == nil || *ge.Issue.TargetDate != "2027-04-30" || len(ge.Children) != 2 ||
		ge.Children[0].Key != "WEB-2" || ge.Children[0].Title != "Cart" || ge.Children[1].Status != "Done" || !ge.Children[1].Done {
		t.Fatalf("get_issue epic = %+v", ge)
	}
	var gi struct {
		Epic     map[string]string `json:"epic"`
		Children []any             `json:"children"`
	}
	m.ok("get_issue", map[string]any{"issue_key": "WEB-2"}, &gi)
	if gi.Epic["key"] != "WEB-1" || gi.Epic["title"] != "Checkout" || gi.Children != nil {
		t.Fatalf("get_issue in epic = %+v", gi)
	}

	// get_project marks the epic type and lists the epics.
	var proj struct {
		Types []struct {
			Name   string `json:"name"`
			IsEpic bool   `json:"is_epic"`
		} `json:"issue_types"`
		Epics []map[string]any `json:"epics"`
	}
	m.ok("get_project", map[string]any{"project_key": "WEB"}, &proj)
	epicTypes := 0
	for _, ty := range proj.Types {
		if ty.IsEpic {
			epicTypes++
			if ty.Name != "Epic" {
				t.Fatalf("epic type = %s", ty.Name)
			}
		}
	}
	if epicTypes != 1 || len(proj.Epics) != 1 {
		t.Fatalf("get_project types/epics = %+v / %v", proj.Types, proj.Epics)
	}
	if e := proj.Epics[0]; e["key"] != "WEB-1" || e["title"] != "Checkout" || e["status"] != "To Do" ||
		e["start_date"] != "2027-02-01" || e["target_date"] != "2027-04-30" || e["progress"] != "1/2 issues done" {
		t.Fatalf("epic in get_project = %v", e)
	}

	// search_issues narrows to an epic (subtasks count with their parent) or to issues without epic.
	var sr struct {
		Issues []issueOut `json:"issues"`
	}
	m.ok("search_issues", map[string]any{"query": "Sub", "epic": "web-1"}, &sr)
	if len(sr.Issues) != 1 || sr.Issues[0].Key != "WEB-5" {
		t.Fatalf("search in epic = %+v", sr.Issues)
	}
	m.ok("search_issues", map[string]any{"query": "Sub", "epic": "none"}, &sr)
	if len(sr.Issues) != 0 {
		t.Fatalf("subtask of an epic member without epic = %+v", sr.Issues)
	}
	m.ok("search_issues", map[string]any{"query": "Loose", "epic": "none", "limit": 5}, &sr)
	if len(sr.Issues) != 1 || sr.Issues[0].Key != "WEB-4" {
		t.Fatalf("search without epic = %+v", sr.Issues)
	}
	m.fails("search_issues", map[string]any{"query": "Sub", "epic": "WEB-4"}, "invalid_epic")
	m.fails("search_issues", map[string]any{"query": "Sub", "limit": 500}, "limit")

	// Hits carry status, type, assignee, project, the epic's title and (description matches) a snippet;
	// case is ignored for umlauts too.
	m.ok("create_issue", map[string]any{"project_key": "WEB", "title": "Wording", "assignee": "mia",
		"description": "## Notes\n\nText **ÜBER** die Kasse anpassen"}, nil)
	var hits struct {
		Issues []struct {
			Key       string  `json:"key"`
			Status    string  `json:"status"`
			Type      string  `json:"type"`
			Assignee  *string `json:"assignee"`
			Project   string  `json:"project"`
			EpicTitle *string `json:"epic_title"`
			Snippet   string  `json:"snippet"`
		} `json:"issues"`
	}
	m.ok("search_issues", map[string]any{"query": "über"}, &hits)
	if len(hits.Issues) != 1 {
		t.Fatalf("umlaut search = %+v", hits.Issues)
	}
	if h := hits.Issues[0]; h.Status == "" || h.Assignee == nil || *h.Assignee != "mia" || h.Project == "" || h.Snippet != "Notes Text ÜBER die Kasse anpassen" {
		t.Fatalf("description hit = %+v", h)
	}
	hits.Issues = nil // omitted fields must not survive from the previous result
	m.ok("search_issues", map[string]any{"query": "Sub"}, &hits)
	if len(hits.Issues) != 1 || hits.Issues[0].EpicTitle == nil || *hits.Issues[0].EpicTitle != "Checkout" || hits.Issues[0].Snippet != "" {
		t.Fatalf("subtask hit = %+v", hits.Issues)
	}
}

// TestMCPEpicTypeAndRoadmap covers the rest of what the roadmap UI does, by name: the epic type with
// adopt_links, epics kept in a closed sprint, release dates, type changes and deleting epics.
func TestMCPEpicTypeAndRoadmap(t *testing.T) {
	f := newFixture(t)
	owner, m := f.mcpFor(f.owner), f.mcpFor(f.member)

	// An epic that keeps a closed sprint as history, and an "epic" an old import linked with relates.
	var old domain.Sprint
	f.member.must("POST", "/api/projects/WEB/sprints", map[string]any{"name": "Old"}, 201, &old)
	m.ok("create_issue", map[string]any{"project_key": "WEB", "title": "Launch", "type": "Story", "sprint": "Old", "status": "Done"}, nil) // WEB-1
	f.member.must("POST", "/api/sprints/"+itoa(old.ID)+"/start", map[string]any{}, 200, nil)
	f.member.must("POST", "/api/sprints/"+itoa(old.ID)+"/complete", map[string]any{}, 200, nil)
	m.ok("create_issue", map[string]any{"project_key": "WEB", "title": "Relaunch", "type": "Story"}, nil) // WEB-2
	m.ok("create_issue", map[string]any{"project_key": "WEB", "title": "Linked"}, nil)                    // WEB-3
	m.ok("link_issues", map[string]any{"issue_key": "WEB-3", "type": "relates", "other_key": "WEB-2"}, nil)

	// Only owners configure types; the default type cannot be the epic type.
	m.fails("update_issue_type", map[string]any{"project_key": "WEB", "type": "Story", "is_epic": true}, "forbidden")
	owner.fails("update_issue_type", map[string]any{"project_key": "WEB", "type": "Task", "is_epic": true}, "epic_default")
	var ut struct{ Updated map[string]any }
	owner.ok("update_issue_type", map[string]any{"project_key": "WEB", "type": "Story", "is_epic": true, "adopt_links": true}, &ut)
	if ut.Updated["is_epic"] != true {
		t.Fatalf("type = %v", ut.Updated)
	}
	type epicRow struct {
		Key        string  `json:"key"`
		Done       bool    `json:"done"`
		TargetDate *string `json:"target_date"`
		Version    *string `json:"version"`
		Progress   string  `json:"progress"`
	}
	project := func() (epics []epicRow, versions []map[string]any) {
		t.Helper()
		var p struct {
			Epics    []epicRow        `json:"epics"`
			Versions []map[string]any `json:"versions"`
		}
		m.ok("get_project", map[string]any{"project_key": "WEB"}, &p)
		return p.Epics, p.Versions
	}
	epics, _ := project()
	if len(epics) != 2 || epics[0].Key != "WEB-1" || !epics[0].Done || epics[1].Key != "WEB-2" || epics[1].Progress != "0/1 issues done" {
		t.Fatalf("epics = %+v", epics)
	}
	var gi struct {
		Epic map[string]string `json:"epic"`
	}
	m.ok("get_issue", map[string]any{"issue_key": "WEB-3"}, &gi)
	if gi.Epic["key"] != "WEB-2" {
		t.Fatalf("link not adopted: %+v", gi)
	}
	// An epic in a closed sprint can still be used by key.
	m.ok("create_issue", map[string]any{"project_key": "WEB", "title": "Follow-up", "epic": "WEB-1"}, nil) // WEB-4
	var l struct {
		Issues []struct{ Key string }
	}
	m.ok("list_issues", map[string]any{"project_key": "WEB", "epic": "WEB-1"}, &l)
	if len(l.Issues) != 1 || l.Issues[0].Key != "WEB-4" {
		t.Fatalf("issues of the closed-sprint epic = %+v", l.Issues)
	}

	// A release on the roadmap: a version with a release date as the epic's target version.
	m.ok("create_version", map[string]any{"project_key": "WEB", "name": "2.0", "release_date": "2027-06-30"}, nil)
	m.ok("update_issue", map[string]any{"issue_key": "WEB-2", "version": "2.0"}, nil)
	m.ok("update_version", map[string]any{"project_key": "WEB", "version": "2.0", "release_date": "2027-07-15"}, nil)
	epics, versions := project()
	if epics[1].Version == nil || *epics[1].Version != "2.0" || epics[1].TargetDate != nil || versions[0]["release_date"] != "2027-07-15" {
		t.Fatalf("epic %+v, versions %v", epics[1], versions)
	}
	m.ok("update_version", map[string]any{"project_key": "WEB", "version": "2.0", "release_date": nil}, nil)
	if _, versions := project(); versions[0]["release_date"] != nil {
		t.Fatalf("release date not cleared: %v", versions)
	}

	// Changing the type: an issue that becomes an epic leaves its epic; an epic that becomes another
	// type lets go of its issues and dates.
	m.ok("update_issue", map[string]any{"issue_key": "WEB-1", "target_date": "2027-03-31"}, nil)
	type issueOut struct {
		Epic       *string `json:"epic"`
		IsEpic     bool    `json:"is_epic"`
		TargetDate *string `json:"target_date"`
	}
	var up struct{ Updated issueOut }
	m.ok("update_issue", map[string]any{"issue_key": "WEB-3", "type": "Story"}, &up)
	if !up.Updated.IsEpic || up.Updated.Epic != nil {
		t.Fatalf("became epic = %+v", up.Updated)
	}
	up = struct{ Updated issueOut }{} // omitempty fields would keep their old values
	m.ok("update_issue", map[string]any{"issue_key": "WEB-1", "type": "Task"}, &up)
	if up.Updated.IsEpic || up.Updated.TargetDate != nil || f.issue("WEB-4").EpicID != nil {
		t.Fatalf("former epic = %+v, WEB-4 epic %v", up.Updated, f.issue("WEB-4").EpicID)
	}

	// Deleting an epic keeps its issues.
	m.ok("create_issue", map[string]any{"project_key": "WEB", "title": "Kept", "epic": "WEB-2"}, nil) // WEB-5
	m.ok("delete_issue", map[string]any{"issue_key": "WEB-2"}, nil)
	if d := f.issue("WEB-5"); d.EpicID != nil {
		t.Fatalf("issue of a deleted epic: %v", d.EpicID)
	}

	// Turning epics off: no epic type, no epics in get_project, no epic filter.
	owner.ok("update_issue_type", map[string]any{"project_key": "WEB", "type": "Story", "is_epic": false}, nil)
	if epics, _ := project(); epics != nil {
		t.Fatalf("epics after turning them off = %+v", epics)
	}
	m.fails("list_issues", map[string]any{"project_key": "WEB", "epic": "WEB-3"}, "has no epic type")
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

	// update_sprint: rename, goal, dates (null clears), also for the closed sprint.
	var us struct{ Updated domain.Sprint }
	m.ok("update_sprint", map[string]any{"project_key": "WEB", "sprint": "Beta", "name": "Beta 2", "goal": "polish", "start_date": "2031-01-05", "end_date": "2031-01-19"}, &us)
	if us.Updated.Name != "Beta 2" || us.Updated.Goal != "polish" || us.Updated.EndDate == nil || *us.Updated.EndDate != "2031-01-19" {
		t.Fatalf("updated = %+v", us.Updated)
	}
	m.ok("update_sprint", map[string]any{"project_key": "WEB", "sprint": "beta 2", "goal": "", "end_date": nil}, &us)
	if us.Updated.Goal != "" || us.Updated.EndDate != nil || us.Updated.StartDate == nil {
		t.Fatalf("cleared = %+v", us.Updated)
	}
	m.ok("update_sprint", map[string]any{"project_key": "WEB", "sprint": "Alpha", "goal": "shipped"}, nil)
	m.fails("update_sprint", map[string]any{"project_key": "WEB", "sprint": "Alpha", "start_date": "31.12.2030"}, "validation")
	m.fails("update_sprint", map[string]any{"project_key": "WEB", "sprint": "Alpha", "name": " "}, "name required")
	f.mcpFor(f.viewer).fails("update_sprint", map[string]any{"project_key": "WEB", "sprint": "Alpha", "goal": "x"}, "forbidden")
}

func TestMCPWatchAndNotifications(t *testing.T) {
	f := newFixture(t)
	f.member.must("PATCH", "/api/me", map[string]any{"notify_email": false}, 200, nil)
	m := f.mcpFor(f.member)
	f.createIssue(f.owner, map[string]any{"title": "Owner's issue"})

	type issueOut struct {
		Watchers []string `json:"watchers"`
		Watching bool     `json:"watching"`
	}
	var g issueOut
	m.ok("get_issue", map[string]any{"issue_key": "WEB-1"}, &g)
	if g.Watching || strings.Join(g.Watchers, ",") != "ollie" {
		t.Fatalf("before watch: %+v", g)
	}
	var w struct {
		Issue    string `json:"issue"`
		Watching bool   `json:"watching"`
	}
	m.ok("watch_issue", map[string]any{"issue_key": "web-1"}, &w)
	if !w.Watching || w.Issue != "WEB-1" {
		t.Fatalf("watch = %+v", w)
	}
	m.ok("get_issue", map[string]any{"issue_key": "WEB-1"}, &g)
	if !g.Watching || len(g.Watchers) != 2 {
		t.Fatalf("after watch: %+v", g)
	}

	// As a watcher, mia gets the owner's comment; a mention arrives as its own kind.
	f.owner.must("POST", "/api/issues/WEB-1/comments", map[string]any{"body": "first"}, 201, nil)
	f.owner.must("POST", "/api/issues/WEB-1/comments", map[string]any{"body": "@mia please check"}, 201, nil)
	waitNotifs(t, f.member, 2)
	type notif struct {
		ID     int64  `json:"id"`
		Kind   string `json:"kind"`
		Issue  string `json:"issue"`
		By     string `json:"by"`
		Detail string `json:"detail"`
		Read   bool   `json:"read"`
		URL    string `json:"url"`
	}
	var ln struct {
		Unread        int     `json:"unread"`
		Notifications []notif `json:"notifications"`
		HasMore       bool    `json:"has_more"`
	}
	m.ok("list_notifications", map[string]any{"unread_only": true}, &ln)
	if ln.Unread != 2 || len(ln.Notifications) != 2 || ln.HasMore {
		t.Fatalf("notifications = %+v", ln)
	}
	if n := ln.Notifications[0]; n.Kind != "mention" || n.Issue != "WEB-1" || n.By != "Ollie" || n.Detail != "@mia please check" || n.Read || !strings.HasSuffix(n.URL, "/i/WEB-1") {
		t.Fatalf("newest = %+v", n)
	}
	m.ok("list_notifications", map[string]any{"limit": 1}, &ln)
	if len(ln.Notifications) != 1 || !ln.HasMore {
		t.Fatalf("limit 1 = %+v", ln)
	}
	m.ok("list_notifications", map[string]any{"before": ln.Notifications[0].ID}, &ln)
	if len(ln.Notifications) != 1 || ln.Notifications[0].Kind != "comment" {
		t.Fatalf("before = %+v", ln)
	}

	var mr struct{ Unread int }
	m.ok("mark_notifications_read", map[string]any{"ids": []int64{ln.Notifications[0].ID}}, &mr)
	if mr.Unread != 1 {
		t.Fatalf("after marking one: %+v", mr)
	}
	m.ok("mark_notifications_read", map[string]any{"all": true}, &mr)
	m.ok("list_notifications", map[string]any{"unread_only": true}, &ln)
	if mr.Unread != 0 || ln.Unread != 0 || len(ln.Notifications) != 0 {
		t.Fatalf("after marking all: %+v %+v", mr, ln)
	}

	// Unwatch: further comments no longer reach mia.
	m.ok("watch_issue", map[string]any{"issue_key": "WEB-1", "watch": false}, &w)
	if w.Watching {
		t.Fatalf("unwatch = %+v", w)
	}
	f.owner.must("POST", "/api/issues/WEB-1/comments", map[string]any{"body": "third"}, 201, nil)
	settle()
	if l := listNotifs(t, f.member, "?unread=1"); len(l.Items) != 0 {
		t.Fatalf("unwatched issue notified: %+v", l.Items)
	}

	// Viewers may watch; outsiders can't see the issue.
	f.mcpFor(f.viewer).ok("watch_issue", map[string]any{"issue_key": "WEB-1"}, nil)
	f.mcpFor(f.outsider).fails("watch_issue", map[string]any{"issue_key": "WEB-1"}, "not found")
	var other struct{ Notifications []any }
	f.mcpFor(f.outsider).ok("list_notifications", nil, &other)
	if len(other.Notifications) != 0 {
		t.Fatalf("outsider notifications = %+v", other)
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

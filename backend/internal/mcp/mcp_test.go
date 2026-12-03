package mcp

import (
	"encoding/json"
	"fmt"
	"kanban/internal/domain"
	"strings"
	"testing"
)

// ---------- transport ----------

func TestTransportChecks(t *testing.T) {
	srv := New(newFake(t))
	ping := `{"jsonrpc":"2.0","id":1,"method":"ping"}`
	cases := []struct {
		name   string
		hdr    map[string]string
		status int
	}{
		{"ok", nil, 200},
		{"same origin", map[string]string{"Origin": testAppURL}, 200},
		{"further public address", map[string]string{"Origin": testOtherURL}, 200},
		{"foreign origin", map[string]string{"Origin": "https://evil.example"}, 403},
		{"origin with other scheme", map[string]string{"Origin": "http://kanban.example.com"}, 403},
		{"no token", map[string]string{"Authorization": ""}, 401},
		{"bad token", map[string]string{"Authorization": "Bearer kb_nope"}, 401},
		{"basic auth", map[string]string{"Authorization": "Basic YTpi"}, 401},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			rec := post(t, srv, ping, c.hdr)
			if rec.Code != c.status {
				t.Fatalf("status %d, want %d (%s)", rec.Code, c.status, rec.Body)
			}
			if c.status == 401 && !strings.Contains(rec.Header().Get("WWW-Authenticate"), "Bearer") {
				t.Error("401 without WWW-Authenticate")
			}
		})
	}
}

func TestMethodNotAllowed(t *testing.T) {
	srv := New(newFake(t))
	for _, m := range []string{"GET", "PUT", "DELETE"} {
		req := httptestRequest(m)
		rec := recorder()
		srv.ServeHTTP(rec, req)
		if rec.Code != 405 || rec.Header().Get("Allow") != "POST" {
			t.Errorf("%s: status %d, Allow %q", m, rec.Code, rec.Header().Get("Allow"))
		}
	}
}

func TestJSONRPCEnvelope(t *testing.T) {
	srv := New(newFake(t))
	check := func(name, body string, wantStatus, wantCode int) {
		t.Helper()
		rec := post(t, srv, body, nil)
		if rec.Code != wantStatus {
			t.Fatalf("%s: HTTP %d, want %d (%s)", name, rec.Code, wantStatus, rec.Body)
		}
		if wantCode == 0 {
			return
		}
		var r rpcReply
		if err := json.Unmarshal(rec.Body.Bytes(), &r); err != nil || r.Error == nil || r.Error.Code != wantCode {
			t.Fatalf("%s: want error %d, got %s", name, wantCode, rec.Body)
		}
	}
	check("parse error", `{not json`, 200, codeParseError)
	check("batch parse error", `[{]`, 200, codeParseError)
	check("wrong version", `{"jsonrpc":"1.0","id":1,"method":"ping"}`, 200, codeInvalidRequest)
	check("unknown method", `{"jsonrpc":"2.0","id":1,"method":"resources/list"}`, 200, codeMethodNotFound)
	check("notification", `{"jsonrpc":"2.0","method":"notifications/initialized"}`, 202, 0)
	check("unknown notification", `{"jsonrpc":"2.0","method":"notifications/whatever"}`, 202, 0)
	check("request without id is a notification", `{"jsonrpc":"2.0","method":"ping"}`, 202, 0)

	// Batches: notifications only → 202; mixed → array with responses for requests only.
	check("batch of notifications", `[{"jsonrpc":"2.0","method":"notifications/initialized"}]`, 202, 0)
	rec := post(t, srv, `[{"jsonrpc":"2.0","id":1,"method":"ping"},{"jsonrpc":"2.0","method":"notifications/initialized"},{"jsonrpc":"2.0","id":"b","method":"nope"}]`, nil)
	var out []rpcReply
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil || len(out) != 2 {
		t.Fatalf("mixed batch: %s", rec.Body)
	}
	if string(out[0].ID) != "1" || out[0].Error != nil || string(out[1].ID) != `"b"` || out[1].Error.Code != codeMethodNotFound {
		t.Fatalf("mixed batch replies: %+v", out)
	}

	// Batch size limit.
	reqs := make([]string, maxBatch+1)
	for i := range reqs {
		reqs[i] = fmt.Sprintf(`{"jsonrpc":"2.0","id":%d,"method":"ping"}`, i)
	}
	check("batch too large", "["+strings.Join(reqs, ",")+"]", 200, codeInvalidRequest)
	reqs = reqs[:maxBatch]
	if rec := post(t, srv, "["+strings.Join(reqs, ",")+"]", nil); rec.Code != 200 {
		t.Fatalf("max batch rejected: %d", rec.Code)
	}
}

// ---------- protocol ----------

func TestInitializeVersionNegotiation(t *testing.T) {
	srv := New(newFake(t))
	for _, c := range []struct{ asked, want string }{
		{"2025-06-18", "2025-06-18"},
		{"2024-11-05", "2024-11-05"},
		{"1999-01-01", ProtocolVersions[0]},
		{"", ProtocolVersions[0]},
	} {
		r := rpc(t, srv, "initialize", map[string]any{"protocolVersion": c.asked})
		var res struct {
			ProtocolVersion string         `json:"protocolVersion"`
			ServerInfo      map[string]any `json:"serverInfo"`
			Instructions    string         `json:"instructions"`
			Capabilities    map[string]any `json:"capabilities"`
		}
		if err := json.Unmarshal(r.Result, &res); err != nil {
			t.Fatal(err)
		}
		if res.ProtocolVersion != c.want {
			t.Errorf("asked %q: got %q, want %q", c.asked, res.ProtocolVersion, c.want)
		}
		if res.ServerInfo["title"] != "Kanban Test" || res.Instructions == "" || res.Capabilities["tools"] == nil {
			t.Errorf("initialize result incomplete: %+v", res)
		}
	}
}

func TestToolsListSchemas(t *testing.T) {
	srv := New(newFake(t))
	r := rpc(t, srv, "tools/list", nil)
	var res struct {
		Tools []struct {
			Name        string         `json:"name"`
			Title       string         `json:"title"`
			Description string         `json:"description"`
			InputSchema map[string]any `json:"inputSchema"`
			Annotations map[string]any `json:"annotations"`
		} `json:"tools"`
	}
	if err := json.Unmarshal(r.Result, &res); err != nil {
		t.Fatal(err)
	}
	if len(res.Tools) != len(registry.ordered) || len(res.Tools) < 18 {
		t.Fatalf("tools/list returned %d tools", len(res.Tools))
	}
	validTypes := map[string]bool{"string": true, "integer": true, "number": true, "boolean": true, "null": true, "object": true, "array": true}
	seen := map[string]bool{}
	for _, tl := range res.Tools {
		if seen[tl.Name] {
			t.Errorf("duplicate tool %s", tl.Name)
		}
		seen[tl.Name] = true
		if tl.Name == "" || tl.Title == "" || len(tl.Description) < 10 {
			t.Errorf("%s: missing name/title/description", tl.Name)
		}
		s := tl.InputSchema
		if s["type"] != "object" || s["additionalProperties"] != false {
			t.Errorf("%s: schema must be a closed object: %v", tl.Name, s)
		}
		props, _ := s["properties"].(map[string]any)
		if props == nil {
			t.Errorf("%s: no properties map", tl.Name)
		}
		for pname, raw := range props {
			pm, _ := raw.(map[string]any)
			switch typ := pm["type"].(type) {
			case string:
				if !validTypes[typ] {
					t.Errorf("%s.%s: invalid type %q", tl.Name, pname, typ)
				}
			case []any:
				for _, x := range typ {
					if !validTypes[fmt.Sprint(x)] {
						t.Errorf("%s.%s: invalid type %v", tl.Name, pname, x)
					}
				}
			default:
				t.Errorf("%s.%s: missing type", tl.Name, pname)
			}
			if d, _ := pm["description"].(string); d == "" {
				t.Errorf("%s.%s: missing description", tl.Name, pname)
			}
		}
		if req, ok := s["required"].([]any); ok {
			for _, rq := range req {
				if _, ok := props[fmt.Sprint(rq)]; !ok {
					t.Errorf("%s: required %v is not a property", tl.Name, rq)
				}
			}
		}
		ro, _ := tl.Annotations["readOnlyHint"].(bool)
		de, _ := tl.Annotations["destructiveHint"].(bool)
		if ro && de {
			t.Errorf("%s: read-only and destructive", tl.Name)
		}
		if de != strings.HasPrefix(tl.Name, "delete_") {
			t.Errorf("%s: destructiveHint=%v", tl.Name, de)
		}
		if ro != (strings.HasPrefix(tl.Name, "list_") || strings.HasPrefix(tl.Name, "get_") || tl.Name == "whoami" || tl.Name == "search_issues") {
			t.Errorf("%s: readOnlyHint=%v", tl.Name, ro)
		}
	}
}

func TestToolsCallErrors(t *testing.T) {
	f := newFake(t)
	srv := New(f)

	// Protocol errors are JSON-RPC errors.
	if r := rpc(t, srv, "tools/call", map[string]any{"name": "nope"}); r.Error == nil || r.Error.Code != codeInvalidParams {
		t.Fatalf("unknown tool: %+v", r)
	}
	if r := rpc(t, srv, "tools/call", "not an object"); r.Error == nil || r.Error.Code != codeInvalidParams {
		t.Fatalf("invalid params: %+v", r)
	}

	// Tool failures are in-band (isError) so the model can react.
	if _, isErr, text := call(t, srv, "get_issue", map[string]any{}); !isErr || !strings.Contains(text, "issue_key is required") {
		t.Fatalf("missing arg: %v %s", isErr, text)
	}
	if _, isErr, text := call(t, srv, "get_project", map[string]any{"project_key": "NOPE"}); !isErr || !strings.Contains(text, "(not_found)") {
		t.Fatalf("backend 404 mapping: %v %s", isErr, text)
	}
	f.fail["PATCH /api/issues/WEB-1"] = [2]any{403, "forbidden"}
	if _, isErr, text := call(t, srv, "update_issue", map[string]any{"issue_key": "WEB-1", "title": "x"}); !isErr || text != "Error: simulated failure (forbidden)" {
		t.Fatalf("backend 403 mapping: %v %q", isErr, text)
	}
	if _, isErr, text := call(t, srv, "update_issue", map[string]any{"issue_key": "WEB-1"}); !isErr || !strings.Contains(text, "nothing to update") {
		t.Fatalf("empty update: %v %s", isErr, text)
	}
	if _, isErr, text := call(t, srv, "update_issue", map[string]any{"issue_key": "WEB-1", "status": "Fertig"}); !isErr || !strings.Contains(text, "valid: To Do, In Progress, Done") {
		t.Fatalf("unknown status: %v %s", isErr, text)
	}
}

// ---------- tools ----------

func TestUpdateIssueBody(t *testing.T) {
	f := newFake(t)
	srv := New(f)
	_, isErr, text := call(t, srv, "update_issue", map[string]any{
		"issue_key": "WEB-1", "status": "in progress", "assignee": nil, "sprint": "backlog",
		"version": "1.0", "estimate": 5.5, "priority": "low",
	})
	if isErr {
		t.Fatal(text)
	}
	m := f.mutations()
	if len(m) != 1 || m[0].Method != "PATCH" || m[0].Path != "/api/issues/WEB-1" {
		t.Fatalf("requests: %+v", m)
	}
	b := m[0].Body
	want := map[string]any{"lane_id": 2.0, "assignee_id": nil, "sprint_id": nil, "version_id": 20.0, "estimate": 5.5, "priority": "low"}
	for k, v := range want {
		if got, ok := b[k]; !ok || got != v {
			t.Errorf("%s = %v (present %v), want %v", k, got, ok, v)
		}
	}
	if _, ok := b["title"]; ok {
		t.Error("unset field sent")
	}

	// "me" resolves to the token owner; null clears; unknown names are explained.
	call(t, srv, "update_issue", map[string]any{"issue_key": "WEB-2", "assignee": "me", "estimate": nil, "version": nil})
	b = f.mutations()[1].Body
	if b["assignee_id"] != 1.0 || b["estimate"] != nil || b["version_id"] != nil {
		t.Fatalf("me/null: %v", b)
	}
	if _, isErr, text := call(t, srv, "update_issue", map[string]any{"issue_key": "WEB-2", "version": "9.9"}); !isErr || !strings.Contains(text, "existing: 1.0") {
		t.Fatalf("unknown version: %s", text)
	}
	if _, isErr, _ := call(t, srv, "update_issue", map[string]any{"issue_key": "WEB-2", "estimate": "five"}); !isErr {
		t.Fatal("non-numeric estimate accepted")
	}
}

func TestCreateIssueBody(t *testing.T) {
	f := newFake(t)
	srv := New(f)
	out, isErr, text := call(t, srv, "create_issue", map[string]any{
		"project_key": "web", "title": "New", "status": "Done", "assignee": "@ben",
		"sprint": "active", "version": "1.0", "estimate": 8.0, "position": "top",
	})
	if isErr {
		t.Fatal(text)
	}
	if created, _ := out["created"].(map[string]any); created["key"] != "WEB-5" || created["url"] != testAppURL+"/i/WEB-5" {
		t.Fatalf("result: %v", out)
	}
	b := f.mutations()[0].Body
	for k, v := range map[string]any{"title": "New", "lane_id": 3.0, "assignee_id": 2.0, "sprint_id": 10.0, "version_id": 20.0, "estimate": 8.0, "position": "top"} {
		if b[k] != v {
			t.Errorf("%s = %v, want %v", k, b[k], v)
		}
	}
}

func TestEpicArgs(t *testing.T) {
	// Without an epic type, an epic reference says so before anything is sent.
	f := newFake(t)
	srv := New(f)
	for _, c := range []struct {
		tool string
		args map[string]any
	}{
		{"list_issues", map[string]any{"project_key": "WEB", "epic": "WEB-1"}},
		{"create_issue", map[string]any{"project_key": "WEB", "title": "x", "epic": "WEB-1"}},
		{"update_issue", map[string]any{"issue_key": "WEB-2", "epic": "WEB-1"}},
	} {
		if _, isErr, text := call(t, srv, c.tool, c.args); !isErr || !strings.Contains(text, "has no epic type") {
			t.Fatalf("%s without epic type: %v %s", c.tool, isErr, text)
		}
	}
	if len(f.mutations()) != 0 {
		t.Fatalf("sent: %v", f.mutations())
	}

	// WEB-1 is an epic.
	f = newFake(t)
	f.bundle.Types = []*domain.IssueType{{ID: 30, Name: "Task", IsDefault: true}, {ID: 31, Name: "Epic", IsEpic: true}}
	f.issues[0].TypeID = i64(31)
	srv = New(f)
	if _, isErr, text := call(t, srv, "create_issue", map[string]any{"project_key": "WEB", "title": "New", "epic": "WEB-1", "start_date": "", "target_date": "2027-01-31"}); isErr {
		t.Fatal(text)
	}
	b := f.mutations()[0].Body
	if b["epic_id"] != 101.0 || b["target_date"] != "2027-01-31" {
		t.Fatalf("create body: %v", b)
	}
	if _, ok := b["start_date"]; ok {
		t.Fatal("empty start_date sent on create")
	}
	if _, isErr, text := call(t, srv, "update_issue", map[string]any{"issue_key": "WEB-2", "epic": "none", "start_date": nil, "target_date": "2027-02-28"}); isErr {
		t.Fatal(text)
	}
	b = f.mutations()[1].Body
	if v, ok := b["epic_id"]; !ok || v != nil {
		t.Fatalf("epic not cleared: %v", b)
	}
	if v, ok := b["start_date"]; !ok || v != nil || b["target_date"] != "2027-02-28" {
		t.Fatalf("dates: %v", b)
	}
	if _, isErr, text := call(t, srv, "update_issue", map[string]any{"issue_key": "WEB-2", "epic": "WEB-99"}); !isErr || !strings.Contains(text, "not found") {
		t.Fatalf("unknown epic: %v %s", isErr, text)
	}
	if _, isErr, text := call(t, srv, "update_issue", map[string]any{"issue_key": "WEB-4", "epic": "WEB-2"}); !isErr || !strings.Contains(text, `WEB-2 is not an epic (epics are the issues of type "Epic"`) {
		t.Fatalf("not an epic: %v %s", isErr, text)
	}
	if _, isErr, text := call(t, srv, "list_issues", map[string]any{"project_key": "WEB", "epic": "WEB-3"}); !isErr || !strings.Contains(text, "WEB-3 is not an epic") {
		t.Fatalf("epic filter with a non-epic: %v %s", isErr, text)
	}
	// "none" on create means no epic and no dates.
	n := len(f.mutations())
	if _, isErr, text := call(t, srv, "create_issue", map[string]any{"project_key": "WEB", "title": "Loose", "epic": "none", "target_date": "none"}); isErr {
		t.Fatal(text)
	}
	b = f.mutations()[n].Body
	if _, ok := b["epic_id"]; ok {
		t.Fatalf("epic sent for none: %v", b)
	}
	if _, ok := b["target_date"]; ok {
		t.Fatalf("target_date sent for none: %v", b)
	}

	// get_project lists the epics (closed sprints included) with version and progress.
	res, isErr, text := call(t, srv, "get_project", map[string]any{"project_key": "WEB"})
	if isErr {
		t.Fatal(text)
	}
	epics, _ := res["epics"].([]any)
	if len(epics) != 1 {
		t.Fatalf("epics = %v", res["epics"])
	}
	if e := epics[0].(map[string]any); e["key"] != "WEB-1" || e["version"] != "1.0" || e["status"] != "To Do" || e["done"] != false || e["progress"] != "0/0 issues done" {
		t.Fatalf("epic = %v", e)
	}
	closed := false
	for _, r := range f.log {
		if r.Method == "GET" && r.Path == "/api/projects/WEB/issues" && r.Query == "include_closed=1" {
			closed = true
		}
	}
	if !closed {
		t.Fatal("get_project did not ask for epics in closed sprints")
	}
}

func TestRankIssueNeighbours(t *testing.T) {
	cases := []struct {
		args map[string]any
		want map[string]any
	}{
		{map[string]any{"position": "top"}, map[string]any{"next_id": 101.0}},
		{map[string]any{"position": "bottom"}, map[string]any{"prev_id": 104.0}},
		{map[string]any{"before": "WEB-3"}, map[string]any{"next_id": 103.0}},
		{map[string]any{"after": "web-1"}, map[string]any{"prev_id": 101.0}},
		{map[string]any{"status": "Done"}, map[string]any{"lane_id": 3.0}},
	}
	for _, c := range cases {
		f := newFake(t)
		a := map[string]any{"issue_key": "WEB-2"}
		for k, v := range c.args {
			a[k] = v
		}
		if _, isErr, text := call(t, New(f), "rank_issue", a); isErr {
			t.Fatalf("%v: %s", c.args, text)
		}
		m := f.mutations()
		if len(m) != 1 || m[0].Path != "/api/issues/WEB-2/move" {
			t.Fatalf("%v: %+v", c.args, m)
		}
		if len(m[0].Body) != len(c.want) {
			t.Errorf("%v: body %v, want %v", c.args, m[0].Body, c.want)
		}
		for k, v := range c.want {
			if m[0].Body[k] != v {
				t.Errorf("%v: %s = %v, want %v", c.args, k, m[0].Body[k], v)
			}
		}
	}
	if _, isErr, _ := call(t, New(newFake(t)), "rank_issue", map[string]any{"issue_key": "WEB-2"}); !isErr {
		t.Fatal("rank without target accepted")
	}
}

func TestListIssuesFilters(t *testing.T) {
	srv := New(newFake(t))
	keys := func(a map[string]any) []string {
		t.Helper()
		a["project_key"] = "WEB"
		out, isErr, text := call(t, srv, "list_issues", a)
		if isErr {
			t.Fatal(text)
		}
		var ks []string
		for _, is := range out["issues"].([]any) {
			ks = append(ks, is.(map[string]any)["key"].(string))
		}
		return ks
	}
	eq := func(name string, got []string, want ...string) {
		t.Helper()
		if strings.Join(got, ",") != strings.Join(want, ",") {
			t.Errorf("%s: got %v, want %v", name, got, want)
		}
	}
	eq("default excludes done", keys(map[string]any{}), "WEB-1", "WEB-2", "WEB-4")
	eq("include_done", keys(map[string]any{"include_done": true}), "WEB-1", "WEB-2", "WEB-3", "WEB-4")
	eq("status", keys(map[string]any{"status": "done"}), "WEB-3")
	eq("assignee me", keys(map[string]any{"assignee": "me"}), "WEB-1")
	eq("unassigned", keys(map[string]any{"assignee": "none"}), "WEB-2", "WEB-4")
	eq("active sprint", keys(map[string]any{"sprint": "active"}), "WEB-1")
	eq("backlog", keys(map[string]any{"sprint": "backlog"}), "WEB-2", "WEB-4")
	eq("version", keys(map[string]any{"version": "1.0"}), "WEB-1")
	eq("no version", keys(map[string]any{"version": "none"}), "WEB-2", "WEB-4")
	eq("top level", keys(map[string]any{"top_level": true}), "WEB-1", "WEB-2")
	eq("blocked", keys(map[string]any{"blocked": true}), "WEB-1")
	eq("unblocked", keys(map[string]any{"blocked": false}), "WEB-2", "WEB-4")
	eq("text", keys(map[string]any{"text": "FORM"}), "WEB-2")
	eq("priority", keys(map[string]any{"priority": "high"}), "WEB-1")
	eq("limit", keys(map[string]any{"limit": 1.0}), "WEB-1")

	out, _, _ := call(t, srv, "list_issues", map[string]any{"project_key": "WEB", "include_done": true})
	if out["total"] != 4.0 || out["estimate_sum"] != 4.0 || out["estimation_unit"] != "points" {
		t.Errorf("totals: %v", out)
	}
	first := out["issues"].([]any)[0].(map[string]any)
	if first["status"] != "To Do" || first["assignee"] != "anna" || first["sprint"] != "Sprint 1" || first["version"] != "1.0" {
		t.Errorf("view: %v", first)
	}
	if bb, _ := first["blocked_by"].([]any); len(bb) != 1 || bb[0] != "WEB-2" {
		t.Errorf("blocked_by: %v", first["blocked_by"])
	}
}

func TestGetIssueLinks(t *testing.T) {
	srv := New(newFake(t))
	out, isErr, text := call(t, srv, "get_issue", map[string]any{"issue_key": "WEB-1"})
	if isErr {
		t.Fatal(text)
	}
	links := out["links"].([]any)
	if len(links) != 1 {
		t.Fatalf("links: %v", links)
	}
	l := links[0].(map[string]any)
	if l["type"] != "blocked_by" || l["key"] != "WEB-2" || l["status"] != "In Progress" {
		t.Errorf("link from WEB-1's point of view: %v", l)
	}
}

func TestLinkTools(t *testing.T) {
	f := newFake(t)
	srv := New(f)
	if _, isErr, text := call(t, srv, "link_issues", map[string]any{"issue_key": "WEB-1", "type": "relates", "other_key": "WEB-3"}); isErr {
		t.Fatal(text)
	}
	m := f.mutations()
	if m[0].Path != "/api/issues/WEB-1/links" || m[0].Body["type"] != "relates" || m[0].Body["target_key"] != "WEB-3" {
		t.Fatalf("link request: %+v", m[0])
	}
	if _, isErr, text := call(t, srv, "unlink_issues", map[string]any{"issue_key": "WEB-1", "other_key": "WEB-2"}); isErr {
		t.Fatal(text)
	}
	if m := f.mutations(); len(m) != 2 || m[1].Method != "DELETE" || m[1].Path != "/api/links/1" {
		t.Fatalf("unlink request: %+v", m)
	}
}

func TestGetIssueWatchersAndRefs(t *testing.T) {
	srv := New(newFake(t))
	out, isErr, text := call(t, srv, "get_issue", map[string]any{"issue_key": "WEB-1"})
	if isErr {
		t.Fatal(text)
	}
	if w, _ := out["watchers"].([]any); len(w) != 2 || w[0] != "anna" || w[1] != "ben" || out["watching"] != true {
		t.Fatalf("watchers = %v, watching = %v", out["watchers"], out["watching"])
	}
	refs, _ := out["gitlab_refs"].([]any)
	if len(refs) != 1 || refs[0].(map[string]any)["ext_id"] != "!7" || refs[0].(map[string]any)["state"] != "opened" {
		t.Fatalf("gitlab_refs = %v", out["gitlab_refs"])
	}
	out, _, _ = call(t, srv, "get_issue", map[string]any{"issue_key": "WEB-2"})
	if out["watching"] != false {
		t.Fatalf("WEB-2 watching = %v", out["watching"])
	}
	if _, ok := out["gitlab_refs"]; ok {
		t.Fatal("empty gitlab_refs listed")
	}
}

func TestWatchIssue(t *testing.T) {
	f := newFake(t)
	srv := New(f)
	out, isErr, text := call(t, srv, "watch_issue", map[string]any{"issue_key": "web-2"})
	if isErr || out["watching"] != true || out["issue"] != "WEB-2" {
		t.Fatalf("watch: %v %s", out, text)
	}
	out, isErr, text = call(t, srv, "watch_issue", map[string]any{"issue_key": "WEB-2", "watch": false})
	if isErr || out["watching"] != false {
		t.Fatalf("unwatch: %v %s", out, text)
	}
	m := f.mutations()
	if len(m) != 2 || m[0].Method != "POST" || m[0].Path != "/api/issues/web-2/watch" || m[1].Method != "DELETE" {
		t.Fatalf("requests: %+v", m)
	}
}

func TestNotificationTools(t *testing.T) {
	f := newFake(t)
	srv := New(f)
	out, isErr, text := call(t, srv, "list_notifications", map[string]any{"unread_only": true, "limit": 500.0, "before": 99.0})
	if isErr {
		t.Fatal(text)
	}
	last := f.log[len(f.log)-1]
	if last.Path != "/api/notifications" || last.Query != "before=99&limit=100&unread=1" {
		t.Fatalf("request: %+v", last)
	}
	ns, _ := out["notifications"].([]any)
	if out["unread"] != 1.0 || out["has_more"] != true || len(ns) != 1 {
		t.Fatalf("result: %v", out)
	}
	if n := ns[0].(map[string]any); n["id"] != 7.0 || n["kind"] != "mention" || n["issue"] != "WEB-1" || n["by"] != "Ben" ||
		n["detail"] != "@anna look" || n["url"] != testAppURL+"/i/WEB-1" {
		t.Fatalf("notification: %v", n)
	}
	if _, isErr, text := call(t, srv, "list_notifications", map[string]any{"before": "x"}); !isErr || !strings.Contains(text, "before must be a positive integer") {
		t.Fatalf("bad before: %v %s", isErr, text)
	}

	for _, c := range []struct {
		args map[string]any
		err  string
	}{
		{map[string]any{}, "pass ids or all"},
		{map[string]any{"ids": []any{}}, "ids is empty"},
		{map[string]any{"ids": []any{"x"}}, "list of notification ids"},
		{map[string]any{"ids": "7"}, "list of notification ids"},
	} {
		if _, isErr, text := call(t, srv, "mark_notifications_read", c.args); !isErr || !strings.Contains(text, c.err) {
			t.Fatalf("%v: %v %s", c.args, isErr, text)
		}
	}
	if len(f.mutations()) != 0 {
		t.Fatalf("invalid calls sent requests: %+v", f.mutations())
	}
	if out, isErr, text := call(t, srv, "mark_notifications_read", map[string]any{"ids": []any{7.0, "8"}}); isErr || out["unread"] != 0.0 {
		t.Fatalf("mark ids: %v %s", out, text)
	}
	call(t, srv, "mark_notifications_read", map[string]any{"all": true})
	m := f.mutations()
	if len(m) != 2 || m[0].Path != "/api/notifications/read" || fmt.Sprint(m[0].Body["ids"]) != "[7 8]" || m[1].Body["all"] != true {
		t.Fatalf("requests: %+v", m)
	}
}

func TestUpdateSprintBody(t *testing.T) {
	f := newFake(t)
	srv := New(f)
	if _, isErr, text := call(t, srv, "update_sprint", map[string]any{"project_key": "WEB", "sprint": "Sprint 2"}); !isErr || !strings.Contains(text, "nothing to update") {
		t.Fatalf("empty update: %v %s", isErr, text)
	}
	if _, isErr, text := call(t, srv, "update_sprint", map[string]any{"project_key": "WEB", "sprint": "Nope", "goal": "x"}); !isErr || !strings.Contains(text, "unknown sprint") {
		t.Fatalf("unknown sprint: %v %s", isErr, text)
	}
	out, isErr, text := call(t, srv, "update_sprint", map[string]any{"project_key": "WEB", "sprint": "sprint 2", "goal": "", "start_date": "2030-01-01", "end_date": nil})
	if isErr {
		t.Fatal(text)
	}
	if u, _ := out["updated"].(map[string]any); u["name"] != "Sprint 2" {
		t.Fatalf("result: %v", out)
	}
	m := f.mutations()
	if len(m) != 1 || m[0].Method != "PATCH" || m[0].Path != "/api/sprints/11" {
		t.Fatalf("requests: %+v", m)
	}
	b := m[0].Body
	if v, ok := b["end_date"]; !ok || v != nil || b["start_date"] != "2030-01-01" || b["goal"] != "" {
		t.Fatalf("body: %v", b)
	}
	if _, ok := b["name"]; ok {
		t.Fatalf("unset name sent: %v", b)
	}
}

func TestGetIssueLinksAcrossProjects(t *testing.T) {
	f := newFake(t)
	f.links = append(f.links,
		domain.IssueLink{ID: 3, Type: "blocks", SourceID: 901, TargetID: 101, SourceKey: "OPS-7", TargetKey: "WEB-1",
			Foreign: &domain.LinkedIssue{ID: 901, Key: "OPS-7", ProjectKey: "OPS", ProjectName: "Ops", Title: "Server upgrade", Status: "Doing"}},
		domain.IssueLink{ID: 4, Type: "blocks", SourceID: 902, TargetID: 101, SourceKey: "OPS-8", TargetKey: "WEB-1",
			Foreign: &domain.LinkedIssue{ID: 902, Key: "OPS-8", ProjectKey: "OPS", ProjectName: "Ops", Title: "Old", Status: "Done", Done: true}},
		// in projects the token's user cannot see: key and done only, id 0
		domain.IssueLink{ID: 5, Type: "blocks", SourceKey: "SEC-2", TargetID: 101, TargetKey: "WEB-1", Foreign: &domain.LinkedIssue{Hidden: true, Key: "SEC-2"}},
		domain.IssueLink{ID: 6, Type: "blocks", SourceKey: "SEC-3", TargetID: 101, TargetKey: "WEB-1", Foreign: &domain.LinkedIssue{Hidden: true, Key: "SEC-3", Done: true}})
	out, isErr, text := call(t, New(f), "get_issue", map[string]any{"issue_key": "WEB-1"})
	if isErr {
		t.Fatal(text)
	}
	byKey := map[string]map[string]any{}
	for _, x := range out["links"].([]any) {
		l := x.(map[string]any)
		byKey[l["key"].(string)] = l
	}
	if len(byKey) != 5 {
		t.Fatalf("links: %v", out["links"])
	}
	if l := byKey["OPS-7"]; l["type"] != "blocked_by" || l["title"] != "Server upgrade" || l["status"] != "Doing" || l["project"] != "Ops" {
		t.Errorf("foreign link: %v", l)
	}
	if h := byKey["SEC-2"]; h["hidden"] != true || h["done"] != false || h["title"] != nil || h["project"] != nil {
		t.Errorf("hidden link: %v", h)
	}
	issue := out["issue"].(map[string]any)
	if bb, _ := issue["blocked_by"].([]any); len(bb) != 3 || bb[0] != "WEB-2" || bb[1] != "OPS-7" || bb[2] != "SEC-2" {
		t.Errorf("blocked_by (done OPS-8 and SEC-3 do not block): %v", issue["blocked_by"])
	}
}

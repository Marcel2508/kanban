package mcp

// Test double for Backend: a tiny in-memory REST API with one project (WEB), recording
// every request so tests can assert what the tools sent.

import (
	"encoding/json"
	"io"
	"kanban/internal/domain"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

const (
	testToken    = "kb_test"
	testAppURL   = "https://kanban.example.com"
	testOtherURL = "https://support.example.org" // a further public address
)

type recorded struct {
	Method, Path, Query string
	Body                map[string]any
}

type fakeBackend struct {
	t   *testing.T
	mu  sync.Mutex
	log []recorded
	// failPaths maps "METHOD /api/path" to an HTTP status + error code the fake returns.
	fail map[string][2]any

	bundle projectBundle
	issues []domain.IssueSummary
	links  []domain.IssueLink
	// watchers maps issue keys to watcher user ids (get_issue).
	watchers map[string][]int64
}

func i64(v int64) *int64     { return &v }
func f64(v float64) *float64 { return &v }
func str(v string) *string   { return &v }
func newFake(t *testing.T) *fakeBackend {
	f := &fakeBackend{t: t, fail: map[string][2]any{}}
	f.bundle = projectBundle{
		Project: domain.Project{ID: 1, Key: "WEB", Name: "Website", UseSprints: true, Estimation: "points", Role: "owner"},
		Lanes: []domain.Lane{
			{ID: 1, Name: "To Do"}, {ID: 2, Name: "In Progress"}, {ID: 3, Name: "Done", IsDone: true},
		},
		Members: []domain.Member{
			{UserID: 1, Username: "anna", Name: "Anna", Email: "anna@example.com", Role: "owner", IsActive: true},
			{UserID: 2, Username: "ben", Name: "Ben", Email: "ben@example.com", Role: "member", IsActive: true},
		},
		Sprints: []*domain.Sprint{
			{ID: 10, Name: "Sprint 1", State: "active"},
			{ID: 11, Name: "Sprint 2", State: "planned"},
		},
		Versions: []*domain.Version{{ID: 20, Name: "1.0"}},
	}
	f.issues = []domain.IssueSummary{
		{ID: 101, Key: "WEB-1", Title: "Hero section", LaneID: 1, AssigneeID: i64(1), SprintID: i64(10), VersionID: i64(20), Estimate: f64(3), Priority: "high"},
		{ID: 102, Key: "WEB-2", Title: "Contact form", LaneID: 2, Priority: "medium"},
		{ID: 103, Key: "WEB-3", Title: "Imprint", LaneID: 3, Priority: "low", Estimate: f64(1)},
		{ID: 104, Key: "WEB-4", Title: "Subtask", LaneID: 1, ParentID: i64(101), ParentKey: str("WEB-1"), Priority: "medium"},
	}
	f.links = []domain.IssueLink{
		{ID: 1, Type: "blocks", SourceID: 102, TargetID: 101, SourceKey: "WEB-2", TargetKey: "WEB-1"}, // WEB-1 blocked (WEB-2 open)
		{ID: 2, Type: "blocks", SourceID: 103, TargetID: 104, SourceKey: "WEB-3", TargetKey: "WEB-4"}, // not blocking (WEB-3 done)
	}
	f.watchers = map[string][]int64{"WEB-1": {1, 2}, "WEB-2": {2}}
	return f
}

func (f *fakeBackend) AuthenticateToken(token string) (*domain.User, error) {
	if token == testToken {
		return &domain.User{ID: 1, Username: "anna", Name: "Anna", Email: "anna@example.com", IsActive: true}, nil
	}
	return nil, nil
}
func (f *fakeBackend) AppName() string                 { return "Kanban Test" }
func (f *fakeBackend) RequestURL(*http.Request) string { return testAppURL }
func (f *fakeBackend) PublicURLs() []string            { return []string{testAppURL, testOtherURL} }

func (f *fakeBackend) APIHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+testToken {
			f.t.Errorf("internal request without forwarded token: %q", r.Header.Get("Authorization"))
		}
		var body map[string]any
		if r.Body == nil {
			r.Body = http.NoBody
		}
		if b, _ := io.ReadAll(r.Body); len(b) > 0 {
			_ = json.Unmarshal(b, &body)
		}
		f.mu.Lock()
		f.log = append(f.log, recorded{r.Method, r.URL.Path, r.URL.RawQuery, body})
		f.mu.Unlock()
		if e, ok := f.fail[r.Method+" "+r.URL.Path]; ok {
			w.WriteHeader(e[0].(int))
			json.NewEncoder(w).Encode(map[string]string{"error": e[1].(string), "message": "simulated failure"})
			return
		}
		write := func(v any) { w.Header().Set("Content-Type", "application/json"); json.NewEncoder(w).Encode(v) }
		p := strings.TrimPrefix(r.URL.Path, "/api")
		switch {
		case r.Method == "GET" && p == "/me":
			write(map[string]any{"user": domain.User{ID: 1, Username: "anna", Name: "Anna"}, "projects": []domain.Project{f.bundle.Project}})
		case r.Method == "GET" && p == "/projects":
			write([]domain.Project{f.bundle.Project})
		case r.Method == "GET" && p == "/projects/WEB":
			write(f.bundle)
		case r.Method == "GET" && p == "/projects/WEB/issues":
			write(f.issues)
		case r.Method == "GET" && p == "/projects/WEB/links":
			write(f.links)
		case r.Method == "GET" && p == "/issues/WEB-1/refs":
			write([]map[string]any{{"id": 1, "kind": "merge_request", "ext_id": "!7", "title": "Hero", "url": "https://git.example.com/mr/7", "state": "opened", "author": "anna"}})
		case r.Method == "GET" && strings.HasSuffix(p, "/refs"):
			write([]any{})
		case strings.HasSuffix(p, "/watch") && (r.Method == "POST" || r.Method == "DELETE"):
			write(map[string]any{"watching": r.Method == "POST"})
		case r.Method == "GET" && p == "/notifications":
			write(map[string]any{"unread": 1, "has_more": true, "items": []domain.NotificationItem{
				{ID: 7, Kind: "mention", IssueKey: "WEB-1", IssueTitle: "Hero section", ProjectKey: "WEB", ActorName: "Ben", Detail: "@anna look"},
			}})
		case r.Method == "POST" && p == "/notifications/read":
			write(map[string]any{"unread": 0})
		case r.Method == "PATCH" && strings.HasPrefix(p, "/sprints/"):
			write(domain.Sprint{ID: 11, Name: "Sprint 2", State: "planned"})
		case r.Method == "GET" && strings.HasPrefix(p, "/issues/WEB-"):
			for _, is := range f.issues {
				if "/issues/"+is.Key == p {
					write(domain.IssueDetail{IssueSummary: is, ProjectKey: "WEB", Role: "owner", Description: "desc", WatcherIDs: f.watchers[is.Key]})
					return
				}
			}
			w.WriteHeader(404)
			write(map[string]string{"error": "not_found", "message": "not found"})
		case r.Method == "POST" && p == "/projects/WEB/issues":
			write(domain.IssueSummary{ID: 105, Key: "WEB-5", Title: body["title"].(string), LaneID: 1, Priority: "medium"})
		case r.Method == "PATCH" && strings.HasPrefix(p, "/issues/"):
			write(domain.IssueDetail{IssueSummary: f.issues[0], ProjectKey: "WEB"})
		case r.Method == "POST" && strings.HasSuffix(p, "/move"):
			write(f.issues[1])
		case r.Method == "POST" && strings.HasSuffix(p, "/links"):
			write(domain.IssueLink{ID: 9, Type: body["type"].(string), SourceKey: "WEB-1", TargetKey: body["target_key"].(string)})
		case r.Method == "DELETE":
			w.WriteHeader(200)
		default:
			w.WriteHeader(404)
			write(map[string]string{"error": "not_found", "message": "not found"})
		}
	})
}

// requests returns the recorded mutating requests (non-GET).
func (f *fakeBackend) mutations() []recorded {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []recorded
	for _, r := range f.log {
		if r.Method != "GET" {
			out = append(out, r)
		}
	}
	return out
}

// ---------- HTTP helpers ----------

type rpcReply struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  json.RawMessage `json:"result"`
	Error   *RPCError       `json:"error"`
}

func post(t *testing.T, srv http.Handler, body string, hdr map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest("POST", "/mcp", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+testToken)
	for k, v := range hdr {
		if v == "" {
			req.Header.Del(k)
		} else {
			req.Header.Set(k, v)
		}
	}
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	return rec
}

func rpc(t *testing.T, srv http.Handler, method string, params any) rpcReply {
	t.Helper()
	b, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": method, "params": params})
	rec := post(t, srv, string(b), nil)
	if rec.Code != 200 {
		t.Fatalf("%s: HTTP %d %s", method, rec.Code, rec.Body)
	}
	var r rpcReply
	if err := json.Unmarshal(rec.Body.Bytes(), &r); err != nil {
		t.Fatalf("%s: decode %v: %s", method, err, rec.Body)
	}
	return r
}

// call runs a tool and returns (parsed JSON result, isError, raw text).
func call(t *testing.T, srv http.Handler, name string, a map[string]any) (map[string]any, bool, string) {
	t.Helper()
	r := rpc(t, srv, "tools/call", map[string]any{"name": name, "arguments": a})
	if r.Error != nil {
		t.Fatalf("%s: JSON-RPC error %+v", name, r.Error)
	}
	var res struct {
		Content []struct{ Text string } `json:"content"`
		IsError bool                    `json:"isError"`
	}
	if err := json.Unmarshal(r.Result, &res); err != nil || len(res.Content) != 1 {
		t.Fatalf("%s: result %s (%v)", name, r.Result, err)
	}
	text := res.Content[0].Text
	var out map[string]any
	if !res.IsError {
		if err := json.Unmarshal([]byte(text), &out); err != nil {
			t.Fatalf("%s: tool result is not JSON: %s", name, text)
		}
	}
	return out, res.IsError, text
}

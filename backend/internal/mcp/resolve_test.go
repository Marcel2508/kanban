package mcp

import (
	"kanban/internal/domain"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func httptestRequest(method string) *http.Request {
	r := httptest.NewRequest(method, "/mcp", nil)
	r.Header.Set("Authorization", "Bearer "+testToken)
	return r
}

func recorder() *httptest.ResponseRecorder { return httptest.NewRecorder() }

func TestResolveLane(t *testing.T) {
	b := newFake(t).bundle
	for _, ref := range []string{"In Progress", "in progress", "2"} {
		if l, err := b.lane(ref); err != nil || l.ID != 2 {
			t.Errorf("lane(%q) = %v, %v", ref, l, err)
		}
	}
	if _, err := b.lane("Fertig"); err == nil || !strings.Contains(err.Error(), "valid: To Do, In Progress, Done") {
		t.Errorf("unknown lane error: %v", err)
	}
	if b.laneByID(3) == nil || b.laneByID(99) != nil {
		t.Error("laneByID")
	}
}

func TestResolveMember(t *testing.T) {
	b := newFake(t).bundle
	me := &domain.User{ID: 1, Username: "anna"}
	for ref, want := range map[string]int64{"ben": 2, "BEN": 2, "@ben": 2, " ben ": 2, "ben@example.com": 2, "2": 2, "me": 1, "ME": 1} {
		if m, err := b.member(ref, me); err != nil || m.UserID != want {
			t.Errorf("member(%q) = %v, %v; want %d", ref, m, err, want)
		}
	}
	if _, err := b.member("zoe", me); err == nil || !strings.Contains(err.Error(), "WEB") {
		t.Errorf("unknown user error: %v", err)
	}
	if got := *b.username(i64(2)); got != "ben" {
		t.Errorf("username = %q", got)
	}
	if got := *b.username(i64(77)); got != "user#77" {
		t.Errorf("unknown member fallback = %q", got)
	}
	if b.username(nil) != nil {
		t.Error("nil id should give nil")
	}
}

func TestResolveSprintAndVersion(t *testing.T) {
	b := newFake(t).bundle
	for ref, want := range map[string]int64{"active": 10, "ACTIVE": 10, "Sprint 2": 11, "sprint 2": 11, "11": 11} {
		if s, err := b.sprint(ref); err != nil || s.ID != want {
			t.Errorf("sprint(%q) = %v, %v", ref, s, err)
		}
	}
	if _, err := b.sprint("Sprint 9"); err == nil {
		t.Error("unknown sprint accepted")
	}
	b.Sprints = b.Sprints[1:] // no active sprint left
	if _, err := b.sprint("active"); err == nil || !strings.Contains(err.Error(), "no active sprint") {
		t.Errorf("no active sprint error: %v", err)
	}
	if v, err := b.version("1.0"); err != nil || v.ID != 20 {
		t.Errorf("version = %v, %v", v, err)
	}
	if _, err := b.version("2.0"); err == nil || !strings.Contains(err.Error(), "create_version") {
		t.Errorf("unknown version error should hint create_version: %v", err)
	}
	if *b.versionName(i64(20)) != "1.0" || b.versionName(i64(1)) != nil || b.sprintName(nil) != nil {
		t.Error("name lookups")
	}
}

func TestProjectOfIssue(t *testing.T) {
	for in, want := range map[string]string{"web-12": "WEB", "OPS2-1": "OPS2", "nodash": "", "-1": ""} {
		if got := projectOfIssue(in); got != want {
			t.Errorf("projectOfIssue(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestArgs(t *testing.T) {
	a := args{"s": "  x ", "n": 2.5, "i": 7.0, "null": nil, "empty": "", "none": "None", "b": true}
	if s, ok := a.str("s"); !ok || s != "x" {
		t.Errorf("str trims: %q", s)
	}
	if s, _ := a.str("n"); s != "2.5" {
		t.Errorf("number as string: %q", s)
	}
	if _, ok := a.str("null"); ok {
		t.Error("null is not a string value")
	}
	if _, err := a.req("empty"); err == nil {
		t.Error("empty required accepted")
	}
	if !a.present("null") || a.present("missing") {
		t.Error("present")
	}
	for _, k := range []string{"null", "empty", "none"} {
		if !a.isNull(k) {
			t.Errorf("isNull(%s)", k)
		}
	}
	if a.isNull("s") || a.isNull("missing") {
		t.Error("isNull false positives")
	}
	if !a.bool("b") || a.bool("s") || a.int("i", 1) != 7 || a.int("missing", 3) != 3 {
		t.Error("bool/int")
	}
}

func TestSameOriginAndBearer(t *testing.T) {
	cases := map[string]bool{
		"https://kanban.example.com":     true,
		"HTTPS://KANBAN.EXAMPLE.COM":     true,
		"https://kanban.example.com:443": false, // explicit port differs from the configured host
		"http://kanban.example.com":      false,
		"https://evil.example":           false,
		"null":                           false,
	}
	for o, want := range cases {
		if got := sameOrigin(o, testAppURL); got != want {
			t.Errorf("sameOrigin(%q) = %v", o, got)
		}
	}
	r := httptest.NewRequest("POST", "/mcp", nil)
	for h, want := range map[string]string{"Bearer abc": "abc", "bearer  abc ": "abc", "Basic abc": "", "Bearer": "", "": ""} {
		r.Header.Set("Authorization", h)
		if got := bearerToken(r); got != want {
			t.Errorf("bearerToken(%q) = %q", h, got)
		}
	}
}

func TestRegistry(t *testing.T) {
	if _, ok := registry.lookup("whoami"); !ok {
		t.Fatal("lookup")
	}
	if _, ok := registry.lookup("nope"); ok {
		t.Fatal("lookup of unknown tool")
	}
	defer func() {
		if recover() == nil {
			t.Fatal("duplicate tool names must panic")
		}
	}()
	newRegistry(toolWhoami, toolWhoami)
}

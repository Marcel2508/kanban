// Package jiratest provides a fake Jira REST API for tests (also used by the app's
// end-to-end import tests).
package jiratest

import (
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
)

// ---------- fake Jira servers ----------

// Fake serves recorded Jira API responses from jira/testdata/<flavour> and checks the
// Authorization header.
type Fake struct {
	t        testing.TB
	dir      string // testdata/jira/<flavour>
	wantAuth string
	Srv      *httptest.Server
	Hits     map[string]int
	Limit429 int32 // number of 429 answers before serving /project
}

// NewFakeAuth is NewFake for Basic auth (Server sign-in with username and password).
func NewFakeAuth(t testing.TB, flavour, user, password string) *Fake {
	return NewFake(t, flavour, "Basic "+base64.StdEncoding.EncodeToString([]byte(user+":"+password)))
}

// NewFake starts a fake Jira ("cloud" or "server" flavour) that expects the given Authorization header.
func NewFake(t testing.TB, flavour, wantAuth string) *Fake {
	f := &Fake{t: t, dir: filepath.Join(testdataDir(), flavour), wantAuth: wantAuth, Hits: map[string]int{}}
	f.Srv = httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(f.Srv.Close)
	return f
}

func (f *Fake) file(w http.ResponseWriter, name string) {
	b, err := os.ReadFile(filepath.Join(f.dir, name))
	if err != nil {
		f.t.Errorf("fixture %s: %v", name, err)
		http.Error(w, "missing fixture", 500)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Write([]byte(strings.ReplaceAll(string(b), "{{BASE}}", f.Srv.URL)))
}

func (f *Fake) serve(w http.ResponseWriter, r *http.Request) {
	f.Hits[r.URL.Path]++
	if r.Header.Get("Authorization") != f.wantAuth {
		w.WriteHeader(401)
		w.Write([]byte(`{"errorMessages":["You are not authenticated"]}`))
		return
	}
	q := r.URL.Query()
	switch p := r.URL.Path; {
	case strings.HasSuffix(p, "/serverInfo"):
		f.file(w, "serverInfo.json")
	case strings.HasSuffix(p, "/statuses"):
		f.file(w, "statuses.json")
	case strings.HasSuffix(p, "/versions"):
		f.file(w, "versions.json")
	case strings.HasSuffix(p, "/field"):
		f.file(w, "fields.json")
	case strings.Contains(p, "/project/"):
		if atomic.AddInt32(&f.Limit429, -1) >= 0 {
			w.Header().Set("Retry-After", "1")
			w.WriteHeader(429)
			return
		}
		if !strings.HasSuffix(p, "/ABC") && !strings.HasSuffix(p, "/OPS") {
			w.WriteHeader(404)
			w.Write([]byte(`{"errorMessages":["No project could be found with key 'NOPE'."]}`))
			return
		}
		f.file(w, "project.json")
	case p == "/rest/api/3/search/jql":
		if !strings.Contains(q.Get("jql"), `project = "ABC"`) || !strings.Contains(q.Get("fields"), "customfield_10020") {
			f.t.Errorf("unexpected search query: jql=%q fields=%q", q.Get("jql"), q.Get("fields"))
		}
		if q.Get("nextPageToken") == "page-2" {
			f.file(w, "search-2.json")
		} else {
			f.file(w, "search-1.json")
		}
	case p == "/rest/api/2/search":
		f.file(w, "search-"+q.Get("startAt")+".json")
	case p == "/rest/api/3/issue/ABC-1/comment":
		if q.Get("startAt") != "2" {
			f.t.Errorf("comment page startAt=%s, want 2", q.Get("startAt"))
		}
		f.file(w, "comments-ABC-1.json")
	case strings.HasPrefix(p, "/secure/attachment/"):
		w.Write([]byte("LOG"))
	case p == "/rest/api/3/attachment/content/20001":
		w.Header().Set("Content-Type", "image/png")
		w.Write([]byte("PNG-BYTES"))
	case p == "/rest/agile/1.0/board":
		if f.dir == filepath.Join("testdata", "jira", "cloud") {
			f.file(w, "board.json")
		} else {
			w.WriteHeader(404)
		}
	default:
		f.t.Errorf("unexpected request %s", r.URL.String())
		w.WriteHeader(404)
	}
}

// testdataDir locates jira/testdata independent of the test's working directory.
func testdataDir() string {
	_, file, _, _ := runtime.Caller(0)
	return filepath.Join(filepath.Dir(file), "..", "testdata")
}

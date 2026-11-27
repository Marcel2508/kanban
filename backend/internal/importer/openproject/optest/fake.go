// Package optest provides a fake OpenProject API v3 for tests (also used by the app's
// end-to-end import tests).
package optest

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// Token is the API key the fake accepts.
const Token = "secret-token"

// Fake emulates the OpenProject API v3 for one project, plus an "object storage" host.
// Fake is an emulated OpenProject instance.
type Fake struct {
	t        testing.TB
	API      *httptest.Server
	Storage  *httptest.Server
	Routes   map[string]json.RawMessage
	WPs      []json.RawMessage
	Closed   map[int64]bool
	PageSize int

	mu              sync.Mutex
	paths           []string
	StorageSawAuth  atomic.Bool
	StorageRequests atomic.Int32
	FailStatuses    atomic.Int32 // number of 429 responses before /statuses succeeds
}

// NewFake starts a fake OpenProject API v3 (plus a foreign "storage" host for attachments)
// serving openproject/testdata/api.json.
func NewFake(t testing.TB) *Fake {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(testdataDir(), "api.json"))
	if err != nil {
		t.Fatal(err)
	}
	f := &Fake{t: t, PageSize: 3, Closed: map[int64]bool{}}
	f.Storage = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.StorageRequests.Add(1)
		if r.Header.Get("Authorization") != "" {
			f.StorageSawAuth.Store(true)
		}
		if r.URL.Path == "/bucket/log.txt" {
			io.WriteString(w, "hello world")
			return
		}
		http.NotFound(w, r)
	}))
	t.Cleanup(f.Storage.Close)
	raw = []byte(strings.ReplaceAll(string(raw), "{{FOREIGN}}", f.Storage.URL))
	var fx struct {
		Closed []int64                    `json:"closed_status_ids"`
		WPs    []json.RawMessage          `json:"work_packages"`
		Routes map[string]json.RawMessage `json:"routes"`
	}
	if err := json.Unmarshal(raw, &fx); err != nil {
		t.Fatal(err)
	}
	f.Routes, f.WPs = fx.Routes, fx.WPs
	for _, id := range fx.Closed {
		f.Closed[id] = true
	}
	f.API = httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(f.API.Close)
	return f
}

func (f *Fake) serve(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	f.paths = append(f.paths, r.URL.Path+"?"+r.URL.RawQuery)
	f.mu.Unlock()
	want := "Basic " + base64.StdEncoding.EncodeToString([]byte("apikey:"+Token))
	if r.Header.Get("Authorization") != want {
		w.Header().Set("Content-Type", "application/hal+json")
		w.WriteHeader(401)
		io.WriteString(w, `{"_type":"Error","errorIdentifier":"urn:openproject-org:api:v3:errors:Unauthenticated","message":"You did not provide the correct credentials."}`)
		return
	}
	w.Header().Set("Content-Type", "application/hal+json")
	path := r.URL.Path
	switch {
	case path == "/api/v3/statuses" && f.FailStatuses.Load() > 0:
		f.FailStatuses.Add(-1)
		w.Header().Set("Retry-After", "0")
		w.WriteHeader(429)
		return
	case path == "/api/v3/attachments/501/content":
		w.Header().Set("Content-Type", "image/png")
		io.WriteString(w, "PNGDATA!!")
		return
	case path == "/api/v3/projects/7/work_packages":
		f.serveWorkPackages(w, r)
		return
	}
	offset := r.URL.Query().Get("offset")
	if body, ok := f.Routes[path]; ok {
		if offset != "" && offset != "1" {
			io.WriteString(w, `{"_type":"Collection","total":0,"count":0,"_embedded":{"elements":[]}}`)
			return
		}
		w.Write(body)
		return
	}
	if strings.HasPrefix(path, "/api/v3/work_packages/") {
		// activities / attachments / relations without data → empty collection
		io.WriteString(w, `{"_type":"Collection","total":0,"count":0,"_embedded":{"elements":[]}}`)
		return
	}
	w.WriteHeader(404)
	io.WriteString(w, `{"_type":"Error","errorIdentifier":"urn:openproject-org:api:v3:errors:NotFound","message":"The requested resource could not be found."}`)
}

func (f *Fake) serveWorkPackages(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	openOnly := strings.Contains(q.Get("filters"), `"operator":"o"`)
	var all []json.RawMessage
	for _, raw := range f.WPs {
		var wp struct {
			Links struct {
				Status struct {
					Href string `json:"href"`
				} `json:"status"`
			} `json:"_links"`
		}
		json.Unmarshal(raw, &wp)
		sid := lastID(wp.Links.Status.Href)
		if openOnly && f.Closed[sid] {
			continue
		}
		all = append(all, raw)
	}
	page, _ := strconv.Atoi(q.Get("offset"))
	if page < 1 {
		page = 1
	}
	start := (page - 1) * f.PageSize
	end := min(start+f.PageSize, len(all))
	if start > len(all) {
		start = end
	}
	els := all[start:end]
	resp := map[string]any{
		"_type": "WorkPackageCollection", "total": len(all), "count": len(els), "pageSize": f.PageSize, "offset": page,
		"_embedded": map[string]any{"elements": els},
	}
	links := map[string]any{"self": map[string]string{"href": r.URL.RequestURI()}}
	if end < len(all) {
		links["nextByOffset"] = map[string]string{"href": fmt.Sprintf("/api/v3/projects/7/work_packages?offset=%d&pageSize=%d", page+1, f.PageSize)}
	}
	resp["_links"] = links
	json.NewEncoder(w).Encode(resp)
}

// Requested reports whether a request path containing substr was served.
func (f *Fake) Requested(substr string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, p := range f.paths {
		if strings.Contains(p, substr) {
			return true
		}
	}
	return false
}

// Now is the fixed "current time" the fixtures are designed for.
func Now() time.Time { return time.Date(2026, 11, 27, 12, 0, 0, 0, time.UTC) }

// testdataDir locates openproject/testdata independent of the test's working directory.
func testdataDir() string {
	_, file, _, _ := runtime.Caller(0)
	return filepath.Join(filepath.Dir(file), "..", "testdata")
}

// lastID returns the numeric last path segment of an API href ("/api/v3/statuses/7" → 7).
func lastID(href string) int64 {
	i := strings.LastIndex(href, "/")
	id, _ := strconv.ParseInt(href[i+1:], 10, 64)
	return id
}

package app

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
)

func TestSPAHandler(t *testing.T) {
	index := `<!doctype html><html><head><script type="module" crossorigin src="/assets/index-AbC123.js"></script></head></html>`
	dist := fstest.MapFS{
		"index.html":             {Data: []byte(index)},
		"assets/index-AbC123.js": {Data: []byte("console.log(1)")},
		"theme-init.js":          {Data: []byte("/* theme */")},
	}
	h, build := spaHandler(dist)
	if build != "index-AbC123.js" {
		t.Fatalf("build = %q, want the entry script", build)
	}
	get := func(path, etag string) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest("GET", path, nil)
		if etag != "" {
			r.Header.Set("If-None-Match", etag)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}

	// hashed assets: cached for good
	w := get("/assets/index-AbC123.js", "")
	if w.Code != 200 || !strings.Contains(w.Header().Get("Cache-Control"), "immutable") {
		t.Fatalf("asset: %d %q", w.Code, w.Header().Get("Cache-Control"))
	}
	// a chunk of an older build is gone: 404, never index.html
	w = get("/assets/RoadmapPage-Old999.js", "")
	if w.Code != 404 || strings.Contains(w.Body.String(), "<html") {
		t.Fatalf("missing asset: %d %q", w.Code, w.Body.String())
	}
	if cc := w.Header().Get("Cache-Control"); cc != "no-store" {
		t.Fatalf("missing asset: Cache-Control %q", cc)
	}
	// HEAD / (the frontend asks which build the server ships): headers, the build name, no body
	w = httptest.NewRecorder()
	withBuild(build, h).ServeHTTP(w, httptest.NewRequest("HEAD", "/", nil))
	if w.Code != 200 || w.Body.Len() != 0 || w.Header().Get(BuildHeader) != "index-AbC123.js" {
		t.Fatalf("HEAD /: %d %q %d bytes", w.Code, w.Header().Get(BuildHeader), w.Body.Len())
	}
	w = httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("HEAD", "/p/WEB/board", nil))
	if w.Code != 200 || w.Body.Len() != 0 || !strings.HasPrefix(w.Header().Get("Content-Type"), "text/html") {
		t.Fatalf("HEAD: %d %q %d bytes", w.Code, w.Header().Get("Content-Type"), w.Body.Len())
	}

	// the app's own paths get index.html, revalidated cheaply via its ETag
	for _, path := range []string{"/", "/p/WEB/board", "/i/WEB-1"} {
		w = get(path, "")
		if w.Code != 200 || w.Body.String() != index || w.Header().Get("Cache-Control") != "no-cache" {
			t.Fatalf("%s: %d %q %q", path, w.Code, w.Header().Get("Cache-Control"), w.Body.String())
		}
		if ct := w.Header().Get("Content-Type"); !strings.HasPrefix(ct, "text/html") {
			t.Fatalf("%s: content type %q", path, ct)
		}
		tag := w.Header().Get("ETag")
		if tag == "" {
			t.Fatalf("%s: no ETag", path)
		}
		if w = get(path, tag); w.Code != http.StatusNotModified {
			t.Fatalf("%s with If-None-Match: %d, want 304", path, w.Code)
		}
	}
	w = get("/theme-init.js", "")
	if w.Code != 200 || w.Header().Get("Cache-Control") != "no-cache" || w.Header().Get("ETag") == "" {
		t.Fatalf("theme-init.js: %d %q %q", w.Code, w.Header().Get("Cache-Control"), w.Header().Get("ETag"))
	}
	if w = get("/theme-init.js", w.Header().Get("ETag")); w.Code != http.StatusNotModified {
		t.Fatalf("theme-init.js with If-None-Match: %d", w.Code)
	}

	// without a build: no build name, a hint instead of the app
	h, build = spaHandler(fstest.MapFS{})
	if build != "" {
		t.Fatalf("empty dist: build %q", build)
	}
	w = httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "/p/WEB/board", nil))
	if w.Code != 404 {
		t.Fatalf("empty dist: %d", w.Code)
	}
}

func TestBuildHeaderOnAPIResponses(t *testing.T) {
	inner := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(204) })
	w := httptest.NewRecorder()
	withBuild("index-AbC123.js", inner).ServeHTTP(w, httptest.NewRequest("GET", "/api/me", nil))
	if got := w.Header().Get(BuildHeader); got != "index-AbC123.js" {
		t.Fatalf("%s = %q", BuildHeader, got)
	}
	// no build embedded (tests, `go run` without `make web`): no header, so the frontend never offers a reload
	w = httptest.NewRecorder()
	withBuild("", inner).ServeHTTP(w, httptest.NewRequest("GET", "/api/me", nil))
	if got := w.Header().Get(BuildHeader); got != "" {
		t.Fatalf("%s without a build = %q", BuildHeader, got)
	}
}

package app

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"io/fs"
	"kanban/web"
	"log"
	"net/http"
	"path"
	"regexp"
	"strings"
	"time"
)

// BuildHeader names the frontend build the server ships (its entry script, e.g. index-sYMVogcH.js).
// The frontend compares it with the build it runs: a tab opened before a deploy then offers a reload.
// It reveals nothing index.html doesn't show anyway.
const BuildHeader = "X-Kanban-Build"

// webDist is the embedded React build.
func webDist() fs.FS {
	dist, err := fs.Sub(web.Dist, "dist")
	if err != nil {
		log.Fatalf("embedded web: %v", err)
	}
	return dist
}

// entryScript finds the build's entry script in index.html (Vite: <script type="module" … src="/assets/…">).
var entryScript = regexp.MustCompile(`<script[^>]*type="module"[^>]*src="/assets/([^"]+)"`)

// spaHandler serves the React build and falls back to index.html for the app's own paths. It returns the
// build's name ("" without a build, see BuildHeader).
//
// Caching: files under assets/ carry a content hash in their name and are cached for good. Everything else
// (index.html, manifest icons, theme-init.js) is revalidated on every load, cheaply thanks to its ETag. A
// missing assets/ file is a 404, not index.html: a tab still running an older build asks for chunks that
// no longer exist, and HTML under an /assets/ address would be wrong (and, without no-store, cacheable).
func spaHandler(dist fs.FS) (http.Handler, string) {
	etags := map[string]string{}
	_ = fs.WalkDir(dist, ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		b, err := fs.ReadFile(dist, p)
		if err != nil {
			return nil
		}
		sum := sha256.Sum256(b)
		etags[p] = `"` + hex.EncodeToString(sum[:8]) + `"`
		return nil
	})
	idx, idxErr := fs.ReadFile(dist, "index.html")
	build := ""
	if m := entryScript.FindSubmatch(idx); m != nil {
		build = string(m[1])
	}
	fileServer := http.FileServer(http.FS(dist))
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
		if p == "" {
			p = "index.html"
		}
		if tag, ok := etags[p]; ok {
			if strings.HasPrefix(p, "assets/") {
				w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
			} else {
				w.Header().Set("Cache-Control", "no-cache")
			}
			w.Header().Set("ETag", tag) // http.FileServer answers If-None-Match with 304
			fileServer.ServeHTTP(w, r)
			return
		}
		if strings.HasPrefix(p, "assets/") {
			w.Header().Set("Cache-Control", "no-store") // a CDN must not keep it after a redeploy brings the file back
			http.NotFound(w, r)
			return
		}
		if idxErr != nil {
			http.Error(w, "frontend not built", 404)
			return
		}
		w.Header().Set("Cache-Control", "no-cache")
		w.Header().Set("ETag", etags["index.html"])
		http.ServeContent(w, r, "index.html", time.Time{}, bytes.NewReader(idx))
	})
	return h, build
}

// withBuild names the shipped frontend build on every response (see BuildHeader).
func withBuild(build string, next http.Handler) http.Handler {
	if build == "" {
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set(BuildHeader, build)
		next.ServeHTTP(w, r)
	})
}

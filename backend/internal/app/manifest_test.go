package app

import (
	"encoding/json"
	"io"
	"net/http"
	"testing"
)

// The web app manifest lets phones add the app to the home screen; it is public (the
// browser fetches it without cookies) and follows the configured app name.
func TestWebAppManifest(t *testing.T) {
	f := newFixture(t)
	get := func() (http.Header, map[string]any) {
		t.Helper()
		res, err := http.Get(f.srv.URL + "/manifest.webmanifest")
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		b, _ := io.ReadAll(res.Body)
		if res.StatusCode != 200 {
			t.Fatalf("manifest: %d %s", res.StatusCode, b)
		}
		var m map[string]any
		if err := json.Unmarshal(b, &m); err != nil {
			t.Fatalf("manifest is not JSON: %s", b)
		}
		return res.Header, m
	}
	h, m := get()
	if h.Get("Content-Type") != "application/manifest+json" || m["display"] != "standalone" || m["start_url"] != "/" {
		t.Fatalf("manifest %v %v", h, m)
	}
	icons, _ := m["icons"].([]any)
	purposes := map[string]bool{}
	for _, raw := range icons {
		ic := raw.(map[string]any)
		purposes[ic["sizes"].(string)+" "+ic["purpose"].(string)] = true
	}
	if !purposes["192x192 any"] || !purposes["512x512 any"] || !purposes["512x512 maskable"] {
		t.Fatalf("icons %v", icons)
	}
	f.admin.must("PUT", "/api/admin/theme", map[string]any{"app_name": "Büro-Board für alle"}, 200, nil)
	_, m = get()
	if m["name"] != "Büro-Board für alle" || m["short_name"] != "Büro-Board f" {
		t.Fatalf("names %q / %q", m["name"], m["short_name"])
	}
}

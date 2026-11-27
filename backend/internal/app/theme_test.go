package app

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"io"
	"kanban/internal/settings"
	"net/http"
	"strings"
	"testing"
)

func pngBytes(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	img.Set(0, 0, color.RGBA{R: 255, A: 255})
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestThemeDefaultsAndPublicRead(t *testing.T) {
	f := newFixture(t)
	anon := f.client()
	var th settings.Theme
	anon.must("GET", "/api/theme", nil, 200, &th)
	if th.AppName != "Kanban" || th.Accent != "" || th.LogoURL != nil || th.DefaultAppName != "Kanban" {
		t.Fatalf("unexpected default theme: %+v", th)
	}
	// logo 404 when none uploaded
	if st, _ := anon.do("GET", "/api/theme/logo", nil); st != 404 {
		t.Fatalf("logo without upload: %d", st)
	}
}

func TestThemeUpdateAuthzAndValidation(t *testing.T) {
	f := newFixture(t)
	body := map[string]any{"app_name": "Acme Board", "accent": "#0F766E"}
	for name, c := range map[string]*client{"owner": f.owner, "member": f.member, "viewer": f.viewer, "outsider": f.outsider} {
		if st, _ := c.do("PUT", "/api/admin/theme", body); st != 403 {
			t.Errorf("%s: PUT theme = %d, want 403", name, st)
		}
	}
	if st, _ := f.client().do("PUT", "/api/admin/theme", body); st != 401 {
		t.Errorf("anonymous PUT theme = %d, want 401", st)
	}

	var th settings.Theme
	f.admin.must("PUT", "/api/admin/theme", body, 200, &th)
	if th.AppName != "Acme Board" || th.Accent != "#0f766e" {
		t.Fatalf("theme not stored/normalised: %+v", th)
	}
	v1 := th.Version

	// app name shows up in /api/me and /api/setup
	var me struct {
		AppName string `json:"app_name"`
	}
	f.member.must("GET", "/api/me", nil, 200, &me)
	if me.AppName != "Acme Board" {
		t.Fatalf("/api/me app_name = %q", me.AppName)
	}

	for _, bad := range []string{"red", "#12345", "#1234567", "#xyzxyz", "javascript:alert(1)"} {
		st, data := f.admin.do("PUT", "/api/admin/theme", map[string]any{"accent": bad})
		if st != 400 || errCode(data) != "invalid_color" {
			t.Errorf("accent %q: %d %s", bad, st, data)
		}
	}

	// control characters stripped, length capped
	f.admin.must("PUT", "/api/admin/theme", map[string]any{"app_name": "Evil\r\nHeader" + strings.Repeat("x", 100)}, 200, &th)
	if strings.ContainsAny(th.AppName, "\r\n") || len([]rune(th.AppName)) > settings.MaxAppNameRunes {
		t.Fatalf("app name not cleaned: %q", th.AppName)
	}
	if th.Version == v1 {
		t.Fatal("version not bumped")
	}

	// empty values reset to defaults
	f.admin.must("PUT", "/api/admin/theme", map[string]any{"app_name": "", "accent": ""}, 200, &th)
	if th.AppName != "Kanban" || th.Accent != "" {
		t.Fatalf("reset failed: %+v", th)
	}
	if st, _ := f.admin.do("PUT", "/api/admin/theme", map[string]any{}); st != 400 {
		t.Fatalf("empty body = %d, want 400", st)
	}
}

func TestThemeLogoUpload(t *testing.T) {
	f := newFixture(t)
	logo := pngBytes(t, 64, 32)

	// only admins
	if st, _ := f.owner.upload("/api/admin/theme/logo", map[string][]byte{"logo.png": logo}); st != 403 {
		t.Fatalf("owner upload = %d, want 403", st)
	}

	// type detection by content: SVG / HTML / text rejected even with an image file name
	for name, content := range map[string][]byte{
		"logo.svg":  []byte(`<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`),
		"logo.png":  []byte(`<html><script>alert(1)</script></html>`),
		"logo.gif":  []byte("GIF89a\x01\x00\x01\x00\x00\x00\x00;"),
		"empty.png": {},
	} {
		st, data := f.admin.upload("/api/admin/theme/logo", map[string][]byte{name: content})
		if st != 400 {
			t.Errorf("%s: %d %s, want 400", name, st, data)
		}
	}

	// size limit (1 MB) and dimension limit
	big := append(pngBytes(t, 8, 8), bytes.Repeat([]byte{0}, settings.MaxLogoBytes)...)
	if st, _ := f.admin.upload("/api/admin/theme/logo", map[string][]byte{"big.png": big}); st != 413 {
		t.Errorf("oversized logo = %d, want 413", st)
	}
	if st, data := f.admin.upload("/api/admin/theme/logo", map[string][]byte{"huge.png": pngBytes(t, settings.MaxLogoDimension+1, 1)}); st != 400 || errCode(data) != "invalid_image" {
		t.Errorf("too wide logo = %d %s", st, data)
	}

	// valid upload
	st, data := f.admin.upload("/api/admin/theme/logo", map[string][]byte{"logo.png": logo})
	if st != 200 {
		t.Fatalf("upload: %d %s", st, data)
	}
	var th settings.Theme
	mustJSON(t, data, &th)
	if th.LogoURL == nil || !strings.Contains(*th.LogoURL, "v="+th.Version) {
		t.Fatalf("logo_url missing/unversioned: %+v", th)
	}

	// public, typed, sandboxed, cacheable with the current version
	res := f.client().raw("GET", *th.LogoURL, nil, "")
	body, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if res.StatusCode != 200 || !bytes.Equal(body, logo) {
		t.Fatalf("logo GET: %d (%d bytes)", res.StatusCode, len(body))
	}
	h := res.Header
	if h.Get("Content-Type") != "image/png" || h.Get("X-Content-Type-Options") != "nosniff" ||
		!strings.Contains(h.Get("Content-Security-Policy"), "sandbox") || !strings.Contains(h.Get("Cache-Control"), "immutable") {
		t.Fatalf("logo headers: %v", h)
	}
	// stale version → not immutable
	res = f.client().raw("GET", "/api/theme/logo?v=old", nil, "")
	res.Body.Close()
	if strings.Contains(res.Header.Get("Cache-Control"), "immutable") {
		t.Fatal("stale version must not be cached immutably")
	}

	// delete
	if st, _ := f.member.do("DELETE", "/api/admin/theme/logo", nil); st != 403 {
		t.Fatalf("member delete = %d", st)
	}
	f.admin.must("DELETE", "/api/admin/theme/logo", nil, 200, &th)
	if th.LogoURL != nil {
		t.Fatal("logo still referenced after delete")
	}
	if st, _ := f.client().do("GET", "/api/theme/logo", nil); st != http.StatusNotFound {
		t.Fatalf("logo after delete = %d", st)
	}
}

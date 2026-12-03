package settings

import (
	"crypto/tls"
	"kanban/internal/blob"
	"kanban/internal/store/storetest"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
)

func urlService(t *testing.T, main string, extra ...string) *Service {
	t.Helper()
	svc := New(Config{Port: "8080"}, storetest.Open(t), blob.NewMemory())
	if err := Set(svc.DB, KeyAppURL, main); err != nil {
		t.Fatal(err)
	}
	list := ""
	for _, u := range extra {
		list += u + "\n"
	}
	if err := Set(svc.DB, keyExtraURLs, list); err != nil {
		t.Fatal(err)
	}
	return svc
}

func TestNormalizeOrigin(t *testing.T) {
	for in, want := range map[string]string{
		"HTTPS://Board.Example.com/": "https://board.example.com",
		"https://x.example:443":      "https://x.example",
		"http://x.example:80":        "http://x.example",
		"http://x.example:443":       "http://x.example:443", // not the scheme's default port
		"https://x.example:80":       "https://x.example:80",
		"http://[::1]:8090":          "http://[::1]:8090",
	} {
		if got, err := NormalizeOrigin(in); err != nil || got != want {
			t.Errorf("NormalizeOrigin(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	for _, bad := range []string{"", "x.example", "ftp://x.example", "https://u:p@x.example", "https://x.example/a", "https://x.example?q", "javascript:alert(1)"} {
		if _, err := NormalizeOrigin(bad); err == nil {
			t.Errorf("NormalizeOrigin(%q) accepted", bad)
		}
	}
}

func TestPublicURLsAndProjectURL(t *testing.T) {
	svc := urlService(t, "https://kanban.example.com", "https://support.example.org", "https://kanban.example.com")
	if got := svc.PublicURLs(); !slices.Equal(got, []string{"https://kanban.example.com", "https://support.example.org"}) {
		t.Fatalf("PublicURLs = %v (main first, no duplicate)", got)
	}
	for stored, want := range map[string]string{
		"":                            "https://kanban.example.com",
		"https://support.example.org": "https://support.example.org",
		"https://gone.example.org":    "https://kanban.example.com", // removed by the admin
	} {
		if got := svc.ProjectURL(stored); got != want {
			t.Errorf("ProjectURL(%q) = %q, want %q", stored, got, want)
		}
	}
}

func TestRequestURL(t *testing.T) {
	svc := urlService(t, "http://kanban.test", "https://support.example.org", "http://intern.example.net:8080", "http://[::1]:8090")
	cases := []struct {
		host, forwarded string
		trust           bool
		want            string
	}{
		{"support.example.org", "", false, "https://support.example.org"},
		{"SUPPORT.Example.org:443", "", false, "https://support.example.org"},
		{"support.example.org:80", "", false, "http://kanban.test"}, // not https's default port
		{"kanban.test:80", "", false, "http://kanban.test"},
		{"intern.example.net:8080", "", false, "http://intern.example.net:8080"},
		{"intern.example.net", "", false, "http://kanban.test"},
		{"[::1]:8090", "", false, "http://[::1]:8090"},
		{"evil.example", "", false, "http://kanban.test"},
		{"", "", false, "http://kanban.test"},
		{"kanban.test", "support.example.org", false, "http://kanban.test"}, // header ignored without a trusted proxy
		{"kanban.test", "support.example.org", true, "https://support.example.org"},
		{"kanban.test", " evil.example , support.example.org ", true, "https://support.example.org"}, // the proxy's (last) entry
		{"support.example.org", "evil.example", true, "http://kanban.test"},
	}
	for _, c := range cases {
		r := httptest.NewRequest("GET", "/", nil)
		r.Host = c.host
		if c.forwarded != "" {
			r.Header.Set("X-Forwarded-Host", c.forwarded)
		}
		svc.ForceTrustProxy(c.trust)
		if got := svc.RequestURL(r); got != c.want {
			t.Errorf("host %q forwarded %q trust %v: %q, want %q", c.host, c.forwarded, c.trust, got, c.want)
		}
	}
	svc.ForceTrustProxy(false)
	if got := svc.RequestURL(nil); got != "http://kanban.test" {
		t.Errorf("no request: %q", got)
	}
}

func TestCookieSecure(t *testing.T) {
	svc := urlService(t, "http://kanban.test", "https://support.example.org")
	req := func(host string) *http.Request {
		r := httptest.NewRequest("GET", "/", nil)
		r.Host = host
		return r
	}
	if svc.CookieSecure(req("kanban.test")) || !svc.CookieSecure(req("support.example.org")) {
		t.Fatal("Secure follows the request's address")
	}
	tlsReq := req("kanban.test")
	tlsReq.TLS = &tls.ConnectionState{}
	if !svc.CookieSecure(tlsReq) {
		t.Error("a TLS request gets Secure cookies")
	}
	proto := req("kanban.test")
	proto.Header.Set("X-Forwarded-Proto", "https")
	if svc.CookieSecure(proto) {
		t.Error("X-Forwarded-Proto honoured without a trusted proxy")
	}
	svc.ForceTrustProxy(true)
	if !svc.CookieSecure(proto) {
		t.Error("X-Forwarded-Proto: https behind a trusted proxy")
	}
}

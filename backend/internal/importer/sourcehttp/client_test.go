package sourcehttp

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func mustURL(t *testing.T, s string) *url.URL {
	t.Helper()
	u, err := url.Parse(s)
	if err != nil {
		t.Fatal(err)
	}
	return u
}

// newTestClient builds a client whose sleeps are recorded instead of waited.
func newTestClient(t *testing.T, base string, mod func(*Options)) (*Client, *[]time.Duration) {
	t.Helper()
	var waits []time.Duration
	o := Options{
		BaseURL: mustURL(t, base),
		Auth:    "Bearer secret-token",
		Sleep: func(ctx context.Context, d time.Duration) error {
			waits = append(waits, d)
			return ctx.Err()
		},
	}
	if mod != nil {
		mod(&o)
	}
	c, err := New(o)
	if err != nil {
		t.Fatal(err)
	}
	return c, &waits
}

func TestNewValidatesBaseURL(t *testing.T) {
	for _, s := range []string{"ftp://x", "https://", "https://user:pw@x", "/relative"} {
		if _, err := New(Options{BaseURL: mustURL(t, s)}); err == nil {
			t.Errorf("base %q accepted", s)
		}
	}
	if _, err := New(Options{}); err == nil {
		t.Error("nil base accepted")
	}
}

func TestURLKeepsPrefixAndQuery(t *testing.T) {
	c, _ := newTestClient(t, "https://op.example.com/openproject/?x=1#f", nil)
	u := c.URL("/api/v3/projects", url.Values{"pageSize": {"100"}})
	if got := u.String(); got != "https://op.example.com/openproject/api/v3/projects?pageSize=100" {
		t.Errorf("URL = %s", got)
	}
	r, err := c.Resolve("/openproject/api/v3/users/5")
	if err != nil || r.String() != "https://op.example.com/openproject/api/v3/users/5" {
		t.Errorf("Resolve = %v %v", r, err)
	}
}

func TestRetryHonoursRetryAfterAndCap(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch calls.Add(1) {
		case 1:
			w.Header().Set("Retry-After", "7")
			w.WriteHeader(http.StatusServiceUnavailable)
		case 2:
			w.Header().Set("Retry-After", "9999")
			w.WriteHeader(http.StatusTooManyRequests)
		case 3:
			w.WriteHeader(http.StatusBadGateway) // no Retry-After → exponential backoff
		default:
			io.WriteString(w, `{"ok":true}`)
		}
	}))
	defer srv.Close()
	c, waits := newTestClient(t, srv.URL, func(o *Options) { o.MaxRetryAfter = time.Minute })
	var out struct{ OK bool }
	if err := c.GetJSON(context.Background(), c.URL("/x", nil), &out); err != nil || !out.OK {
		t.Fatalf("GetJSON: %v %+v", err, out)
	}
	want := []time.Duration{7 * time.Second, time.Minute, 4 * time.Second}
	if len(*waits) != len(want) {
		t.Fatalf("waits %v, want %v", *waits, want)
	}
	for i := range want {
		if (*waits)[i] != want[i] {
			t.Errorf("wait %d = %v, want %v", i, (*waits)[i], want[i])
		}
	}
}

func TestRetryGivesUpAndReturnsStatus(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusServiceUnavailable)
		io.WriteString(w, `{"message":"down"}`)
	}))
	defer srv.Close()
	c, _ := newTestClient(t, srv.URL, func(o *Options) { o.MaxAttempts = 3 })
	err := c.GetJSON(context.Background(), c.URL("/x", url.Values{"jql": {"secret jql"}}), &struct{}{})
	var se *StatusError
	if !errors.As(err, &se) || se.Status != 503 || !strings.Contains(string(se.Body), "down") {
		t.Fatalf("err = %v", err)
	}
	if calls.Load() != 3 {
		t.Errorf("calls = %d, want 3", calls.Load())
	}
	if strings.Contains(err.Error(), "jql") {
		t.Errorf("query leaked into error: %v", err)
	}
	// non-retryable statuses are returned immediately
	calls.Store(0)
	srv2 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srv2.Close()
	c2, _ := newTestClient(t, srv2.URL, nil)
	if err := c2.GetJSON(context.Background(), c2.URL("/x", nil), &struct{}{}); !errors.As(err, &se) || se.Status != 404 || calls.Load() != 1 {
		t.Errorf("404: err=%v calls=%d", err, calls.Load())
	}
}

func TestRetryDelay(t *testing.T) {
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	cases := []struct {
		attempt int
		after   string
		want    time.Duration
	}{
		{0, "", time.Second},
		{3, "", 8 * time.Second},
		{10, "", 30 * time.Second}, // backoff cap
		{0, "5", 5 * time.Second},
		{0, "999", 2 * time.Minute}, // Retry-After cap
		{0, now.Add(40 * time.Second).Format(http.TimeFormat), 40 * time.Second},
		{0, now.Add(-time.Minute).Format(http.TimeFormat), 0},
		{2, "garbage", 4 * time.Second},
	}
	for _, c := range cases {
		if got := RetryDelay(c.attempt, c.after, time.Second, 30*time.Second, 2*time.Minute, now); got != c.want {
			t.Errorf("RetryDelay(%d, %q) = %v, want %v", c.attempt, c.after, got, c.want)
		}
	}
}

func TestCredentialsOnlyForBaseHost(t *testing.T) {
	var foreignAuth atomic.Value
	foreign := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		foreignAuth.Store(r.Header.Get("Authorization"))
		io.WriteString(w, "file")
	}))
	defer foreign.Close()
	var baseAuth atomic.Value
	base := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		baseAuth.Store(r.Header.Get("Authorization"))
		http.Redirect(w, r, foreign.URL+"/file?signature=abc", http.StatusFound)
	}))
	defer base.Close()

	// default policy: the cross-host redirect is refused, without retries
	c, waits := newTestClient(t, base.URL, nil)
	_, err := c.Open(context.Background(), c.URL("/a", nil), nil)
	if !errors.Is(err, ErrRedirectRefused) || len(*waits) != 0 {
		t.Fatalf("refused redirect: err=%v waits=%v", err, *waits)
	}
	if strings.Contains(err.Error(), "signature") {
		t.Errorf("signed URL leaked: %v", err)
	}
	if v, _ := baseAuth.Load().(string); v != "Bearer secret-token" {
		t.Errorf("base host did not get credentials: %q", v)
	}
	if v, _ := foreignAuth.Load().(string); v != "" {
		t.Errorf("credentials sent to foreign host: %q", v)
	}

	// explicit policy: followed, but without the Authorization header
	c2, _ := newTestClient(t, base.URL, func(o *Options) { o.ForeignRedirects = AllowAnyHost })
	rc, err := c2.Open(context.Background(), c2.URL("/a", nil), nil)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(rc)
	rc.Close()
	if string(b) != "file" {
		t.Errorf("body %q", b)
	}
	if v, _ := foreignAuth.Load().(string); v != "" {
		t.Errorf("credentials forwarded on redirect: %q", v)
	}

	// a direct request to a foreign host never carries credentials
	rc, err = c2.Open(context.Background(), mustURL(t, foreign.URL+"/direct"), nil)
	if err != nil {
		t.Fatal(err)
	}
	rc.Close()
	if v, _ := foreignAuth.Load().(string); v != "" {
		t.Errorf("credentials sent directly to foreign host: %q", v)
	}
}

func TestUnsafeURLsRefused(t *testing.T) {
	c, _ := newTestClient(t, "https://jira.example.com", nil)
	for _, s := range []string{
		"file:///etc/passwd",
		"gopher://x/",
		"http://169.254.169.254/latest/meta-data/",
		"http://[fe80::1]/",
		"http://metadata.google.internal/computeMetadata/v1/",
		"https://user:pw@jira.example.com/x",
	} {
		if _, err := c.Do(context.Background(), mustURL(t, s)); !errors.Is(err, ErrUnsafeURL) {
			t.Errorf("%s: err = %v, want ErrUnsafeURL", s, err)
		}
	}
	if _, err := c.Resolve("javascript:alert(1)"); !errors.Is(err, ErrUnsafeURL) {
		t.Errorf("Resolve javascript: err = %v", err)
	}
	// redirects into the metadata range are refused as well
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "http://169.254.169.254/", http.StatusFound)
	}))
	defer srv.Close()
	c2, _ := newTestClient(t, srv.URL, func(o *Options) { o.ForeignRedirects = AllowAnyHost })
	if _, err := c2.Do(context.Background(), c2.URL("/", nil)); !errors.Is(err, ErrUnsafeURL) {
		t.Errorf("metadata redirect: err = %v", err)
	}
}

func TestSizeLimit(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `{"data":"`+strings.Repeat("x", 2048)+`"}`)
	}))
	defer srv.Close()
	c, _ := newTestClient(t, srv.URL, func(o *Options) { o.MaxBodyBytes = 1024 })
	if err := c.GetJSON(context.Background(), c.URL("/", nil), &struct{ Data string }{}); !errors.Is(err, ErrTooLarge) {
		t.Errorf("err = %v, want ErrTooLarge", err)
	}
}

func TestCancellation(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer srv.Close()
	ctx, cancel := context.WithCancel(context.Background())
	c, _ := newTestClient(t, srv.URL, func(o *Options) {
		o.Sleep = func(context.Context, time.Duration) error { cancel(); return context.Canceled }
	})
	if _, err := c.Do(ctx, c.URL("/", nil)); !errors.Is(err, context.Canceled) {
		t.Errorf("err = %v, want context.Canceled", err)
	}
	// SleepContext returns early
	ctx2, cancel2 := context.WithCancel(context.Background())
	cancel2()
	start := time.Now()
	if err := SleepContext(ctx2, time.Hour); !errors.Is(err, context.Canceled) || time.Since(start) > time.Second {
		t.Errorf("SleepContext: %v after %v", err, time.Since(start))
	}
}

func TestOpenCallsCancel(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/missing" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		io.WriteString(w, "ok")
	}))
	defer srv.Close()
	c, _ := newTestClient(t, srv.URL, nil)
	var cancelled atomic.Int32
	rc, err := c.Open(context.Background(), c.URL("/ok", nil), func() { cancelled.Add(1) })
	if err != nil {
		t.Fatal(err)
	}
	rc.Close()
	if _, err := c.Open(context.Background(), c.URL("/missing", nil), func() { cancelled.Add(1) }); err == nil {
		t.Error("404 must fail")
	}
	if cancelled.Load() != 2 {
		t.Errorf("cancel called %d times, want 2", cancelled.Load())
	}
}

func TestIsMetadataHost(t *testing.T) {
	for h, want := range map[string]bool{
		"169.254.169.254": true, "fe80::1": true, "[fe80::1]": true, "0.0.0.0": true,
		"metadata.google.internal": true, "METADATA.GOOGLE.INTERNAL.": true,
		"10.0.0.5": false, "127.0.0.1": false, "jira.example.com": false, "s3.amazonaws.com": false,
	} {
		if got := IsMetadataHost(h); got != want {
			t.Errorf("IsMetadataHost(%q) = %v, want %v", h, got, want)
		}
	}
}

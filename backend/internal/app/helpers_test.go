package app

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"kanban/internal/auth"
	"kanban/internal/domain"
	"kanban/internal/settings"
	"kanban/internal/store"
	"log"
	"mime/multipart"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"golang.org/x/crypto/bcrypt"
)

const testPassword = "password123"

// tenv is one isolated app instance with its own SQLite DB and data dir.
type tenv struct {
	t   *testing.T
	app *App
	srv *httptest.Server
}

func newEnv(t *testing.T, mods ...func(*settings.Config)) *tenv {
	t.Helper()
	dir := t.TempDir()
	cfg := settings.Config{
		DataDir:      dir,
		AppURL:       "http://kanban.test",
		AppName:      "Kanban",
		MaxUploadMB:  1,
		SMTPPort:     25,
		SMTPSecurity: "none",
	}
	for _, m := range mods {
		m(&cfg)
	}
	if err := os.MkdirAll(filepath.Join(dir, "attachments"), 0o755); err != nil {
		t.Fatal(err)
	}
	db, err := store.Open(filepath.Join(dir, "kanban.db"))
	if err != nil {
		t.Fatalf("openDB: %v", err)
	}
	app := newApp(cfg, db)
	srv := httptest.NewServer(app.routes())
	t.Cleanup(func() {
		app.hub.CloseAll()
		srv.Close()
		db.Close()
	})
	return &tenv{t: t, app: app, srv: srv}
}

type client struct {
	e      *tenv
	hc     *http.Client
	csrf   bool
	bearer string // API token; when set, no cookie/CSRF header is needed
	host   string // Host header (another public address); "" = the test server's
}

// bearerClient authenticates with an API token only (no cookies, no X-Requested-With).
func (e *tenv) bearerClient(token string) *client {
	return &client{e: e, hc: &http.Client{}, bearer: token}
}

func (e *tenv) client() *client {
	jar, _ := cookiejar.New(nil)
	return &client{e: e, hc: &http.Client{Jar: jar}, csrf: true}
}

func (c *client) raw(method, path string, body io.Reader, contentType string) *http.Response {
	c.e.t.Helper()
	req, err := http.NewRequest(method, c.e.srv.URL+path, body)
	if err != nil {
		c.e.t.Fatal(err)
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	if c.host != "" {
		req.Host = c.host
	}
	if c.csrf {
		req.Header.Set("X-Requested-With", "test")
	}
	if c.bearer != "" {
		req.Header.Set("Authorization", "Bearer "+c.bearer)
	}
	res, err := c.hc.Do(req)
	if err != nil {
		c.e.t.Fatalf("%s %s: %v", method, path, err)
	}
	return res
}

// do sends a JSON request (body may be nil) and returns status and body.
func (c *client) do(method, path string, body any) (int, []byte) {
	c.e.t.Helper()
	var r io.Reader
	ct := ""
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			c.e.t.Fatal(err)
		}
		r = bytes.NewReader(b)
		ct = "application/json"
	}
	res := c.raw(method, path, r, ct)
	defer res.Body.Close()
	data, _ := io.ReadAll(res.Body)
	return res.StatusCode, data
}

// must sends a request, asserts the status and decodes the response into out (if non-nil).
func (c *client) must(method, path string, body any, want int, out any) {
	c.e.t.Helper()
	st, data := c.do(method, path, body)
	if st != want {
		c.e.t.Fatalf("%s %s: status %d, want %d; body: %s", method, path, st, want, data)
	}
	if out != nil {
		if err := json.Unmarshal(data, out); err != nil {
			c.e.t.Fatalf("%s %s: decode: %v; body: %s", method, path, err, data)
		}
	}
}

// errCode returns the "error" field of a JSON error response.
func errCode(data []byte) string {
	var e struct {
		Error string `json:"error"`
	}
	_ = json.Unmarshal(data, &e)
	return e.Error
}

func (c *client) upload(path string, files map[string][]byte) (int, []byte) {
	c.e.t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	for name, content := range files {
		fw, err := mw.CreateFormFile("file", name)
		if err != nil {
			c.e.t.Fatal(err)
		}
		fw.Write(content)
	}
	mw.Close()
	res := c.raw("POST", path, &buf, mw.FormDataContentType())
	defer res.Body.Close()
	data, _ := io.ReadAll(res.Body)
	return res.StatusCode, data
}

func (e *tenv) login(login, password string) *client {
	e.t.Helper()
	c := e.client()
	c.must("POST", "/api/auth/login", map[string]string{"login": login, "password": password}, 200, nil)
	return c
}

// ---------- fixture: one project "WEB" with a user per role ----------

type fixture struct {
	*tenv
	admin, owner, member, viewer, outsider *client
	uid                                    map[string]int64 // username → id
	pid                                    int64
	lanes                                  []domain.Lane // To Do, In Progress, Review, Done
}

type projectData struct {
	Project domain.Project     `json:"project"`
	Lanes   []domain.Lane      `json:"lanes"`
	Members []domain.Member    `json:"members"`
	Sprints []*domain.Sprint   `json:"sprints"`
	Labels  []domain.Label     `json:"labels"`
	Types   []domain.IssueType `json:"issue_types"`
}

func newFixture(t *testing.T, mods ...func(*settings.Config)) *fixture {
	t.Helper()
	e := newEnv(t, mods...)
	f := &fixture{tenv: e, uid: map[string]int64{}}
	f.admin = e.client()
	f.admin.must("POST", "/api/setup", map[string]any{
		"email": "admin@example.com", "username": "admin", "name": "Admin", "password": testPassword,
		"lang": "en", "project_key": "WEB", "project_name": "Website",
	}, 201, nil)
	var pd projectData
	f.admin.must("GET", "/api/projects/WEB", nil, 200, &pd)
	f.pid = pd.Project.ID
	f.lanes = pd.Lanes
	f.uid["admin"] = pd.Members[0].UserID

	for _, u := range []struct{ name, role string }{{"ollie", "owner"}, {"mia", "member"}, {"vic", "viewer"}, {"otto", ""}} {
		f.uid[u.name] = f.createUser(u.name, u.role)
	}
	f.owner = e.login("ollie", testPassword)
	f.member = e.login("mia", testPassword)
	f.viewer = e.login("vic", testPassword)
	f.outsider = e.login("otto", testPassword)
	return f
}

// createUser creates a user via the admin API; role "" means no project access.
func (f *fixture) createUser(username, role string) int64 {
	f.t.Helper()
	body := map[string]any{
		"email": username + "@example.com", "username": username, "name": capitalize(username),
		"password": testPassword, "lang": "en",
	}
	if role != "" {
		body["projects"] = []map[string]any{{"project_id": f.pid, "role": role}}
	}
	var u domain.User
	f.admin.must("POST", "/api/users", body, 201, &u)
	return u.ID
}

func capitalize(s string) string {
	if s == "" {
		return s
	}
	return string(s[0]-32) + s[1:]
}

func (f *fixture) createIssue(c *client, body map[string]any) domain.IssueSummary {
	f.t.Helper()
	var is domain.IssueSummary
	c.must("POST", "/api/projects/WEB/issues", body, 201, &is)
	return is
}

func (f *fixture) issue(key string) domain.IssueDetail {
	f.t.Helper()
	var d domain.IssueDetail
	f.admin.must("GET", "/api/issues/"+key, nil, 200, &d)
	return d
}

func (f *fixture) listIssues(query string) []domain.IssueSummary {
	f.t.Helper()
	var out []domain.IssueSummary
	f.admin.must("GET", "/api/projects/WEB/issues"+query, nil, 200, &out)
	return out
}

func keysOf(issues []domain.IssueSummary) []string {
	out := make([]string, len(issues))
	for i, is := range issues {
		out[i] = is.Key
	}
	return out
}

func ptr[T any](v T) *T { return &v }

func fmtKey(n int) string { return fmt.Sprintf("WEB-%d", n) }

func itoa(n int64) string { return strconv.FormatInt(n, 10) }

func mustJSON(t *testing.T, data []byte, out any) {
	t.Helper()
	if err := json.Unmarshal(data, out); err != nil {
		t.Fatalf("decode: %v; body %s", err, data)
	}
}

// attachmentFilesOnDisk lists stored attachment files.
func attachmentFilesOnDisk(t *testing.T, e *tenv) []string {
	t.Helper()
	entries, err := os.ReadDir(filepath.Join(e.app.cfg.DataDir, "attachments"))
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, en := range entries {
		out = append(out, en.Name())
	}
	return out
}

func TestMain(m *testing.M) {
	// Cheap password hashes: at the default cost, the hashing in each fixture made most of the suite's run time
	// under -race (about 0.5 s per hash).
	auth.PasswordCost = bcrypt.MinCost
	// Keep test output readable (e.g. "smtp not configured" notices).
	if os.Getenv("TEST_LOGS") == "" {
		log.SetOutput(io.Discard)
	}
	os.Exit(m.Run())
}

// newToken creates an API token for the session client c and returns the plaintext.
func newToken(t *testing.T, c *client, name string) string {
	t.Helper()
	var res struct {
		Token string `json:"token"`
	}
	c.must("POST", "/api/me/tokens", map[string]any{"name": name}, 201, &res)
	if res.Token == "" {
		t.Fatal("no token returned")
	}
	return res.Token
}

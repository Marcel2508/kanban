package planning

import (
	"encoding/json"
	"errors"
	"kanban/internal/access"
	"kanban/internal/clock"
	"kanban/internal/domain"
	"kanban/internal/httpx"
	"kanban/internal/realtime"
	"kanban/internal/store/storetest"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"
)

type recEvents struct{ project []realtime.Event }

func (e *recEvents) Publish(_ int64, ev realtime.Event) { e.project = append(e.project, ev) }
func (e *recEvents) PublishUser(int64, realtime.Event)  {}

func TestStartSprint(t *testing.T) {
	db := storetest.Open(t)
	pid, _ := storetest.Project(t, db, "WEB")
	mid, vid := storetest.User(t, db, "mia", false), storetest.User(t, db, "vic", false)
	storetest.Member(t, db, pid, mid, "member")
	storetest.Member(t, db, pid, vid, "viewer")
	newSprint := func(name string) int64 {
		res, err := db.Exec(`INSERT INTO sprints (project_id, name, state, created_at) VALUES (?, ?, 'planned', '2026-01-01T00:00:00Z')`, pid, name)
		if err != nil {
			t.Fatal(err)
		}
		id, _ := res.LastInsertId()
		return id
	}
	first, second := newSprint("Sprint 1"), newSprint("Sprint 2")
	ev := &recEvents{}
	svc := &Service{DB: db, Auth: access.Checker{DB: db}, Events: ev, Clock: clock.NewFake(time.Date(2026, 3, 30, 9, 0, 0, 0, time.Local))}

	start := func(uid, id int64) (*httptest.ResponseRecorder, error) {
		u, err := access.UserByID(db, uid)
		if err != nil {
			t.Fatal(err)
		}
		r := httptest.NewRequest("POST", "/api/sprints/x/start", strings.NewReader(`{}`))
		r.SetPathValue("id", strconv.FormatInt(id, 10))
		w := httptest.NewRecorder()
		return w, svc.StartSprint(w, r, u)
	}

	if _, err := start(vid, first); !errors.Is(err, httpx.ErrForbidden) {
		t.Fatalf("viewer started a sprint: %v", err)
	}
	w, err := start(mid, first)
	if err != nil {
		t.Fatal(err)
	}
	var s domain.Sprint
	if err := json.Unmarshal(w.Body.Bytes(), &s); err != nil {
		t.Fatal(err)
	}
	// Default dates come from the clock: today and two weeks later.
	if s.State != "active" || s.StartDate == nil || *s.StartDate != "2026-03-30" || s.EndDate == nil || *s.EndDate != "2026-04-13" {
		t.Fatalf("started sprint: %+v", s)
	}
	if len(ev.project) != 1 || ev.project[0].Type != realtime.TypeProject {
		t.Fatalf("events: %+v", ev.project)
	}

	var he *httpx.Error
	if _, err := start(mid, second); !errors.As(err, &he) || he.Status != 409 {
		t.Fatalf("second active sprint: %v", err)
	}
}

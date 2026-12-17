package notify

import (
	"strings"
	"testing"
)

// Events nobody in particular did show a neutral symbol, not someone's (or the board's) initials;
// "waiting" says it in the sentence, a status change shows the lanes.
func TestPortalEventsWithoutActor(t *testing.T) {
	f := newFixture(t)
	v := f.svc.newMailView("en", []mailItem{{IssueKey: "SUP-1", IssueTitle: "Printer"}})
	tx := portalTemplates("en")
	event := func(kind, detail string) eventView {
		t.Helper()
		e, ok, err := f.svc.portalEvent(v, tx, portalRow{kind: kind, detail: detail})
		if err != nil || !ok {
			t.Fatalf("%s: %v %v", kind, ok, err)
		}
		return e
	}
	for kind, want := range map[string]string{PortalReceived: "We have received your ticket", PortalWaiting: "We need your reply", PortalClosed: "The ticket is done"} {
		e := event(kind, "To Do"+laneSep+waitingLane)
		if e.Icon == "" || e.Initials != "" || e.Actor != "" || e.line() != want {
			t.Errorf("%s: %+v (line %q)", kind, e, e.line())
		}
	}
	e := event(PortalStatus, waitingLane+laneSep+"In Progress")
	if e.Icon != "→" || e.line() != "The status changed: Waiting for your reply → In Progress" {
		t.Errorf("status: %+v (line %q)", e, e.line())
	}
	e = event(PortalOpened, "")
	if e.Icon != "•" || e.Initials != "" || e.line() != "The team opened a ticket for you" {
		t.Errorf("opened without a known person: %+v", e)
	}

	v.Issues = []issueView{{Key: "SUP-1", Title: "Printer", URL: "https://kanban.test/portal/t/SUP-1", Events: []eventView{event(PortalWaiting, "")}}}
	html, err := v.renderHTML()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(html, ">?</div>") || strings.Contains(html, "<strong") {
		t.Errorf("waiting event:\n%s", html)
	}
}

func TestWaitingNow(t *testing.T) {
	rows := func(kinds ...string) []portalRow {
		var out []portalRow
		for _, k := range kinds {
			out = append(out, portalRow{kind: k})
		}
		return out
	}
	if !waitingNow(rows(PortalReply, PortalWaiting)) || waitingNow(rows(PortalWaiting, PortalStatus)) || waitingNow(rows(PortalReply)) {
		t.Error("waitingNow")
	}
}

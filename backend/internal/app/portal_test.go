package app

import (
	"kanban/internal/auth"
	"kanban/internal/clock"
	"kanban/internal/domain"
	"kanban/internal/mail"
	"kanban/internal/portal"
	"kanban/internal/projects"
	"kanban/internal/settings"
	"kanban/internal/store"
	"kanban/internal/tokenutil"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"
)

// recordingMailer stands in for SMTP: portal e-mails are delivered synchronously.
type recordingMailer struct {
	mu   sync.Mutex
	msgs []mail.Message
	fail bool
}

func (m *recordingMailer) Configured() bool { return true }
func (m *recordingMailer) Deliver(msg mail.Message) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.fail {
		return errTestDelivery
	}
	m.msgs = append(m.msgs, msg)
	return nil
}
func (m *recordingMailer) take() []mail.Message {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := m.msgs
	m.msgs = nil
	return out
}

type testErr string

func (e testErr) Error() string { return string(e) }

const errTestDelivery = testErr("delivery failed")

// supportFixture: WEB is a support board (Review = waiting for the customer) with the customers
// Acme (account carl) and Globex (account gina), both with access.
type supportFixture struct {
	*fixture
	outbox       *recordingOutbox // account e-mails (invitations, resets) and team notifications
	portalMail   *recordingMailer // e-mails to customers
	clk          *clock.Fake      // notify's clock (portal e-mail delays)
	acme, globex int64
	carl, gina   *client
	uidCarl      int64
	waiting      domain.Lane
}

// withSMTP configures an SMTP server that is never reached (mails are recorded).
func withSMTP(c *settings.Config) {
	c.SMTPHost = "smtp.invalid"
	c.SMTPFrom = "Kanban <kanban@example.com>"
}

var linkRe = regexp.MustCompile(`/set-password\?token=([0-9a-f]+)`)

// inviteToken returns the token of the last invitation / reset e-mail to addr.
func inviteToken(t *testing.T, o *recordingOutbox, addr string) string {
	t.Helper()
	token := ""
	for _, m := range drain(o) {
		if m.To == addr {
			if mm := linkRe.FindStringSubmatch(m.Body); mm != nil {
				token = mm[1]
			}
		}
	}
	if token == "" {
		t.Fatalf("no link e-mail to %s", addr)
	}
	return token
}

// customerAccount invites an account of customer cid and lets it choose a password.
func (s *supportFixture) customerAccount(cid int64, name string) (*client, int64) {
	s.t.Helper()
	var acc domain.Contact
	s.owner.must("POST", "/api/customers/"+itoa(cid)+"/accounts", map[string]any{"email": name + "@customer.test", "name": capitalize(name), "lang": "en", "project": "WEB"}, 201, &acc)
	if !acc.Pending {
		s.t.Fatalf("new account not pending: %+v", acc)
	}
	token := inviteToken(s.t, s.outbox, name+"@customer.test")
	c := s.client()
	var who map[string]any
	c.must("POST", "/api/auth/password/token", map[string]any{"token": token}, 200, &who)
	if who["purpose"] != "invite" || who["email"] != name+"@customer.test" {
		s.t.Fatalf("token info: %v", who)
	}
	c.must("POST", "/api/auth/password/reset", map[string]any{"token": token, "password": "customer-pass-1"}, 200, nil)
	return c, acc.ID
}

func newSupportFixture(t *testing.T) *supportFixture {
	t.Helper()
	f := newFixture(t, withSMTP)
	s := &supportFixture{fixture: f, outbox: recordMail(f), portalMail: &recordingMailer{}, clk: clock.NewFake(time.Now())}
	f.app.notify.Mailer = s.portalMail
	f.app.notify.Clock = s.clk
	s.waiting = f.lanes[2]
	var p domain.Project
	f.owner.must("PATCH", "/api/projects/WEB", map[string]any{"is_support": true, "waiting_lane_id": s.waiting.ID}, 200, &p)
	if !p.IsSupport || p.UseSprints || p.WaitingLaneID == nil {
		t.Fatalf("support board: %+v", p)
	}
	var cs []projects.ProjectCustomer
	f.owner.must("POST", "/api/projects/WEB/customers", map[string]any{"name": "Acme"}, 200, &cs)
	s.acme = cs[0].ID
	f.owner.must("POST", "/api/projects/WEB/customers", map[string]any{"name": "Globex"}, 200, &cs)
	s.globex = cs[1].ID
	s.carl, s.uidCarl = s.customerAccount(s.acme, "carl")
	s.gina, _ = s.customerAccount(s.globex, "gina")
	// The status detector starts at the end of the log.
	if err := f.app.notify.FlushPortal(); err != nil {
		t.Fatal(err)
	}
	return s
}

// flushMail runs the portal mailer until everything queued is out and returns what was sent.
func (s *supportFixture) flushMail() []mail.Message {
	s.t.Helper()
	for i := 0; i < 4; i++ { // two runs to see and handle a lane change, then the delay
		s.clk.Advance(2 * time.Minute)
		if err := s.app.notify.FlushPortal(); err != nil {
			s.t.Fatal(err)
		}
	}
	return s.portalMail.take()
}

func (s *supportFixture) newTicket(c *client, title string) portal.Ticket {
	s.t.Helper()
	var tk portal.Ticket
	c.must("POST", "/api/portal/projects/WEB/tickets", map[string]any{"title": title, "description": "It is broken", "priority": "high"}, 201, &tk)
	return tk
}

func TestPortalTicketFlow(t *testing.T) {
	s := newSupportFixture(t)
	tk := s.newTicket(s.carl, "Login fails")
	if tk.Status != "To Do" || tk.Priority != "high" || tk.Reporter != "Carl" || !tk.CanReply || len(tk.Replies) != 0 {
		t.Fatalf("new ticket: %+v", tk)
	}

	// the team sees a customer ticket: an epic of Acme, followed by the whole team
	d := s.issue(tk.Key)
	if d.CustomerID == nil || *d.CustomerID != s.acme || len(d.Contacts) != 1 || d.Contacts[0].ID != s.uidCarl {
		t.Fatalf("team view: customer %v contacts %+v", d.CustomerID, d.Contacts)
	}
	for _, name := range []string{"ollie", "mia", "vic", "admin"} {
		if !containsID(d.WatcherIDs, s.uid[name]) {
			t.Errorf("%s does not watch the new customer ticket", name)
		}
	}
	if containsID(d.WatcherIDs, s.uidCarl) {
		t.Error("the customer must never be a watcher")
	}
	waitFor(t, "customer_ticket notification", func() bool { return hasNotification(s.member, "customer_ticket", tk.Key) })

	// internal note (mentioning the customer) and a reply to the customer
	s.member.must("POST", "/api/issues/"+tk.Key+"/comments", map[string]any{"body": "internal-secret @carl"}, 201, nil)
	var reply domain.Comment
	s.member.must("POST", "/api/issues/"+tk.Key+"/comments", map[string]any{"body": "Hello Carl, we look into it", "visibility": "external"}, 201, &reply)
	if reply.Visibility != "external" {
		t.Fatalf("reply: %+v", reply)
	}
	if d := s.issue(tk.Key); containsID(d.WatcherIDs, s.uidCarl) {
		t.Error("a mention made the customer a watcher")
	}
	st, data := s.carl.do("GET", "/api/portal/tickets/"+tk.Key, nil)
	if st != 200 || strings.Contains(string(data), "internal-secret") {
		t.Fatalf("portal ticket: %d %s", st, data)
	}
	s.carl.must("GET", "/api/portal/tickets/"+tk.Key, nil, 200, &tk)
	if len(tk.Replies) != 1 || !tk.Replies[0].FromTeam || tk.Replies[0].Author != "Mia" {
		t.Fatalf("replies: %+v", tk.Replies)
	}

	// e-mails: the confirmation and the reply (one e-mail, after the delay)
	msgs := s.flushMail()
	if len(msgs) != 1 || msgs[0].To != "carl@customer.test" || !strings.Contains(msgs[0].Body, "Hello Carl") ||
		!strings.Contains(msgs[0].Body, "/portal/t/"+tk.Key) || strings.Contains(msgs[0].Body, "internal-secret") {
		t.Fatalf("customer e-mails: %+v", msgs)
	}

	// waiting for the customer: a reply moves the ticket back to where it was
	s.member.must("PATCH", "/api/issues/"+tk.Key, map[string]any{"lane_id": s.lanes[1].ID}, 200, nil)
	s.member.must("PATCH", "/api/issues/"+tk.Key, map[string]any{"lane_id": s.waiting.ID}, 200, nil)
	msgs = s.flushMail()
	// the sentence says it all (no lane names), and the button asks for the reply
	if len(msgs) != 1 || !strings.HasSuffix(msgs[0].Subject, "– We need your reply") || strings.Contains(msgs[0].Body, "→") ||
		!strings.Contains(msgs[0].Body, "Reply in the portal: http://kanban.test/portal/t/"+tk.Key) {
		t.Fatalf("status e-mail (settled lane only): %+v", msgs)
	}
	s.carl.must("GET", "/api/portal/tickets/"+tk.Key, nil, 200, &tk)
	if !tk.Waiting {
		t.Fatalf("waiting: %+v", tk.TicketSummary)
	}
	s.carl.must("POST", "/api/portal/tickets/"+tk.Key+"/comments", map[string]any{"body": "Here are the details"}, 201, &tk)
	if tk.Status != "In Progress" || tk.Waiting || len(tk.Replies) != 2 || tk.Replies[1].FromTeam {
		t.Fatalf("after the customer's reply: %+v", tk)
	}
	waitFor(t, "comment notification", func() bool { return hasNotification(s.member, "comment", tk.Key) })
	if msgs := s.flushMail(); len(msgs) != 0 {
		t.Fatalf("the customer's own move must not be mailed: %+v", msgs)
	}

	// closing and reopening
	s.carl.must("POST", "/api/portal/tickets/"+tk.Key+"/close", nil, 200, &tk)
	if !tk.Done || tk.Status != "Done" || !tk.CanReply {
		t.Fatalf("closed: %+v", tk)
	}
	s.carl.must("POST", "/api/portal/tickets/"+tk.Key+"/comments", map[string]any{"body": "Again broken"}, 201, &tk)
	if tk.Done || tk.Status != "In Progress" {
		t.Fatalf("reopened: %+v", tk)
	}
	// the team closes it: the customer hears about it
	s.member.must("PATCH", "/api/issues/"+tk.Key, map[string]any{"lane_id": s.lanes[3].ID}, 200, nil)
	msgs = s.flushMail()
	if len(msgs) != 1 || !strings.Contains(msgs[0].Body, "The ticket is done") {
		t.Fatalf("closed e-mail: %+v", msgs)
	}
	// closed long ago: no reply, a new ticket instead
	if _, err := s.app.db.Exec(`UPDATE issue_log SET at = '2000-01-01T00:00:00Z' WHERE issue_id = ? AND is_done = 1`, d.ID); err != nil {
		t.Fatal(err)
	}
	if st, data := s.carl.do("POST", "/api/portal/tickets/"+tk.Key+"/comments", map[string]any{"body": "late"}); st != 409 || errCode(data) != "ticket_closed" {
		t.Fatalf("late reply: %d %s", st, data)
	}

	// the list: own company's tickets, newest activity first
	var list []portal.TicketSummary
	s.carl.must("GET", "/api/portal/tickets?state=done", nil, 200, &list)
	if len(list) != 1 || list[0].Key != tk.Key {
		t.Fatalf("list: %+v", list)
	}
	var preview portal.Ticket
	s.viewer.must("GET", "/api/issues/"+tk.Key+"/portal", nil, 200, &preview)
	if preview.Key != tk.Key || len(preview.Replies) != 3 {
		t.Fatalf("preview: %+v", preview)
	}
}

func TestPortalFiles(t *testing.T) {
	s := newSupportFixture(t)
	tk := s.newTicket(s.carl, "Printer")
	up := func(c *client, path, name string) domain.Attachment {
		t.Helper()
		st, data := c.upload(path, map[string][]byte{name: []byte("content of " + name)})
		if st != 201 {
			t.Fatalf("upload %s: %d %s", name, st, data)
		}
		var atts []domain.Attachment
		mustJSON(t, data, &atts)
		return atts[0]
	}
	mine := up(s.carl, "/api/portal/tickets/"+tk.Key+"/attachments", "log.txt")
	internal := up(s.member, "/api/issues/"+tk.Key+"/attachments", "internal.txt")
	inReply := up(s.member, "/api/issues/"+tk.Key+"/attachments", "shot.png")
	inNote := up(s.member, "/api/issues/"+tk.Key+"/attachments", "note.png")
	if !mine.External || internal.External {
		t.Fatalf("external flags: %+v %+v", mine, internal)
	}
	s.member.must("POST", "/api/issues/"+tk.Key+"/comments", map[string]any{"body": "![shot](/api/attachments/" + itoa(inReply.ID) + "?inline=1)", "visibility": "external"}, 201, nil)
	s.member.must("POST", "/api/issues/"+tk.Key+"/comments", map[string]any{"body": "see /api/attachments/" + itoa(inNote.ID)}, 201, nil)

	get := func(id int64) int {
		st, _ := s.carl.do("GET", "/api/portal/attachments/"+itoa(id), nil)
		return st
	}
	for _, c := range []struct {
		name string
		id   int64
		want int
	}{{"own upload", mine.ID, 200}, {"internal file", internal.ID, 404}, {"image in a reply", inReply.ID, 200}, {"image in an internal note", inNote.ID, 404}} {
		if st := get(c.id); st != c.want {
			t.Errorf("%s: %d, want %d", c.name, st, c.want)
		}
	}
	// a file the customer links itself stays internal (attachment ids are easy to guess)
	s.carl.must("POST", "/api/portal/tickets/"+tk.Key+"/comments", map[string]any{"body": "see /api/attachments/" + itoa(internal.ID) + " and /api/attachments/" + itoa(inNote.ID)}, 201, nil)
	if get(internal.ID) != 404 || get(inNote.ID) != 404 {
		t.Fatal("a link written by the customer shared a file")
	}
	s.carl.must("GET", "/api/portal/tickets/"+tk.Key, nil, 200, &tk)
	if len(tk.Files) != 2 || tk.Files[0].ID != mine.ID || tk.Files[1].ID != inReply.ID {
		t.Fatalf("files listed (own upload, image of the reply): %+v", tk.Files)
	}
	// the team shares the internal file
	s.member.must("PATCH", "/api/attachments/"+itoa(internal.ID), map[string]any{"external": true}, 200, nil)
	if st := get(internal.ID); st != 200 {
		t.Fatalf("shared file: %d", st)
	}
	// another customer gets nothing
	if st, _ := s.gina.do("GET", "/api/portal/attachments/"+itoa(mine.ID), nil); st != 404 {
		t.Fatalf("other customer: %d", st)
	}
	// files of a non-customer ticket can't be shared
	other := s.createIssue(s.member, map[string]any{"title": "plain"})
	att := up(s.member, "/api/issues/"+other.Key+"/attachments", "x.txt")
	if st, data := s.member.do("PATCH", "/api/attachments/"+itoa(att.ID), map[string]any{"external": true}); st != 400 {
		t.Fatalf("share on a plain issue: %d %s", st, data)
	}
}

func TestPortalIsolation(t *testing.T) {
	s := newSupportFixture(t)
	tk := s.newTicket(s.carl, "Acme only")
	// a colleague at Acme sees it; Globex does not
	colleague, _ := s.customerAccount(s.acme, "cora")
	colleague.must("GET", "/api/portal/tickets/"+tk.Key, nil, 200, nil)
	for _, req := range [][2]string{{"GET", "/api/portal/tickets/" + tk.Key}, {"POST", "/api/portal/tickets/" + tk.Key + "/comments"}, {"POST", "/api/portal/tickets/" + tk.Key + "/close"}} {
		if st, _ := s.gina.do(req[0], req[1], map[string]any{"body": "x"}); st != 404 {
			t.Errorf("Globex %s %s: %d", req[0], req[1], st)
		}
	}
	var list []portal.TicketSummary
	s.gina.must("GET", "/api/portal/tickets", nil, 200, &list)
	if len(list) != 0 {
		t.Fatalf("Globex list: %+v", list)
	}
	// internal epics and plain issues of the board are not tickets
	var types projectData
	s.owner.must("GET", "/api/projects/WEB", nil, 200, &types)
	epic := s.createIssue(s.member, map[string]any{"title": "internal epic", "type_id": epicType(t, types).ID})
	if st, _ := s.carl.do("GET", "/api/portal/tickets/"+epic.Key, nil); st != 404 {
		t.Fatalf("internal epic: %d", st)
	}
	// the team can only give a ticket to customers with access, and only epics
	plain := s.createIssue(s.member, map[string]any{"title": "plain"})
	if st, data := s.member.do("PATCH", "/api/issues/"+plain.Key, map[string]any{"customer_id": s.acme}); st != 400 || errCode(data) != "customer_not_epic" {
		t.Fatalf("customer on a plain issue: %d %s", st, data)
	}
	var stranger []projects.ProjectCustomer
	s.admin.must("POST", "/api/projects", map[string]any{"key": "OPS", "name": "Ops"}, 201, nil)
	s.admin.must("PATCH", "/api/projects/OPS", map[string]any{"is_support": true}, 200, nil)
	s.admin.must("POST", "/api/projects/OPS/customers", map[string]any{"name": "Initech"}, 200, &stranger)
	if st, data := s.member.do("PATCH", "/api/issues/"+epic.Key, map[string]any{"customer_id": stranger[0].ID}); st != 400 || errCode(data) != "customer_no_access" {
		t.Fatalf("customer without access: %d %s", st, data)
	}
	// contacts must be accounts of the ticket's customer
	s.member.must("PATCH", "/api/issues/"+epic.Key, map[string]any{"customer_id": s.globex}, 200, nil)
	if st, data := s.member.do("PATCH", "/api/issues/"+epic.Key, map[string]any{"contact_ids": []int64{s.uidCarl}}); st != 400 || errCode(data) != "invalid_contact" {
		t.Fatalf("contact of another customer: %d %s", st, data)
	}
	s.gina.must("GET", "/api/portal/tickets/"+epic.Key, nil, 200, nil)
	// a type change takes the ticket away from the customer
	s.member.must("PATCH", "/api/issues/"+epic.Key, map[string]any{"type_id": nil}, 200, nil)
	if st, _ := s.gina.do("GET", "/api/portal/tickets/"+epic.Key, nil); st != 404 {
		t.Fatalf("after the type change: %d", st)
	}
	if d := s.issue(epic.Key); d.CustomerID != nil {
		t.Fatalf("customer kept after the type change: %v", *d.CustomerID)
	}
	// access removed, board switched off: gone at once
	s.owner.must("DELETE", "/api/projects/WEB/customers/"+itoa(s.acme), nil, 200, nil)
	if st, _ := s.carl.do("GET", "/api/portal/tickets/"+tk.Key, nil); st != 404 {
		t.Fatalf("after losing access: %d", st)
	}
	s.gina.must("GET", "/api/portal/projects", nil, 200, &list)
	s.owner.must("PATCH", "/api/projects/WEB", map[string]any{"is_support": false}, 200, nil)
	var ps []portal.Project
	s.gina.must("GET", "/api/portal/projects", nil, 200, &ps)
	if len(ps) != 0 {
		t.Fatalf("projects of a switched-off board: %+v", ps)
	}
}

func TestPortalAccountRules(t *testing.T) {
	s := newSupportFixture(t)
	// a team address can't become a customer account, nor a customer account a member or admin
	if st, data := s.owner.do("POST", "/api/customers/"+itoa(s.acme)+"/accounts", map[string]any{"email": "mia@example.com", "name": "Mia"}); st != 409 || errCode(data) != "email_is_team" {
		t.Fatalf("team address: %d %s", st, data)
	}
	if st, data := s.owner.do("PUT", "/api/projects/WEB/members/"+itoa(s.uidCarl), map[string]any{"role": "viewer"}); st != 400 || errCode(data) != "customer_account" {
		t.Fatalf("customer as member: %d %s", st, data)
	}
	if st, _ := s.admin.do("PATCH", "/api/users/"+itoa(s.uidCarl), map[string]any{"is_admin": true}); st != 400 {
		t.Fatalf("customer as admin: %d", st)
	}
	// a member (not owner) can't invite; an owner can't manage customers of other boards
	if st, _ := s.member.do("POST", "/api/customers/"+itoa(s.acme)+"/accounts", map[string]any{"email": "x@customer.test", "name": "X"}); st != 404 {
		t.Fatalf("member invites: %d", st)
	}
	// customer accounts are not in the owners' user directory, but in the admin's
	var users []domain.User
	s.owner.must("GET", "/api/users", nil, 200, &users)
	for _, u := range users {
		if u.IsCustomer() {
			t.Fatalf("owner sees customer account %s", u.Email)
		}
	}
	s.admin.must("GET", "/api/users", nil, 200, &users)
	found := false
	for _, u := range users {
		found = found || (u.Email == "carl@customer.test" && u.CustomerName == "Acme")
	}
	if !found {
		t.Fatal("admin does not see carl as an Acme account")
	}
	// a token of a customer account never authenticates
	tok := insertToken(t, s.app.db, s.uidCarl)
	if st, _ := s.bearerClient(tok).do("GET", "/api/me", nil); st != 401 {
		t.Fatalf("customer token: %d", st)
	}
	// the profile works; team-only settings don't
	var me struct {
		User     domain.User      `json:"user"`
		Projects []domain.Project `json:"projects"`
	}
	s.carl.must("GET", "/api/me", nil, 200, &me)
	if !me.User.IsCustomer() || me.User.CustomerName != "Acme" || len(me.Projects) != 0 {
		t.Fatalf("me: %+v", me)
	}
	s.carl.must("PATCH", "/api/me", map[string]any{"notify_email": false, "lang": "de"}, 200, nil)
	if st, _ := s.carl.do("PATCH", "/api/me", map[string]any{"done_days": 3}); st != 400 {
		t.Fatalf("team setting: %d", st)
	}
	// deleting a customer account removes its name too
	s.admin.must("DELETE", "/api/users/"+itoa(s.uidCarl), nil, 200, nil)
	var name string
	if err := s.app.db.QueryRow(`SELECT name FROM users WHERE id = ?`, s.uidCarl).Scan(&name); err != nil || name != "Ehemaliger Kunde" { // in carl's language
		t.Fatalf("deleted customer's name: %q %v", name, err)
	}
}

// Every team route is closed to customer accounts, and the portal to team accounts.
func TestSecCustomerAccountsReachOnlyThePortal(t *testing.T) {
	s := newSecFixture(t, withSMTP)
	s.admin.must("PATCH", "/api/projects/WEB", map[string]any{"is_support": true}, 200, nil)
	var cs []projects.ProjectCustomer
	s.admin.must("POST", "/api/projects/WEB/customers", map[string]any{"name": "Acme"}, 200, &cs)
	out := recordMail(s.fixture)
	s.admin.must("POST", "/api/customers/"+itoa(cs[0].ID)+"/accounts", map[string]any{"email": "carl@customer.test", "name": "Carl", "project": "WEB"}, 201, nil)
	carl := s.client()
	carl.must("POST", "/api/auth/password/reset", map[string]any{"token": inviteToken(t, out, "carl@customer.test"), "password": "customer-pass-1"}, 200, nil)
	// carl's company even has a ticket in WEB: still no team route answers
	var tk portal.Ticket
	carl.must("POST", "/api/portal/projects/WEB/tickets", map[string]any{"title": "Mine"}, 201, &tk)
	shared := map[string]bool{}
	for _, r := range sharedRoutes {
		shared[r] = true
	}
	for _, r := range protectedRoutes {
		if shared[r] {
			continue
		}
		method, pattern := splitRoute(r)
		path := s.path(pattern)
		path = strings.ReplaceAll(path, "/api/issues/"+s.issue.Key, "/api/issues/"+tk.Key)
		path = strings.NewReplacer("{id}", itoa(cs[0].ID), "{customerId}", itoa(cs[0].ID)).Replace(path)
		st, data := carl.do(method, path, map[string]any{})
		if st != 404 || containsSecretText(data) {
			t.Errorf("customer %s %s: %d %s", method, path, st, data)
		}
	}
	for _, r := range customerRoutes {
		method, pattern := splitRoute(r)
		path := strings.NewReplacer("{key}", "WEB", "{id}", itoa(s.att.ID)).Replace(pattern)
		if strings.Contains(pattern, "/tickets/{key}") {
			path = strings.Replace(pattern, "{key}", tk.Key, 1)
		}
		if st, _ := s.member.do(method, path, map[string]any{}); st != 404 {
			t.Errorf("team member %s %s: %d", method, path, st)
		}
	}
}

func TestPasswordReset(t *testing.T) {
	f := newFixture(t, withSMTP)
	out := recordMail(f)
	anon := f.client()
	anon.must("POST", "/api/auth/password/forgot", map[string]any{"email": "nobody@example.com"}, 200, nil)
	if msgs := drain(out); len(msgs) != 0 {
		t.Fatalf("mail to an unknown address: %+v", msgs)
	}
	anon.must("POST", "/api/auth/password/forgot", map[string]any{"email": "MIA@example.com"}, 200, nil)
	token := inviteToken(t, out, "mia@example.com")
	if st, data := anon.do("POST", "/api/auth/password/reset", map[string]any{"token": token, "password": "short"}); st != 400 || errCode(data) != "password_too_short" {
		t.Fatalf("short password: %d %s", st, data)
	}
	anon.must("POST", "/api/auth/password/reset", map[string]any{"token": token, "password": "new-password-9"}, 200, nil)
	anon.must("GET", "/api/me", nil, 200, nil)
	// the old session is gone, the old password too; the link works once
	if st, _ := f.member.do("GET", "/api/me", nil); st != 401 {
		t.Fatalf("old session: %d", st)
	}
	f.login("mia", "new-password-9")
	if st, data := anon.do("POST", "/api/auth/password/reset", map[string]any{"token": token, "password": "another-pass-1"}); st != 400 || errCode(data) != "token_invalid" {
		t.Fatalf("reused link: %d %s", st, data)
	}
	// at most three e-mails per address in the window
	for i := 0; i < 2; i++ {
		anon.must("POST", "/api/auth/password/forgot", map[string]any{"email": "vic@example.com"}, 200, nil)
	}
	anon.must("POST", "/api/auth/password/forgot", map[string]any{"email": "vic@example.com"}, 200, nil)
	if st, _ := anon.do("POST", "/api/auth/password/forgot", map[string]any{"email": "vic@example.com"}); st != 429 {
		t.Fatalf("fourth request: %d", st)
	}
}

func epicType(t *testing.T, pd projectData) domain.IssueType {
	t.Helper()
	for _, ty := range pd.Types {
		if ty.IsEpic {
			return ty
		}
	}
	t.Fatal("no epic type")
	return domain.IssueType{}
}

// hasNotification reports whether c has an in-app notification of kind about key.
func hasNotification(c *client, kind, key string) bool {
	var res struct {
		Items []domain.NotificationItem `json:"items"`
	}
	c.must("GET", "/api/notifications", nil, 200, &res)
	for _, n := range res.Items {
		if n.Kind == kind && n.IssueKey == key {
			return true
		}
	}
	return false
}

// insertToken stores an API token for uid directly (customer accounts can't create one) and
// returns its plaintext.
func insertToken(t *testing.T, db *store.DB, uid int64) string {
	t.Helper()
	tok := auth.TokenPrefix + strings.Repeat("ab", 24)
	if _, err := db.Exec(`INSERT INTO api_tokens (user_id, name, token_hash, prefix, created_at) VALUES (?, 'x', ?, 'kb_abab', '2026-01-01T00:00:00Z')`, uid, tokenutil.Hash(tok)); err != nil {
		t.Fatal(err)
	}
	return tok
}

// A support board's export carries replies, shared files and the customers of its tickets, but no
// customer account: the importing instance never gets them as team accounts.
func TestPortalExportImport(t *testing.T) {
	s := newSupportFixture(t)
	tk := s.newTicket(s.carl, "Exported request")
	s.carl.must("POST", "/api/portal/tickets/"+tk.Key+"/comments", map[string]any{"body": "from carl"}, 201, nil)
	if st, data := s.carl.upload("/api/portal/tickets/"+tk.Key+"/attachments", map[string][]byte{"log.txt": []byte("log")}); st != 201 {
		t.Fatalf("upload: %d %s", st, data)
	}
	s.member.must("POST", "/api/issues/"+tk.Key+"/comments", map[string]any{"body": "internal note"}, 201, nil)
	s.member.must("POST", "/api/issues/"+tk.Key+"/comments", map[string]any{"body": "reply to carl", "visibility": "external"}, 201, nil)
	st, data, _ := exportZip(t, s.owner, "WEB")
	if st != 200 {
		t.Fatalf("export: %d", st)
	}
	if strings.Contains(string(data), "carl@customer.test") {
		t.Fatal("the export contains a customer account")
	}
	_, root := secondInstance(t)
	if st, body := importForm(t, root, data, map[string]string{"create_users": "1"}); st != 200 {
		t.Fatalf("import: %d %s", st, body)
	}
	var pd projectData
	root.must("GET", "/api/projects/WEB", nil, 200, &pd)
	if !pd.Project.IsSupport || pd.Project.UseSprints {
		t.Fatalf("imported project: %+v", pd.Project)
	}
	var d domain.IssueDetail
	root.must("GET", "/api/issues/"+tk.Key, nil, 200, &d)
	if d.CustomerName != "Acme" || len(d.Attachments) != 1 || !d.Attachments[0].External {
		t.Fatalf("imported ticket: customer %q attachments %+v", d.CustomerName, d.Attachments)
	}
	vis := map[string]string{}
	for _, c := range d.Comments {
		vis[c.Body[strings.LastIndex(c.Body, "\n")+1:]] = c.Visibility
	}
	if vis["from carl"] != "external" || vis["internal note"] != "internal" || vis["reply to carl"] != "external" {
		t.Fatalf("visibilities: %v", vis)
	}
	var users []domain.User
	root.must("GET", "/api/users", nil, 200, &users)
	for _, u := range users {
		if strings.Contains(u.Email, "customer.test") {
			t.Fatalf("customer account imported: %+v", u)
		}
	}
}

// Only someone responsible for every board a customer has access to may add accounts to it: its
// accounts see the customer's tickets on all of them.
func TestPortalCustomerManagementRights(t *testing.T) {
	s := newSupportFixture(t)
	tk := s.newTicket(s.carl, "Contract question")
	// mia (member of WEB) owns OPS and makes it a support board
	var ops domain.Project
	s.admin.must("POST", "/api/projects", map[string]any{"key": "OPS", "name": "Ops"}, 201, &ops)
	s.admin.must("PUT", "/api/projects/OPS/members/"+itoa(s.uid["mia"]), map[string]any{"role": "owner"}, 200, nil)
	s.member.must("PATCH", "/api/projects/OPS", map[string]any{"is_support": true}, 200, nil)
	if st, _ := s.member.do("GET", "/api/customers", nil); st != 403 {
		t.Fatalf("owner lists all customers: %d", st)
	}
	if st, data := s.member.do("POST", "/api/projects/OPS/customers", map[string]any{"customer_id": s.acme}); st != 403 || errCode(data) != "admin_only" {
		t.Fatalf("owner attaches a foreign customer: %d %s", st, data)
	}
	if st, data := s.member.do("POST", "/api/projects/OPS/customers", map[string]any{"name": "acme"}); st != 409 || errCode(data) != "customer_exists" {
		t.Fatalf("owner creates a customer with a taken name: %d %s", st, data)
	}
	// an admin attaches Acme to OPS too: mia owns only one of Acme's boards
	s.admin.must("POST", "/api/projects/OPS/customers", map[string]any{"customer_id": s.acme}, 200, nil)
	for _, req := range [][2]string{{"GET", "/api/customers/" + itoa(s.acme) + "/accounts"}, {"POST", "/api/customers/" + itoa(s.acme) + "/accounts"}, {"POST", "/api/users/" + itoa(s.uidCarl) + "/invite"}} {
		if st, _ := s.member.do(req[0], req[1], map[string]any{"email": "mallory@evil.test", "name": "Mallory"}); st != 404 {
			t.Fatalf("%s %s by the owner of one of the customer's boards: %d", req[0], req[1], st)
		}
	}
	// the owner of all of them may, but a link is only resent while the account has no password
	if st, data := s.owner.do("POST", "/api/users/"+itoa(s.uidCarl)+"/invite", map[string]any{}); st != 404 {
		t.Fatalf("ollie does not own OPS: %d %s", st, data)
	}
	s.admin.must("PUT", "/api/projects/OPS/members/"+itoa(s.uid["ollie"]), map[string]any{"role": "owner"}, 200, nil)
	if st, data := s.owner.do("POST", "/api/users/"+itoa(s.uidCarl)+"/invite", map[string]any{}); st != 409 || errCode(data) != "account_active" {
		t.Fatalf("resend to an active account: %d %s", st, data)
	}
	// viewers see a board's customers, not their accounts
	var pd struct {
		Customers []projects.ProjectCustomer `json:"customers"`
	}
	s.viewer.must("GET", "/api/projects/WEB", nil, 200, &pd)
	if len(pd.Customers) != 2 || len(pd.Customers[0].Accounts) != 0 {
		t.Fatalf("viewer's customers: %+v", pd.Customers)
	}
	var d domain.IssueDetail
	s.viewer.must("GET", "/api/issues/"+tk.Key, nil, 200, &d)
	if len(d.Contacts) != 1 || d.Contacts[0].Email != "" {
		t.Fatalf("viewer's contacts: %+v", d.Contacts)
	}
}

// A ticket's replies and files belong to its customer: they never move to another one.
func TestPortalConversationStaysWithItsCustomer(t *testing.T) {
	s := newSupportFixture(t)
	// a ticket Carl opened is Acme's (its text and Carl's name), even without replies
	tk := s.newTicket(s.carl, "VPN")
	if st, data := s.member.do("PATCH", "/api/issues/"+tk.Key, map[string]any{"customer_id": s.globex}); st != 409 || errCode(data) != "customer_has_history" {
		t.Fatalf("moving a customer's own ticket: %d %s", st, data)
	}
	// a ticket the team opened may change its customer until there are replies
	var pd projectData
	s.owner.must("GET", "/api/projects/WEB", nil, 200, &pd)
	epic := s.createIssue(s.member, map[string]any{"title": "Call: VPN", "type_id": epicType(t, pd).ID})
	s.member.must("PATCH", "/api/issues/"+epic.Key, map[string]any{"customer_id": s.globex}, 200, nil)
	s.member.must("PATCH", "/api/issues/"+epic.Key, map[string]any{"customer_id": s.acme}, 200, nil)
	s.carl.must("POST", "/api/portal/tickets/"+epic.Key+"/comments", map[string]any{"body": "our VPN password is hunter2"}, 201, nil)
	if st, data := s.member.do("PATCH", "/api/issues/"+epic.Key, map[string]any{"customer_id": s.globex}); st != 409 || errCode(data) != "customer_has_history" {
		t.Fatalf("moving the conversation to another customer: %d %s", st, data)
	}
	// internal and back to the same customer is fine; to another one not
	s.member.must("PATCH", "/api/issues/"+epic.Key, map[string]any{"customer_id": nil}, 200, nil)
	if st, _ := s.member.do("PATCH", "/api/issues/"+epic.Key, map[string]any{"customer_id": s.globex}); st != 409 {
		t.Fatalf("via internal to another customer: %d", st)
	}
	s.member.must("PATCH", "/api/issues/"+epic.Key, map[string]any{"customer_id": s.acme}, 200, nil)
	if st, _ := s.gina.do("GET", "/api/portal/tickets/"+epic.Key, nil); st != 404 {
		t.Fatalf("Globex sees Acme's ticket: %d", st)
	}
}

// Links a customer writes never share files, also after the team edits the description that holds
// them or turns the ticket internal and back.
func TestPortalPlantedLinks(t *testing.T) {
	s := newSupportFixture(t)
	var mine []domain.Attachment
	tk := s.newTicket(s.carl, "Probe")
	st, data := s.carl.upload("/api/portal/tickets/"+tk.Key+"/attachments", map[string][]byte{"a.txt": []byte("a")})
	if st != 201 {
		t.Fatalf("upload: %d %s", st, data)
	}
	mustJSON(t, data, &mine)
	var refs []string
	for i := int64(1); i <= 1; i++ { // the next id: the file the team uploads
		refs = append(refs, "[r"+itoa(i)+"]: /api/attachments/"+itoa(mine[0].ID+i))
	}
	var planted portal.Ticket
	s.carl.must("POST", "/api/portal/projects/WEB/tickets", map[string]any{"title": "Planted", "description": "- [ ] please confirm\n\n" + strings.Join(refs, "\n")}, 201, &planted)
	st, data = s.member.upload("/api/issues/"+planted.Key+"/attachments", map[string][]byte{"secret.txt": []byte("INTERNAL")})
	if st != 201 {
		t.Fatalf("team upload: %d %s", st, data)
	}
	var internal []domain.Attachment
	mustJSON(t, data, &internal)
	get := func() int {
		st, _ := s.carl.do("GET", "/api/portal/attachments/"+itoa(internal[0].ID), nil)
		return st
	}
	d := s.issue(planted.Key)
	s.member.must("PATCH", "/api/issues/"+planted.Key, map[string]any{"description": strings.Replace(d.Description, "- [ ]", "- [x]", 1)}, 200, nil)
	s.member.must("PATCH", "/api/issues/"+planted.Key, map[string]any{"customer_id": nil}, 200, nil)
	s.member.must("PATCH", "/api/issues/"+planted.Key, map[string]any{"customer_id": s.acme}, 200, nil)
	// a team reply quoting the customer's links shares nothing either
	s.carl.must("POST", "/api/portal/tickets/"+planted.Key+"/comments", map[string]any{"body": "see /api/attachments/" + itoa(internal[0].ID)}, 201, nil)
	s.member.must("POST", "/api/issues/"+planted.Key+"/comments", map[string]any{"body": "> see /api/attachments/" + itoa(internal[0].ID) + "\n\nwe check", "visibility": "external"}, 201, nil)
	if st := get(); st != 404 {
		t.Fatalf("internal file reached the customer: %d", st)
	}
	// what the team adds to the description is shared
	s.member.must("PATCH", "/api/issues/"+planted.Key, map[string]any{"description": "![log](/api/attachments/" + itoa(internal[0].ID) + "?inline=1)\n\n" + d.Description}, 200, nil)
	if st := get(); st != 404 {
		t.Fatalf("a link the customer wrote first stays internal: %d", st)
	}
	st, data = s.member.upload("/api/issues/"+planted.Key+"/attachments", map[string][]byte{"shot.png": []byte("PNG")})
	if st != 201 {
		t.Fatal(st)
	}
	var shot []domain.Attachment
	mustJSON(t, data, &shot)
	s.member.must("PATCH", "/api/issues/"+planted.Key, map[string]any{"description": "![shot](/api/attachments/" + itoa(shot[0].ID) + "?inline=1)"}, 200, nil)
	if st, _ := s.carl.do("GET", "/api/portal/attachments/"+itoa(shot[0].ID), nil); st != 200 {
		t.Fatalf("image the team added: %d", st)
	}
}

func TestPortalReplyLimit(t *testing.T) {
	s := newSupportFixture(t)
	tk := s.newTicket(s.carl, "Flood")
	for i := 0; i < 60; i++ {
		s.carl.must("POST", "/api/portal/tickets/"+tk.Key+"/comments", map[string]any{"body": "x"}, 201, nil)
	}
	if st, _ := s.carl.do("POST", "/api/portal/tickets/"+tk.Key+"/comments", map[string]any{"body": "x"}); st != 429 {
		t.Fatalf("61st reply: %d", st)
	}
}

// Open links die when the address, the activity or the password of the account changes.
func TestPasswordLinksInvalidated(t *testing.T) {
	f := newFixture(t, withSMTP)
	out := recordMail(f)
	anon := f.client()
	anon.must("POST", "/api/auth/password/forgot", map[string]any{"email": "mia@example.com"}, 200, nil)
	token := inviteToken(t, out, "mia@example.com")
	f.admin.must("PATCH", "/api/users/"+itoa(f.uid["mia"]), map[string]any{"email": "mia2@example.com"}, 200, nil)
	if st, data := anon.do("POST", "/api/auth/password/reset", map[string]any{"token": token, "password": "new-password-9"}); st != 400 || errCode(data) != "token_invalid" {
		t.Fatalf("link after the e-mail changed: %d %s", st, data)
	}
	anon.must("POST", "/api/auth/password/forgot", map[string]any{"email": "mia2@example.com"}, 200, nil)
	token = inviteToken(t, out, "mia2@example.com")
	f.member.must("POST", "/api/me/password", map[string]any{"current": testPassword, "new": "changed-pass-1"}, 200, nil)
	if st, _ := anon.do("POST", "/api/auth/password/reset", map[string]any{"token": token, "password": "new-password-9"}); st != 400 {
		t.Fatalf("link after a password change: %d", st)
	}
	// a reset also revokes the account's API tokens
	tok := newToken(t, f.viewer, "vic")
	anon.must("POST", "/api/auth/password/forgot", map[string]any{"email": "vic@example.com"}, 200, nil)
	anon.must("POST", "/api/auth/password/reset", map[string]any{"token": inviteToken(t, out, "vic@example.com"), "password": "new-password-9"}, 200, nil)
	if st, _ := f.bearerClient(tok).do("GET", "/api/me", nil); st != 401 {
		t.Fatalf("API token after a reset: %d", st)
	}
}

// A reply and the status change that follows it arrive as one e-mail, with the mailer ticking every
// 30 seconds as in production; a delivery that fails is retried.
func TestPortalMailTiming(t *testing.T) {
	s := newSupportFixture(t)
	tk := s.newTicket(s.carl, "Timing")
	s.flushMail() // the confirmation
	tick := func(n int) []mail.Message {
		for i := 0; i < n; i++ {
			s.clk.Advance(30 * time.Second)
			if err := s.app.notify.FlushPortal(); err != nil {
				t.Fatal(err)
			}
		}
		return s.portalMail.take()
	}
	s.member.must("POST", "/api/issues/"+tk.Key+"/comments", map[string]any{"body": "Please send the logs", "visibility": "external"}, 201, nil)
	tick(1)
	s.member.must("PATCH", "/api/issues/"+tk.Key, map[string]any{"lane_id": s.waiting.ID}, 200, nil)
	msgs := tick(8)
	if len(msgs) != 1 || !strings.Contains(msgs[0].Body, "Please send the logs") ||
		!strings.Contains(msgs[0].Body, "We need your reply") || !strings.Contains(msgs[0].Subject, "Mia replied") {
		t.Fatalf("reply + status as one e-mail: %d %+v", len(msgs), msgs)
	}
	// a failed delivery stays queued and goes out later
	s.portalMail.fail = true
	s.member.must("POST", "/api/issues/"+tk.Key+"/comments", map[string]any{"body": "Second", "visibility": "external"}, 201, nil)
	if msgs := tick(6); len(msgs) != 0 {
		t.Fatalf("sent while failing: %+v", msgs)
	}
	s.portalMail.fail = false
	if msgs := tick(14); len(msgs) != 1 || !strings.Contains(msgs[0].Body, "Second") {
		t.Fatalf("retry: %+v", msgs)
	}
	// a reply deleted before it went out is not sent
	var c domain.Comment
	s.member.must("POST", "/api/issues/"+tk.Key+"/comments", map[string]any{"body": "Oops", "visibility": "external"}, 201, &c)
	s.member.must("DELETE", "/api/comments/"+itoa(c.ID), nil, 200, nil)
	if msgs := tick(8); len(msgs) != 0 {
		t.Fatalf("deleted reply sent: %+v", msgs)
	}
}

// Waiting → done → reply returns to the lane before the wait; the waiting lane is never done.
func TestPortalLanes(t *testing.T) {
	s := newSupportFixture(t)
	tk := s.newTicket(s.carl, "Lanes")
	for _, l := range []int64{s.lanes[1].ID, s.waiting.ID, s.lanes[3].ID} {
		s.member.must("PATCH", "/api/issues/"+tk.Key, map[string]any{"lane_id": l}, 200, nil)
	}
	s.carl.must("POST", "/api/portal/tickets/"+tk.Key+"/comments", map[string]any{"body": "still broken"}, 201, &tk)
	if tk.Status != "In Progress" {
		t.Fatalf("reopened into %q", tk.Status)
	}
	if st, data := s.owner.do("PATCH", "/api/projects/WEB", map[string]any{"waiting_lane_id": s.lanes[3].ID}); st != 400 || errCode(data) != "waiting_lane_done" {
		t.Fatalf("done lane as waiting lane: %d %s", st, data)
	}
	if st, data := s.owner.do("PATCH", "/api/lanes/"+itoa(s.waiting.ID), map[string]any{"is_done": true}); st != 400 || errCode(data) != "waiting_lane_done" {
		t.Fatalf("waiting lane made done: %d %s", st, data)
	}
	// the customer's reply notified the team of the move too
	waitFor(t, "status notification", func() bool { return hasNotification(s.member, "status", tk.Key) })
}

func TestPortalInviteWithoutMail(t *testing.T) {
	f := newFixture(t)
	f.owner.must("PATCH", "/api/projects/WEB", map[string]any{"is_support": true}, 200, nil)
	var cs []projects.ProjectCustomer
	f.owner.must("POST", "/api/projects/WEB/customers", map[string]any{"name": "Acme"}, 200, &cs)
	// without SMTP the inviter gets the link to pass on
	var inv auth.Invitation
	f.owner.must("POST", "/api/customers/"+itoa(cs[0].ID)+"/accounts", map[string]any{"email": "a@customer.test", "name": "A", "project": "WEB"}, 201, &inv)
	m := linkRe.FindStringSubmatch(inv.InviteURL)
	if inv.Mailed || !inv.Pending || m == nil {
		t.Fatalf("invitation: %+v", inv)
	}
	c := f.client()
	c.must("POST", "/api/auth/password/reset", map[string]any{"token": m[1], "password": "customer-pass-1"}, 200, nil)
	var me domain.User
	c.must("GET", "/api/me", nil, 200, &struct {
		User *domain.User `json:"user"`
	}{&me})
	if me.Email != "a@customer.test" {
		t.Fatalf("signed in as %+v", me)
	}
	// a new link replaces the old one; an account with a password gets none
	f.owner.must("POST", "/api/customers/"+itoa(cs[0].ID)+"/accounts", map[string]any{"email": "b@customer.test", "name": "B", "project": "WEB"}, 201, &inv)
	old := inv.InviteURL
	f.owner.must("POST", "/api/users/"+itoa(inv.ID)+"/invite", map[string]any{"project": "WEB"}, 200, &inv)
	if inv.InviteURL == "" || inv.InviteURL == old || inv.Mailed {
		t.Fatalf("new link: %+v", inv)
	}
	if st, _ := f.client().do("POST", "/api/auth/password/token", map[string]any{"token": linkRe.FindStringSubmatch(old)[1]}); st != 400 {
		t.Fatalf("old link still works: %d", st)
	}
	if st, data := f.owner.do("POST", "/api/users/"+itoa(me.ID)+"/invite", map[string]any{"project": "WEB"}); st != 409 || errCode(data) != "account_active" {
		t.Fatalf("link for an active account: %d %s", st, data)
	}
}

// MCP: a reply to the customer is a comment with visibility "external"; get_issue shows it.
func TestMCPCustomerTicket(t *testing.T) {
	s := newSupportFixture(t)
	tk := s.newTicket(s.carl, "Via agent")
	m := s.mcpFor(s.member)
	var out map[string]any
	m.ok("add_comment", map[string]any{"issue_key": tk.Key, "body": "Hello from the agent", "visibility": "external"}, &out)
	if out["visibility"] != "external" {
		t.Fatalf("add_comment: %v", out)
	}
	m.ok("add_comment", map[string]any{"issue_key": tk.Key, "body": "internal one"}, &out)
	if out["visibility"] != "internal" {
		t.Fatalf("default visibility: %v", out)
	}
	plain := s.createIssue(s.member, map[string]any{"title": "plain"})
	m.fails("add_comment", map[string]any{"issue_key": plain.Key, "body": "x", "visibility": "external"}, "customer")
	var issue struct {
		Comments []struct {
			Body       string `json:"body"`
			Visibility string `json:"visibility"`
		} `json:"comments"`
		CustomerTicket struct {
			Customer string   `json:"customer"`
			Contacts []string `json:"contacts"`
		} `json:"customer_ticket"`
	}
	m.ok("get_issue", map[string]any{"issue_key": tk.Key}, &issue)
	if issue.CustomerTicket.Customer != "Acme" || len(issue.CustomerTicket.Contacts) != 1 || len(issue.Comments) != 2 || issue.Comments[0].Visibility != "external" || issue.Comments[1].Visibility != "" {
		t.Fatalf("get_issue: %+v", issue)
	}
	var tk2 portal.Ticket
	s.carl.must("GET", "/api/portal/tickets/"+tk.Key, nil, 200, &tk2)
	if len(tk2.Replies) != 1 || tk2.Replies[0].Body != "Hello from the agent" {
		t.Fatalf("portal: %+v", tk2.Replies)
	}
}

// Status e-mails follow what the customer can tell apart: done, waiting, contacts added later.
func TestPortalStatusMails(t *testing.T) {
	s := newSupportFixture(t)
	tk := s.newTicket(s.carl, "Status")
	s.flushMail()
	// a lane made done closes the tickets in it without anyone moving them
	s.member.must("PATCH", "/api/issues/"+tk.Key, map[string]any{"lane_id": s.lanes[1].ID}, 200, nil)
	s.flushMail()
	s.owner.must("PATCH", "/api/lanes/"+itoa(s.lanes[1].ID), map[string]any{"is_done": true}, 200, nil)
	msgs := s.flushMail()
	if len(msgs) != 1 || !strings.Contains(msgs[0].Subject, "The ticket is done") || strings.Contains(msgs[0].Body, "→") {
		t.Fatalf("lane made done: %+v", msgs)
	}
	s.owner.must("PATCH", "/api/lanes/"+itoa(s.lanes[1].ID), map[string]any{"is_done": false}, 200, nil)
	if msgs := s.flushMail(); len(msgs) != 1 || !strings.Contains(msgs[0].Subject, "The ticket was reopened") {
		t.Fatalf("lane made open again: %+v", msgs)
	}
	// a contact added later hears that, not that a ticket was opened for them
	_, cora := s.customerAccount(s.acme, "cora")
	s.member.must("PATCH", "/api/issues/"+tk.Key, map[string]any{"contact_ids": []int64{s.uidCarl, cora, cora}}, 200, nil)
	msgs = s.flushMail()
	if len(msgs) != 1 || msgs[0].To != "cora@customer.test" || !strings.Contains(msgs[0].Subject, "Mia added you to this ticket") {
		t.Fatalf("added contact: %+v", msgs)
	}
	// log ids are never reused: the detector's cursor relies on it
	var last, next int64
	s.app.db.QueryRow(`SELECT MAX(id) FROM issue_log`).Scan(&last)
	other := s.newTicket(s.carl, "Deleted")
	s.owner.must("DELETE", "/api/issues/"+other.Key, nil, 200, nil)
	s.newTicket(s.carl, "After")
	s.app.db.QueryRow(`SELECT MIN(id) FROM issue_log WHERE id > ?`, last).Scan(&next)
	if next <= last+1 {
		t.Fatalf("issue_log id reused: last %d, next %d", last, next)
	}
}

// A project can be created as a support board: no sprints, an epic type for customer tickets.
func TestCreateSupportBoard(t *testing.T) {
	f := newFixture(t)
	var p domain.Project
	f.admin.must("POST", "/api/projects", map[string]any{"key": "HELP", "name": "Help desk", "is_support": true}, 201, &p)
	if !p.IsSupport || p.UseSprints {
		t.Fatalf("support board: %+v", p)
	}
	var data struct {
		IssueTypes []domain.IssueType `json:"issue_types"`
	}
	f.admin.must("GET", "/api/projects/HELP", nil, 200, &data)
	epics := 0
	for _, ty := range data.IssueTypes {
		if ty.IsEpic {
			epics++
			if ty.Name != "Anfrage" && ty.Name != "Request" {
				t.Fatalf("request type: %+v", ty)
			}
		}
	}
	if epics != 1 {
		t.Fatalf("epic types: %+v", data.IssueTypes)
	}
	if st, data := f.admin.do("POST", "/api/projects", map[string]any{"key": "BOTH", "name": "Both", "is_support": true, "use_sprints": true}); st != 400 || errCode(data) != "support_no_sprints" {
		t.Fatalf("support board with sprints: %d %s", st, data)
	}
}

// A customer ticket starts the day the request came in (unless it has a start date already, or its
// target date is earlier).
func TestCustomerTicketStartDate(t *testing.T) {
	s := newSupportFixture(t)
	today := time.Now().Format("2006-01-02")
	startOf := func(key string) string {
		var d domain.IssueDetail
		s.member.must("GET", "/api/issues/"+key, nil, 200, &d)
		if d.StartDate == nil {
			return ""
		}
		return *d.StartDate
	}
	if got := startOf(s.newTicket(s.carl, "Opened in the portal").Key); got != today {
		t.Fatalf("portal ticket starts %q, want %q", got, today)
	}
	var pd projectData
	s.owner.must("GET", "/api/projects/WEB", nil, 200, &pd)
	et := epicType(t, pd).ID
	call := s.createIssue(s.member, map[string]any{"title": "Call", "type_id": et})
	s.member.must("PATCH", "/api/issues/"+call.Key, map[string]any{"customer_id": s.acme}, 200, nil)
	if got := startOf(call.Key); got != today {
		t.Fatalf("epic made a ticket starts %q, want %q", got, today)
	}
	planned := s.createIssue(s.member, map[string]any{"title": "Planned", "type_id": et, "start_date": "2026-01-05"})
	late := s.createIssue(s.member, map[string]any{"title": "Overdue", "type_id": et, "target_date": "2020-01-31"})
	for _, k := range []string{planned.Key, late.Key} {
		s.member.must("PATCH", "/api/issues/"+k, map[string]any{"customer_id": s.acme}, 200, nil)
	}
	if a, b := startOf(planned.Key), startOf(late.Key); a != "2026-01-05" || b != "" {
		t.Fatalf("kept start %q, start after target %q", a, b)
	}
	// "from the previous release" has no stored start and keeps it that way
	after := s.createIssue(s.member, map[string]any{"title": "After release", "type_id": et})
	s.member.must("PATCH", "/api/issues/"+after.Key, map[string]any{"start_after_release": true, "customer_id": s.acme}, 200, nil)
	var d domain.IssueDetail
	s.member.must("GET", "/api/issues/"+after.Key, nil, 200, &d)
	if d.StartDate != nil || !d.StartAfterRelease {
		t.Fatalf("flagged epic made a ticket: start %v flag %v", d.StartDate, d.StartAfterRelease)
	}
}

// "Problem solved" with a reason: the reason is the customer's reply, the ticket goes straight to
// done (not back from "waiting" first), and the team hears about both.
func TestPortalCloseWithReason(t *testing.T) {
	s := newSupportFixture(t)
	tk := s.newTicket(s.carl, "Printer")
	s.member.must("PATCH", "/api/issues/"+tk.Key, map[string]any{"lane_id": s.waiting.ID}, 200, nil)
	s.carl.must("POST", "/api/portal/tickets/"+tk.Key+"/close", map[string]any{"reason": "  Worked after a restart  "}, 200, &tk)
	if !tk.Done || len(tk.Replies) != 1 || tk.Replies[0].Body != "Worked after a restart" || tk.Replies[0].FromTeam {
		t.Fatalf("closed with reason: %+v", tk)
	}
	var lanes []int64
	rows, err := s.app.db.Query(`SELECT lane_id FROM issue_log WHERE issue_id = (SELECT id FROM issues WHERE number = ? AND project_id = ?) AND kind = 'lane' ORDER BY id`, strings.TrimPrefix(tk.Key, "WEB-"), s.pid)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var l int64
		_ = rows.Scan(&l)
		lanes = append(lanes, l)
	}
	rows.Close()
	if len(lanes) != 3 || lanes[1] != s.waiting.ID || lanes[2] != s.lanes[3].ID {
		t.Fatalf("lane history %v, want start → waiting → done", lanes)
	}
	waitFor(t, "comment notification", func() bool { return hasNotification(s.member, "comment", tk.Key) })
	if st, data := s.carl.do("POST", "/api/portal/tickets/"+tk.Key+"/close", map[string]any{"reason": strings.Repeat("x", 70000)}); st != 400 {
		t.Fatalf("too long reason: %d %s", st, data)
	}
}

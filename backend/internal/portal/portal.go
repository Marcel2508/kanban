// Package portal serves the customer portal API (/api/portal/*) for customer accounts: the tickets
// of their company on the support boards it has access to, new tickets, replies, closing, files.
//
// It has its own data structures: nothing of the team's issue (internal notes, history, subtasks,
// links, assignee, other customers' tickets …) can reach a customer by accident when the team's
// API grows a field. A ticket is visible to a customer account when it is an epic of a support
// board, belongs to the account's customer and that customer has access to the board.
package portal

import (
	"database/sql"
	"errors"
	"kanban/internal/access"
	"kanban/internal/clock"
	"kanban/internal/domain"
	"kanban/internal/httpx"
	"kanban/internal/issues"
	"kanban/internal/planning"
	"kanban/internal/ratelimit"
	"kanban/internal/realtime"
	"kanban/internal/store"
	"kanban/internal/textx"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Limits per customer account within the limiter window (spam, runaway scripts).
const (
	maxNewTickets = 20
	maxReplies    = 60 // replies and "Problem solved"
	maxUploads    = 30 // upload requests (each within the upload size limit)
)

// ReopenWindow is how long after it was closed a reply reopens a ticket; later, the customer opens
// a new one.
const ReopenWindow = 30 * 24 * time.Hour

// Mail queues the e-mails to customers (implemented by *notify.Service).
type Mail interface {
	Received(issueID, userID int64)
}

// Service serves the portal endpoints.
type Service struct {
	DB      *store.DB
	Issues  *issues.Service
	Events  realtime.Publisher
	Mail    Mail
	Clock   clock.Clock
	Limiter *ratelimit.Limiter
}

// Project is a support board as the customer sees it.
type Project struct {
	Key  string `json:"key"`
	Name string `json:"name"`
}

// TicketSummary is a ticket in the customer's list.
type TicketSummary struct {
	Key         string `json:"key"`
	ProjectKey  string `json:"project_key"`
	ProjectName string `json:"project_name"`
	Title       string `json:"title"`
	Status      string `json:"status"` // the lane's name
	Done        bool   `json:"done"`
	Waiting     bool   `json:"waiting"` // waiting for the customer
	Priority    string `json:"priority"`
	Reporter    string `json:"reporter"`
	CreatedAt   string `json:"created_at"`
	UpdatedAt   string `json:"updated_at"` // last thing the customer can see: reply or status change
}

// Ticket is one ticket with what the customer may see of it.
type Ticket struct {
	TicketSummary
	Description string  `json:"description"`
	Replies     []Reply `json:"replies"`
	Files       []File  `json:"files"`
	// CanReply: open, or closed less than ReopenWindow ago (a reply reopens it).
	CanReply bool `json:"can_reply"`
}

// Reply is an external comment: from the team or from the customer's side.
type Reply struct {
	ID        int64  `json:"id"`
	Author    string `json:"author"`
	FromTeam  bool   `json:"from_team"`
	Body      string `json:"body"`
	CreatedAt string `json:"created_at"`
	Edited    bool   `json:"edited"`
}

// File is an attachment shown in the portal.
type File struct {
	ID        int64  `json:"id"`
	Filename  string `json:"filename"`
	Mime      string `json:"mime"`
	Size      int64  `json:"size"`
	Author    string `json:"author"`
	CreatedAt string `json:"created_at"`
}

var (
	errNoRequestType = httpx.NewError(409, "no_request_type", "the board has no type for customer tickets (epic type)")
	errNoLanes       = httpx.NewError(409, "no_lanes", "the board has no lanes")
	errTicketClosed  = httpx.NewError(409, "ticket_closed", "the ticket was closed too long ago; please open a new one")
)

// visibleSQL restricts issue i (projects p joined) to the tickets customer ? sees.
const visibleSQL = access.VisibleToCustomerSQL

const summarySelect = `SELECT p.key || '-' || i.number, p.key, p.name, i.title, l.name, l.is_done, COALESCE(l.id = p.waiting_lane_id, 0),
	i.priority, COALESCE(r.name, ''), i.created_at,
	MAX(i.created_at, COALESCE((SELECT MAX(at) FROM issue_log g WHERE g.issue_id = i.id AND (g.kind = 'lane' OR g.external = 1)), '')) AS activity,
	i.id, i.project_id, i.lane_id
	FROM issues i JOIN projects p ON p.id = i.project_id JOIN lanes l ON l.id = i.lane_id LEFT JOIN users r ON r.id = i.reporter_id `

// ticketRow is a summary plus the ids the handlers need.
type ticketRow struct {
	TicketSummary
	id, projectID, laneID int64
}

// refresh re-reads the ticket's lane inside a transaction: the team may have moved it since the
// request read it.
func (t *ticketRow) refresh(tx *sql.Tx) error {
	return tx.QueryRow(`SELECT i.lane_id, l.name, l.is_done FROM issues i JOIN lanes l ON l.id = i.lane_id WHERE i.id = ?`, t.id).
		Scan(&t.laneID, &t.Status, &t.Done)
}

func scanSummary(s store.Scanner) (ticketRow, error) {
	var t ticketRow
	err := s.Scan(&t.Key, &t.ProjectKey, &t.ProjectName, &t.Title, &t.Status, &t.Done, &t.Waiting, &t.Priority, &t.Reporter, &t.CreatedAt, &t.UpdatedAt,
		&t.id, &t.projectID, &t.laneID)
	return t, err
}

var ticketKeyRe = regexp.MustCompile(`^([A-Za-z][A-Za-z0-9]{1,9})-(\d+)$`)

// ticket loads ticket {key} if customer account u may see it (404 otherwise).
func (svc *Service) ticket(u *domain.User, key string) (*ticketRow, error) {
	m := ticketKeyRe.FindStringSubmatch(key)
	if m == nil || !u.IsCustomer() {
		return nil, httpx.ErrNotFound
	}
	num, _ := strconv.ParseInt(m[2], 10, 64)
	t, err := scanSummary(svc.DB.QueryRow(summarySelect+`WHERE p.key = ? AND i.number = ? AND `+visibleSQL,
		strings.ToUpper(m[1]), num, *u.CustomerID))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, httpx.ErrNotFound
	}
	return &t, err
}

// Projects serves GET /api/portal/projects: the support boards the account's customer has access to.
func (svc *Service) Projects(w http.ResponseWriter, r *http.Request, u *domain.User) error {
	out, err := store.ScanAll(svc.DB, func(s store.Scanner) (Project, error) {
		var p Project
		err := s.Scan(&p.Key, &p.Name)
		return p, err
	}, `SELECT p.key, p.name FROM projects p JOIN project_customers pc ON pc.project_id = p.id AND pc.customer_id = ?
		WHERE p.is_support = 1 ORDER BY p.name COLLATE NOCASE`, *u.CustomerID)
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, 200, out)
	return nil
}

// List serves GET /api/portal/tickets?project=KEY&state=open|done|all: the customer's tickets,
// latest activity first.
func (svc *Service) List(w http.ResponseWriter, r *http.Request, u *domain.User) error {
	q := r.URL.Query()
	where := `WHERE ` + visibleSQL
	args := []any{*u.CustomerID}
	if k := q.Get("project"); k != "" {
		where += ` AND p.key = ?`
		args = append(args, strings.ToUpper(k))
	}
	switch q.Get("state") {
	case "", "all":
	case "open":
		where += ` AND l.is_done = 0`
	case "done":
		where += ` AND l.is_done = 1`
	default:
		return httpx.BadRequest("state must be open, done or all")
	}
	rows, err := store.ScanAll(svc.DB, scanSummary, summarySelect+where+` ORDER BY activity DESC, i.id DESC LIMIT 500`, args...)
	if err != nil {
		return err
	}
	out := make([]TicketSummary, len(rows))
	for i, t := range rows {
		out[i] = t.TicketSummary
	}
	httpx.WriteJSON(w, 200, out)
	return nil
}

// Get serves GET /api/portal/tickets/{key}.
func (svc *Service) Get(w http.ResponseWriter, r *http.Request, u *domain.User) error {
	t, err := svc.ticket(u, r.PathValue("key"))
	if err != nil {
		return err
	}
	out, err := svc.detail(t)
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, 200, out)
	return nil
}

// detail completes a ticket with its description, replies and files.
func (svc *Service) detail(t *ticketRow) (*Ticket, error) {
	out := &Ticket{TicketSummary: t.TicketSummary}
	if err := svc.DB.QueryRow(`SELECT description FROM issues WHERE id = ?`, t.id).Scan(&out.Description); err != nil {
		return nil, err
	}
	var err error
	out.Replies, err = store.ScanAll(svc.DB, func(s store.Scanner) (Reply, error) {
		var c Reply
		err := s.Scan(&c.ID, &c.Author, &c.FromTeam, &c.Body, &c.CreatedAt, &c.Edited)
		return c, err
	}, `SELECT c.id, COALESCE(u.name, ''), NOT (c.from_customer OR COALESCE(u.customer_id IS NOT NULL, 0)), c.body, c.created_at, c.updated_at != c.created_at
		FROM comments c LEFT JOIN users u ON u.id = c.user_id WHERE c.issue_id = ? AND c.visibility = 'external' ORDER BY c.created_at, c.id`, t.id)
	if err != nil {
		return nil, err
	}
	out.Files, err = store.ScanAll(svc.DB, func(s store.Scanner) (File, error) {
		var f File
		err := s.Scan(&f.ID, &f.Filename, &f.Mime, &f.Size, &f.Author, &f.CreatedAt)
		return f, err
	}, `SELECT a.id, a.filename, a.mime, a.size, COALESCE(u.name, ''), a.created_at FROM attachments a LEFT JOIN users u ON u.id = a.user_id
		WHERE a.issue_id = ? AND a.external = 1 ORDER BY a.created_at, a.id`, t.id)
	if err != nil {
		return nil, err
	}
	out.CanReply, err = svc.canReply(t)
	return out, err
}

// closedAt is when the ticket last entered a done lane ("" when unknown: imported or older).
func (svc *Service) closedAt(issueID int64) string {
	var at sql.NullString
	_ = svc.DB.QueryRow(`SELECT MAX(at) FROM issue_log WHERE issue_id = ? AND kind = 'lane' AND is_done = 1`, issueID).Scan(&at)
	return at.String
}

// canReply: open tickets always; closed ones within ReopenWindow (unknown closing time: by the
// last change of the issue).
func (svc *Service) canReply(t *ticketRow) (bool, error) {
	if !t.Done {
		return true, nil
	}
	at := svc.closedAt(t.id)
	if at == "" {
		if err := svc.DB.QueryRow(`SELECT updated_at FROM issues WHERE id = ?`, t.id).Scan(&at); err != nil {
			return false, err
		}
	}
	return at >= svc.Clock.Now().Add(-ReopenWindow).UTC().Format(time.RFC3339), nil
}

// Preview serves GET /api/issues/{key}/portal (team): the customer ticket exactly as its customer
// sees it in the portal.
func (svc *Service) Preview(w http.ResponseWriter, r *http.Request, u *domain.User) error {
	s, _, err := svc.Issues.ForUser(u, r.PathValue("key"))
	if err != nil {
		return err
	}
	if ok, err := issues.IsCustomerTicket(svc.DB, s); err != nil {
		return err
	} else if !ok {
		return issues.ErrNotCustomerTicket
	}
	t, err := scanSummary(svc.DB.QueryRow(summarySelect+`WHERE i.id = ?`, s.ID))
	if err != nil {
		return err
	}
	out, err := svc.detail(&t)
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, 200, out)
	return nil
}

// ---------- changes ----------

// Create serves POST /api/portal/projects/{key}/tickets {title, description, priority}: a new
// ticket of the customer in the board's first lane. The whole team of the board watches it.
func (svc *Service) Create(w http.ResponseWriter, r *http.Request, u *domain.User) error {
	limitKey := "portal-new:" + strconv.FormatInt(u.ID, 10)
	if svc.Limiter.Blocked(limitKey, maxNewTickets) {
		return httpx.NewError(429, "too_many_attempts", "too many new tickets, try again later")
	}
	var pid int64
	var projectKey string
	err := svc.DB.QueryRow(`SELECT p.id, p.key FROM projects p JOIN project_customers pc ON pc.project_id = p.id AND pc.customer_id = ?
		WHERE p.key = ? AND p.is_support = 1`, *u.CustomerID, strings.ToUpper(r.PathValue("key"))).Scan(&pid, &projectKey)
	if errors.Is(err, sql.ErrNoRows) {
		return httpx.ErrNotFound
	}
	if err != nil {
		return err
	}
	var in struct {
		Title       string `json:"title"`
		Description string `json:"description"`
		Priority    string `json:"priority"`
	}
	if err := httpx.Decode(r, &in); err != nil {
		return err
	}
	title := textx.CleanTitle(in.Title)
	if title == "" {
		return httpx.BadRequest("title required")
	}
	desc := strings.TrimSpace(in.Description)
	if err := textx.TooLong(desc, textx.MaxDescription, "description"); err != nil {
		return err
	}
	if in.Priority == "" {
		in.Priority = "medium"
	}
	if !issues.ValidPriority(in.Priority) {
		return httpx.BadRequest("invalid priority")
	}
	svc.Limiter.Fail(limitKey)

	var id int64
	var key string
	err = svc.DB.Tx(func(tx *sql.Tx) error {
		typeID := planning.EpicTypeID(tx, pid)
		if typeID == nil {
			return errNoRequestType
		}
		// the first lane that is neither done nor waiting for the customer
		lane, err := firstLane(tx, pid, 0)
		if err != nil {
			return err
		}
		num, err := issues.NextNumber(tx, pid)
		if err != nil {
			return err
		}
		key = projectKey + "-" + strconv.FormatInt(num, 10)
		now := clock.Stamp(svc.Clock)
		res, err := tx.Exec(`INSERT INTO issues (project_id, number, title, description, lane_id, priority, reporter_id, rank, created_at, updated_at, type_id,
			customer_id, conversation_customer_id, customer_lane_id, customer_done, start_date) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 0, ?)`,
			pid, num, title, desc, lane, in.Priority, u.ID, issues.BottomRank(tx, pid), now, now, *typeID, *u.CustomerID, *u.CustomerID, lane,
			svc.Clock.Now().Format("2006-01-02")) // started the day the request came in
		if err != nil {
			return err
		}
		id, _ = res.LastInsertId()
		if err := issues.AddActivity(tx, id, u.ID, "created", "", "", ""); err != nil {
			return err
		}
		if err := issues.AddContact(tx, id, u.ID); err != nil {
			return err
		}
		return issues.WatchAll(tx, id, pid)
	})
	if err != nil {
		return err
	}
	svc.Events.Publish(pid, realtime.Event{Type: realtime.TypeIssue, IssueKey: key, ActorID: u.ID})
	svc.Issues.NotifyCustomerTicket(id, u.ID)
	if svc.Mail != nil {
		svc.Mail.Received(id, u.ID)
	}
	t, err := svc.ticket(u, key)
	if err != nil {
		return err
	}
	out, err := svc.detail(t)
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, 201, out)
	return nil
}

// laneOK says whether a customer's action may put a ticket into a lane: not done, not waiting.
type laneOK func(id int64, done bool) bool

// openLane rejects done lanes and the board's waiting lane.
func openLane(q store.Querier, pid int64) (laneOK, error) {
	var waiting sql.NullInt64
	if err := q.QueryRow(`SELECT waiting_lane_id FROM projects WHERE id = ?`, pid).Scan(&waiting); err != nil {
		return nil, err
	}
	return func(id int64, done bool) bool { return !done && (!waiting.Valid || id != waiting.Int64) }, nil
}

// firstLane is the board's first lane that is neither done nor waiting (except lane skip), else its
// first lane.
func firstLane(q store.Querier, pid, skip int64) (int64, error) {
	ok, err := openLane(q, pid)
	if err != nil {
		return 0, err
	}
	lanes, err := store.ScanAll(q, func(s store.Scanner) (projectLane, error) {
		var l projectLane
		err := s.Scan(&l.id, &l.done)
		return l, err
	}, `SELECT id, is_done FROM lanes WHERE project_id = ? ORDER BY position, id`, pid)
	if err != nil {
		return 0, err
	}
	if len(lanes) == 0 {
		return 0, errNoLanes
	}
	for _, l := range lanes {
		if l.id != skip && ok(l.id, l.done) {
			return l.id, nil
		}
	}
	return lanes[0].id, nil
}

type projectLane struct {
	id   int64
	done bool
}

// laneBefore is the latest lane the issue was in that still exists on the board and is neither
// done nor waiting (In Progress → Waiting → Done goes back to In Progress); else the board's first
// such lane.
func laneBefore(q store.Querier, issueID, projectID, current int64) (int64, error) {
	ok, err := openLane(q, projectID)
	if err != nil {
		return 0, err
	}
	past, err := store.ScanAll(q, func(s store.Scanner) (projectLane, error) {
		var l projectLane
		err := s.Scan(&l.id, &l.done)
		return l, err
	}, `SELECT g.lane_id, l.is_done FROM issue_log g JOIN lanes l ON l.id = g.lane_id AND l.project_id = ?
		WHERE g.issue_id = ? AND g.kind = 'lane' AND g.lane_id != ? ORDER BY g.id DESC LIMIT 100`, projectID, issueID, current)
	if err != nil {
		return 0, err
	}
	for _, l := range past {
		if ok(l.id, l.done) {
			return l.id, nil
		}
	}
	return firstLane(q, projectID, current)
}

// move puts the ticket into lane (as the customer), records it and remembers that the customer
// knows (no status e-mail about their own action).
func (svc *Service) move(tx *sql.Tx, t *ticketRow, lane int64, u *domain.User) error {
	if lane == t.laneID {
		return nil
	}
	now := clock.Stamp(svc.Clock)
	if _, err := tx.Exec(`UPDATE issues SET lane_id = ?, customer_lane_id = ?, customer_done = (SELECT is_done FROM lanes WHERE id = ?),
		updated_at = ? WHERE id = ?`, lane, lane, lane, now, t.id); err != nil {
		return err
	}
	var newName string
	if err := tx.QueryRow(`SELECT name FROM lanes WHERE id = ?`, lane).Scan(&newName); err != nil {
		return err
	}
	return issues.AddActivity(tx, t.id, u.ID, "updated", "lane", t.Status, newName)
}

// Reply serves POST /api/portal/tickets/{key}/comments {body}: the customer's reply. A ticket
// waiting for the customer goes back to the lane it came from; a closed one is reopened (within
// ReopenWindow). The account becomes a contact of the ticket.
func (svc *Service) Reply(w http.ResponseWriter, r *http.Request, u *domain.User) error {
	limitKey := "portal-reply:" + strconv.FormatInt(u.ID, 10)
	if svc.Limiter.Blocked(limitKey, maxReplies) {
		return httpx.NewError(429, "too_many_attempts", "too many replies, try again later")
	}
	t, err := svc.ticket(u, r.PathValue("key"))
	if err != nil {
		return err
	}
	var in struct {
		Body string `json:"body"`
	}
	if err := httpx.Decode(r, &in); err != nil {
		return err
	}
	body := strings.TrimSpace(in.Body)
	if body == "" {
		return httpx.BadRequest("comment is empty")
	}
	if err := textx.TooLong(body, textx.MaxComment, "comment"); err != nil {
		return err
	}
	if ok, err := svc.canReply(t); err != nil {
		return err
	} else if !ok {
		return errTicketClosed
	}
	svc.Limiter.Fail(limitKey)
	moved := int64(0)
	err = svc.DB.Tx(func(tx *sql.Tx) error {
		if err := t.refresh(tx); err != nil {
			return err
		}
		if err := svc.addReply(tx, t, u, body); err != nil {
			return err
		}
		// a reply ends the wait for the customer, and reopens a done ticket
		ok, err := openLane(tx, t.projectID)
		if err != nil || ok(t.laneID, t.Done) {
			return err
		}
		lane, err := laneBefore(tx, t.id, t.projectID, t.laneID)
		if err != nil {
			return err
		}
		if lane != t.laneID {
			moved = lane
		}
		return svc.move(tx, t, lane, u)
	})
	if err != nil {
		return err
	}
	svc.Events.Publish(t.projectID, realtime.Event{Type: realtime.TypeIssue, IssueKey: t.Key, ActorID: u.ID})
	svc.Issues.NotifyComment(t.id, u.ID, body)
	if moved != 0 {
		svc.Issues.NotifyStatus(t.id, u.ID, t.Status, moved)
	}
	nt, err := svc.ticket(u, t.Key)
	if err != nil {
		return err
	}
	out, err := svc.detail(nt)
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, 201, out)
	return nil
}

// addReply saves a reply of the customer (external, from the customer) and makes them a contact.
func (svc *Service) addReply(tx *sql.Tx, t *ticketRow, u *domain.User, body string) error {
	now := clock.Stamp(svc.Clock)
	if _, err := tx.Exec(`INSERT INTO comments (issue_id, user_id, body, created_at, updated_at, visibility, from_customer) VALUES (?, ?, ?, ?, ?, 'external', 1)`,
		t.id, u.ID, body, now, now); err != nil {
		return err
	}
	if err := issues.AddActivity(tx, t.id, u.ID, "commented", "", "", ""); err != nil {
		return err
	}
	if err := issues.AddContact(tx, t.id, u.ID); err != nil {
		return err
	}
	_, err := tx.Exec(`UPDATE issues SET updated_at = ? WHERE id = ?`, now, t.id)
	return err
}

// Close serves POST /api/portal/tickets/{key}/close {reason}: the customer marks the ticket as
// solved (it moves to the board's first done lane). The optional reason is saved as their reply.
func (svc *Service) Close(w http.ResponseWriter, r *http.Request, u *domain.User) error {
	limitKey := "portal-reply:" + strconv.FormatInt(u.ID, 10)
	if svc.Limiter.Blocked(limitKey, maxReplies) {
		return httpx.NewError(429, "too_many_attempts", "too many changes, try again later")
	}
	t, err := svc.ticket(u, r.PathValue("key"))
	if err != nil {
		return err
	}
	var in struct {
		Reason string `json:"reason"`
	}
	if err := httpx.DecodeOptional(r, &in); err != nil {
		return err
	}
	reason := strings.TrimSpace(in.Reason)
	if err := textx.TooLong(reason, textx.MaxComment, "reason"); err != nil {
		return err
	}
	if !t.Done {
		svc.Limiter.Fail(limitKey)
		var lane int64
		err := svc.DB.QueryRow(`SELECT id FROM lanes WHERE project_id = ? AND is_done = 1 ORDER BY position, id LIMIT 1`, t.projectID).Scan(&lane)
		if errors.Is(err, sql.ErrNoRows) {
			return httpx.NewError(409, "no_done_lane", "the board has no done lane")
		}
		if err != nil {
			return err
		}
		if err := svc.DB.Tx(func(tx *sql.Tx) error {
			if err := t.refresh(tx); err != nil {
				return err
			}
			if reason != "" {
				if err := svc.addReply(tx, t, u, reason); err != nil {
					return err
				}
			}
			return svc.move(tx, t, lane, u)
		}); err != nil {
			return err
		}
		svc.Events.Publish(t.projectID, realtime.Event{Type: realtime.TypeIssue, IssueKey: t.Key, ActorID: u.ID})
		if reason != "" {
			svc.Issues.NotifyComment(t.id, u.ID, reason)
		}
		svc.Issues.NotifyStatus(t.id, u.ID, t.Status, lane)
	}
	nt, err := svc.ticket(u, t.Key)
	if err != nil {
		return err
	}
	out, err := svc.detail(nt)
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, 200, out)
	return nil
}

// Upload serves POST /api/portal/tickets/{key}/attachments (multipart "file" parts): files of the
// customer, listed in the portal. Only while the customer may reply.
func (svc *Service) Upload(w http.ResponseWriter, r *http.Request, u *domain.User) error {
	limitKey := "portal-upload:" + strconv.FormatInt(u.ID, 10)
	if svc.Limiter.Blocked(limitKey, maxUploads) {
		return httpx.NewError(429, "too_many_attempts", "too many uploads, try again later")
	}
	t, err := svc.ticket(u, r.PathValue("key"))
	if err != nil {
		return err
	}
	if ok, err := svc.canReply(t); err != nil {
		return err
	} else if !ok {
		return errTicketClosed
	}
	svc.Limiter.Fail(limitKey)
	s, err := issues.IssueByID(svc.DB, t.id)
	if err != nil {
		return err
	}
	return svc.Issues.StoreUploads(w, r, u, s, true)
}

// Download serves GET /api/portal/attachments/{id}[?inline=1]: a shared file of a visible ticket.
// Files become shared when the customer uploads them, when the team shares them, or when the team
// links them in a reply or the description (issues.ShareLinkedFiles); a file only linked in an
// internal note, or in something the customer wrote, is never served.
func (svc *Service) Download(w http.ResponseWriter, r *http.Request, u *domain.User) error {
	id, err := httpx.PathInt(r, "id")
	if err != nil {
		return err
	}
	var at domain.Attachment
	var stored string
	err = svc.DB.QueryRow(`SELECT a.id, a.filename, a.mime, a.size, a.stored_name, a.created_at FROM attachments a
		JOIN issues i ON i.id = a.issue_id JOIN projects p ON p.id = i.project_id WHERE a.id = ? AND a.external = 1 AND `+visibleSQL, id, *u.CustomerID).
		Scan(&at.ID, &at.Filename, &at.Mime, &at.Size, &stored, &at.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return httpx.ErrNotFound
	}
	if err != nil {
		return err
	}
	at.External = true
	return svc.Issues.ServeAttachment(w, r, &at, stored, r.URL.Query().Get("inline") == "1")
}

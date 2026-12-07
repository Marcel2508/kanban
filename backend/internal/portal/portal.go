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
	maxReplies    = 60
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
	errTicketClosed  = httpx.NewError(409, "ticket_closed", "the ticket was closed too long ago; please open a new one")
)

// visibleSQL restricts issue i (projects p joined) to the tickets of customer ? (twice).
const visibleSQL = `i.customer_id = ? AND p.is_support = 1
	AND EXISTS (SELECT 1 FROM project_customers pc WHERE pc.project_id = p.id AND pc.customer_id = ?)
	AND EXISTS (SELECT 1 FROM issue_types t WHERE t.id = i.type_id AND t.is_epic = 1)`

const summarySelect = `SELECT p.key || '-' || i.number, p.key, p.name, i.title, l.name, l.is_done, COALESCE(l.id = p.waiting_lane_id, 0),
	i.priority, COALESCE(r.name, ''), i.created_at,
	MAX(i.created_at, COALESCE((SELECT MAX(at) FROM issue_log g WHERE g.issue_id = i.id AND (g.kind = 'lane' OR g.external = 1)), '')),
	i.id, i.project_id, i.lane_id
	FROM issues i JOIN projects p ON p.id = i.project_id JOIN lanes l ON l.id = i.lane_id LEFT JOIN users r ON r.id = i.reporter_id `

// ticketRow is a summary plus the ids the handlers need.
type ticketRow struct {
	TicketSummary
	id, projectID, laneID int64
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
		strings.ToUpper(m[1]), num, *u.CustomerID, *u.CustomerID))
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
	args := []any{*u.CustomerID, *u.CustomerID}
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
	rows, err := store.ScanAll(svc.DB, scanSummary, summarySelect+where+` ORDER BY 11 DESC, i.id DESC LIMIT 500`, args...)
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
		var customer bool
		err := s.Scan(&c.ID, &c.Author, &customer, &c.Body, &c.CreatedAt, &c.Edited)
		c.FromTeam = !customer
		return c, err
	}, `SELECT c.id, COALESCE(u.name, ''), COALESCE(u.customer_id IS NOT NULL, 0), c.body, c.created_at, c.updated_at != c.created_at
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
		return httpx.NewError(400, "not_customer_ticket", "not a customer ticket")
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
	err := svc.DB.QueryRow(`SELECT p.id FROM projects p JOIN project_customers pc ON pc.project_id = p.id AND pc.customer_id = ?
		WHERE p.key = ? AND p.is_support = 1`, *u.CustomerID, strings.ToUpper(r.PathValue("key"))).Scan(&pid)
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
		var lane int64
		if err := tx.QueryRow(`SELECT id FROM lanes WHERE project_id = ? ORDER BY position, id LIMIT 1`, pid).Scan(&lane); err != nil {
			return err
		}
		var num int64
		if err := tx.QueryRow(`UPDATE projects SET next_number = next_number + 1 WHERE id = ? RETURNING next_number - 1, key || '-' || (next_number - 1)`, pid).Scan(&num, &key); err != nil {
			return err
		}
		var rank sql.NullFloat64
		_ = tx.QueryRow(`SELECT MAX(rank) FROM issues WHERE project_id = ?`, pid).Scan(&rank)
		now := clock.Stamp(svc.Clock)
		res, err := tx.Exec(`INSERT INTO issues (project_id, number, title, description, lane_id, priority, reporter_id, rank, created_at, updated_at, type_id, customer_id, customer_lane_id)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			pid, num, title, desc, lane, in.Priority, u.ID, rank.Float64+issues.RankStep, now, now, *typeID, *u.CustomerID, lane)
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
	svc.Issues.NotifyCustomerTicket(id, u.ID, title)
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

// laneBefore is the lane the issue was in before it entered its current lane, when that lane
// still exists and passes ok; else the board's first lane that passes ok.
func laneBefore(q store.Querier, issueID, projectID, current int64, ok func(id int64, done bool) bool) (int64, error) {
	rows, err := q.Query(`SELECT g.lane_id, l.is_done FROM issue_log g JOIN lanes l ON l.id = g.lane_id AND l.project_id = ?
		WHERE g.issue_id = ? AND g.kind = 'lane' AND g.lane_id != ? ORDER BY g.id DESC LIMIT 1`, projectID, issueID, current)
	if err != nil {
		return 0, err
	}
	var prev int64
	var prevDone bool
	found := rows.Next() && rows.Scan(&prev, &prevDone) == nil
	rows.Close()
	if found && ok(prev, prevDone) {
		return prev, nil
	}
	lanes, err := store.ScanAll(q, func(s store.Scanner) ([2]int64, error) {
		var id, done int64
		err := s.Scan(&id, &done)
		return [2]int64{id, done}, err
	}, `SELECT id, is_done FROM lanes WHERE project_id = ? ORDER BY position, id`, projectID)
	if err != nil {
		return 0, err
	}
	for _, l := range lanes {
		if l[0] != current && ok(l[0], l[1] == 1) {
			return l[0], nil
		}
	}
	return current, nil
}

// move puts the ticket into lane (as the customer), records it and remembers that the customer
// knows (no status e-mail about their own action).
func (svc *Service) move(tx *sql.Tx, t *ticketRow, lane int64, u *domain.User) error {
	if lane == t.laneID {
		return nil
	}
	now := clock.Stamp(svc.Clock)
	if _, err := tx.Exec(`UPDATE issues SET lane_id = ?, customer_lane_id = ?, updated_at = ? WHERE id = ?`, lane, lane, now, t.id); err != nil {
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
	var waiting sql.NullInt64
	if err := svc.DB.QueryRow(`SELECT waiting_lane_id FROM projects WHERE id = ?`, t.projectID).Scan(&waiting); err != nil {
		return err
	}
	err = svc.DB.Tx(func(tx *sql.Tx) error {
		now := clock.Stamp(svc.Clock)
		if _, err := tx.Exec(`INSERT INTO comments (issue_id, user_id, body, created_at, updated_at, visibility) VALUES (?, ?, ?, ?, ?, 'external')`, t.id, u.ID, body, now, now); err != nil {
			return err
		}
		if err := issues.AddActivity(tx, t.id, u.ID, "commented", "", "", ""); err != nil {
			return err
		}
		if err := issues.AddContact(tx, t.id, u.ID); err != nil {
			return err
		}
		if _, err := tx.Exec(`UPDATE issues SET updated_at = ? WHERE id = ?`, now, t.id); err != nil {
			return err
		}
		notWaiting := func(id int64, done bool) bool { return !done && (!waiting.Valid || id != waiting.Int64) }
		if t.Done || (waiting.Valid && t.laneID == waiting.Int64) {
			lane, err := laneBefore(tx, t.id, t.projectID, t.laneID, notWaiting)
			if err != nil {
				return err
			}
			return svc.move(tx, t, lane, u)
		}
		return nil
	})
	if err != nil {
		return err
	}
	svc.Events.Publish(t.projectID, realtime.Event{Type: realtime.TypeIssue, IssueKey: t.Key, ActorID: u.ID})
	svc.Issues.NotifyComment(t.id, u.ID, body)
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

// Close serves POST /api/portal/tickets/{key}/close: the customer marks the ticket as solved (it
// moves to the board's first done lane).
func (svc *Service) Close(w http.ResponseWriter, r *http.Request, u *domain.User) error {
	t, err := svc.ticket(u, r.PathValue("key"))
	if err != nil {
		return err
	}
	if !t.Done {
		var lane int64
		err := svc.DB.QueryRow(`SELECT id FROM lanes WHERE project_id = ? AND is_done = 1 ORDER BY position, id LIMIT 1`, t.projectID).Scan(&lane)
		if errors.Is(err, sql.ErrNoRows) {
			return httpx.NewError(409, "no_done_lane", "the board has no done lane")
		}
		if err != nil {
			return err
		}
		if err := svc.DB.Tx(func(tx *sql.Tx) error { return svc.move(tx, t, lane, u) }); err != nil {
			return err
		}
		svc.Events.Publish(t.projectID, realtime.Event{Type: realtime.TypeIssue, IssueKey: t.Key, ActorID: u.ID})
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
	limitKey := "portal-reply:" + strconv.FormatInt(u.ID, 10)
	if svc.Limiter.Blocked(limitKey, maxReplies) {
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

// attachmentRef finds attachment links in Markdown (/api/attachments/12 or …/12?inline=1).
var attachmentRef = regexp.MustCompile(`/api/attachments/(\d+)\b`)

// referenced reports whether attachment id is linked in text.
func referenced(text string, id int64) bool {
	want := strconv.FormatInt(id, 10)
	for _, m := range attachmentRef.FindAllStringSubmatch(text, -1) {
		if m[1] == want {
			return true
		}
	}
	return false
}

// Download serves GET /api/portal/attachments/{id}[?inline=1]: a file of a visible ticket that
// is external or linked in what the customer sees (the description or a reply). A file only
// linked in an internal note is never served, whatever the portal shows.
func (svc *Service) Download(w http.ResponseWriter, r *http.Request, u *domain.User) error {
	id, err := httpx.PathInt(r, "id")
	if err != nil {
		return err
	}
	var at domain.Attachment
	var issueID int64
	var stored string
	err = svc.DB.QueryRow(`SELECT a.id, a.issue_id, a.filename, a.mime, a.size, a.stored_name, a.created_at, a.external FROM attachments a
		JOIN issues i ON i.id = a.issue_id JOIN projects p ON p.id = i.project_id WHERE a.id = ? AND `+visibleSQL, id, *u.CustomerID, *u.CustomerID).
		Scan(&at.ID, &issueID, &at.Filename, &at.Mime, &at.Size, &stored, &at.CreatedAt, &at.External)
	if errors.Is(err, sql.ErrNoRows) {
		return httpx.ErrNotFound
	}
	if err != nil {
		return err
	}
	if !at.External {
		var desc string
		if err := svc.DB.QueryRow(`SELECT description FROM issues WHERE id = ?`, issueID).Scan(&desc); err != nil {
			return err
		}
		ok := referenced(desc, at.ID)
		if !ok {
			bodies, err := store.ScanAll(svc.DB, func(s store.Scanner) (string, error) {
				var b string
				err := s.Scan(&b)
				return b, err
			}, `SELECT body FROM comments WHERE issue_id = ? AND visibility = 'external'`, issueID)
			if err != nil {
				return err
			}
			for _, b := range bodies {
				if referenced(b, at.ID) {
					ok = true
					break
				}
			}
		}
		if !ok {
			return httpx.ErrNotFound
		}
	}
	return svc.Issues.ServeAttachment(w, r, &at, stored, r.URL.Query().Get("inline") == "1")
}

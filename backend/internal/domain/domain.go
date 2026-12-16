// Package domain holds the data types shared by the HTTP API, the MCP server and the
// importer. They mirror the JSON returned by the REST API, so field tags are part of the
// public contract: do not rename them.
package domain

import (
	"regexp"
	"time"
)

// User is an account. PasswordHash and similar secrets never leave the server.
type User struct {
	ID               int64  `json:"id"`
	Email            string `json:"email"`
	Username         string `json:"username"`
	Name             string `json:"name"`
	IsAdmin          bool   `json:"is_admin"`
	IsActive         bool   `json:"is_active"`
	Lang             string `json:"lang"`
	DefaultProjectID *int64 `json:"default_project_id"`
	NotifyEmail      bool   `json:"notify_email"`
	CreatedAt        string `json:"created_at"`
	SSO              bool   `json:"sso"`          // linked to an OIDC identity
	HasPassword      bool   `json:"has_password"` // has a usable local password
	DoneDays         int    `json:"done_days"`    // board without sprints: done lanes show the last N days (0 = all)
	// CustomerID marks an external account: it belongs to this customer (company) and only reaches
	// the customer portal, never a team page or API.
	CustomerID   *int64 `json:"customer_id"`
	CustomerName string `json:"customer_name,omitempty"`
	// MustChangePassword: the password was set by an admin; until the user chooses a new one, only
	// the own profile, the password change and logout answer.
	MustChangePassword bool `json:"must_change_password"`
	// Invited: created with an invitation link and no password chosen yet.
	Invited bool `json:"invited,omitempty"`
	// SSOOnly: created for single sign-on only; it gets no password (nor a link to choose one).
	SSOOnly bool `json:"sso_only,omitempty"`
}

// IsCustomer reports whether u is an external (customer) account.
func (u *User) IsCustomer() bool { return u.CustomerID != nil }

// Project is a board with its own issue keys (KEY-n), lanes, members, sprints and versions.
type Project struct {
	ID          int64  `json:"id"`
	Key         string `json:"key"`
	Name        string `json:"name"`
	Description string `json:"description"`
	UseSprints  bool   `json:"use_sprints"`
	Estimation  string `json:"estimation"` // points | hours | none
	BaseURL     string `json:"base_url"`   // address of links without a request (e-mails, GitLab webhook); "" = main public URL
	// IsSupport makes the project a support board: customers (companies) get access through the
	// portal, its epics are customer tickets. WaitingLaneID is the lane meaning "waiting for the
	// customer" (a reply moves the ticket back, the SLA clock pauses).
	IsSupport     bool   `json:"is_support"`
	WaitingLaneID *int64 `json:"waiting_lane_id"`
	CreatedAt     string `json:"created_at"`
	Role          string `json:"role"`
}

// Lane is a board column; IsDone lanes count as finished, WIPLimit 0 means unlimited.
type Lane struct {
	ID        int64  `json:"id"`
	ProjectID int64  `json:"project_id"`
	Name      string `json:"name"`
	Position  int    `json:"position"`
	IsDone    bool   `json:"is_done"`
	WipLimit  int    `json:"wip_limit"`
}

// Member is a user's role (owner, member, viewer) in a project.
type Member struct {
	UserID   int64  `json:"user_id"`
	Role     string `json:"role"`
	Name     string `json:"name"`
	Username string `json:"username"`
	Email    string `json:"email"`
	IsActive bool   `json:"is_active"`
}

// Sprint is a time box of a project (planned → active → closed).
type Sprint struct {
	ID        int64   `json:"id"`
	ProjectID int64   `json:"project_id"`
	Name      string  `json:"name"`
	Goal      string  `json:"goal"`
	State     string  `json:"state"`
	StartDate *string `json:"start_date"`
	EndDate   *string `json:"end_date"`
	CreatedAt string  `json:"created_at"`
	ClosedAt  *string `json:"closed_at"`
}

// Version is a release target of a project.
type Version struct {
	ID          int64   `json:"id"`
	ProjectID   int64   `json:"project_id"`
	Name        string  `json:"name"`
	Description string  `json:"description"`
	ReleaseDate *string `json:"release_date"`
	Released    bool    `json:"released"`
	CreatedAt   string  `json:"created_at"`
}

// ReleaseStart is the start of an epic "from the previous release": the day after the latest
// release date before the one of its version (versionID). "" without a version, without its
// release date, or when no release lies before it. The frontend computes the same (lib/epics.ts
// releaseStart).
func ReleaseStart(versionID *int64, versions []*Version) string {
	if versionID == nil {
		return ""
	}
	own := ""
	for _, v := range versions {
		if v.ID == *versionID && v.ReleaseDate != nil {
			own = *v.ReleaseDate
		}
	}
	if own == "" {
		return ""
	}
	prev := ""
	for _, v := range versions {
		if v.ReleaseDate != nil && *v.ReleaseDate < own && *v.ReleaseDate > prev {
			prev = *v.ReleaseDate
		}
	}
	if prev == "" {
		return ""
	}
	d, err := time.Parse(time.DateOnly, prev)
	if err != nil {
		return ""
	}
	return d.AddDate(0, 0, 1).Format(time.DateOnly)
}

// Label is a coloured tag of a project; issues can carry any number of them.
// LabelColors is the fixed palette of labels and issue types; the frontend maps each name to a
// light and a dark shade. New labels without a colour take the next one in this order.
var LabelColors = []string{"blue", "green", "orange", "purple", "red", "teal", "pink", "yellow", "indigo", "gray"}

// TypeIcons is the fixed icon set an issue type can use.
var TypeIcons = []string{"task", "bug", "story", "feature", "epic", "improvement", "question", "chore"}

type Label struct {
	ID        int64  `json:"id"`
	ProjectID int64  `json:"project_id"`
	Name      string `json:"name"`
	Color     string `json:"color"`
}

// IssueType is a kind of issue configured per project (Task, Bug, Story …).
type IssueType struct {
	ID        int64  `json:"id"`
	ProjectID int64  `json:"project_id"`
	Name      string `json:"name"`
	Icon      string `json:"icon"`
	Color     string `json:"color"`
	Position  int    `json:"position"`
	IsDefault bool   `json:"is_default"`
	// IsEpic marks the project's epic type (at most one): its issues collect other issues, never
	// run in a sprint and appear on the roadmap.
	IsEpic bool `json:"is_epic"`
}

// IssueSummary is an issue as listed on the board and in the backlog.
type IssueSummary struct {
	ID              int64    `json:"id"`
	ProjectID       int64    `json:"project_id"`
	Number          int64    `json:"number"`
	Key             string   `json:"key"`
	Title           string   `json:"title"`
	LaneID          int64    `json:"lane_id"`
	SprintID        *int64   `json:"sprint_id"`
	ParentID        *int64   `json:"parent_id"`
	ParentKey       *string  `json:"parent_key"`
	Priority        string   `json:"priority"`
	AssigneeID      *int64   `json:"assignee_id"`
	ReporterID      *int64   `json:"reporter_id"`
	Rank            float64  `json:"rank"`
	CreatedAt       string   `json:"created_at"`
	UpdatedAt       string   `json:"updated_at"`
	SubtaskCount    int      `json:"subtask_count"`
	SubtaskDone     int      `json:"subtask_done"`
	CommentCount    int      `json:"comment_count"`
	AttachmentCount int      `json:"attachment_count"`
	Estimate        *float64 `json:"estimate"`
	VersionID       *int64   `json:"version_id"`
	LabelIDs        []int64  `json:"label_ids"`
	TypeID          *int64   `json:"type_id"`
	// EpicID is the epic this issue belongs to (top-level issues only; subtasks follow their parent).
	EpicID  *int64  `json:"epic_id"`
	EpicKey *string `json:"epic_key"`
	// StartDate and TargetDate (YYYY-MM-DD) are set on epics only.
	StartDate  *string `json:"start_date"`
	TargetDate *string `json:"target_date"`
	// StartAfterRelease (epics only, then without StartDate): the epic starts the day after the
	// release before the one of its version; clients compute that date from the project's versions.
	StartAfterRelease bool `json:"start_after_release"`
	// ChildCount / ChildDone count an epic's issues (all of them, closed sprints included).
	ChildCount int `json:"child_count"`
	ChildDone  int `json:"child_done"`
	// CustomerID is the customer (company) of a customer ticket: an epic of a support board.
	CustomerID *int64 `json:"customer_id"`
}

// SearchHit is a search result: the issue plus what a hit list shows without loading the project
// (search spans projects).
type SearchHit struct {
	IssueSummary
	ProjectName  string  `json:"project_name"`
	Status       string  `json:"status"`      // lane name
	StatusTone   string  `json:"status_tone"` // todo (first lane), active or done
	TypeName     *string `json:"type_name"`
	TypeIcon     *string `json:"type_icon"`
	TypeColor    *string `json:"type_color"`
	IsEpic       bool    `json:"is_epic"`
	AssigneeName *string `json:"assignee_name"`
	// EpicTitle is the title of the issue's epic (for subtasks: their parent's).
	EpicTitle *string `json:"epic_title"`
	// Snippet is the part of the description around the match when the title doesn't match.
	Snippet string `json:"snippet,omitempty"`
}

// IssueDetail is an issue with comments, attachments, history, subtasks and links (issue panel).
type IssueDetail struct {
	IssueSummary
	Description string         `json:"description"`
	ProjectKey  string         `json:"project_key"`
	Role        string         `json:"role"`
	Subtasks    []IssueSummary `json:"subtasks"`
	Children    []IssueSummary `json:"children,omitempty"` // an epic's issues (epics only)
	Comments    []Comment      `json:"comments"`
	Attachments []Attachment   `json:"attachments"`
	Activities  []Activity     `json:"activities"`
	WatcherIDs  []int64        `json:"watcher_ids"`
	// CustomerName and Contacts (the customer accounts that get its e-mails) of a customer ticket.
	CustomerName string    `json:"customer_name,omitempty"`
	Contacts     []Contact `json:"contacts,omitempty"`
}

// Contact is a customer account involved in a customer ticket.
type Contact struct {
	ID       int64  `json:"id"`
	Name     string `json:"name"`
	Email    string `json:"email"`
	IsActive bool   `json:"is_active"`
	Pending  bool   `json:"pending,omitempty"` // invited, no password chosen yet
}

// Customer is a company whose accounts use the customer portal.
type Customer struct {
	ID        int64  `json:"id"`
	Name      string `json:"name"`
	CreatedAt string `json:"created_at"`
}

// Comment visibilities: internal notes are for the team only, external replies reach the customer.
const (
	VisibilityInternal = "internal"
	VisibilityExternal = "external"
)

// Comment is a Markdown comment on an issue.
type Comment struct {
	ID        int64  `json:"id"`
	UserID    *int64 `json:"user_id"`
	UserName  string `json:"user_name"`
	Body      string `json:"body"`
	CreatedAt string `json:"created_at"`
	UpdatedAt string `json:"updated_at"`
	// Visibility is internal or external (reply to / from the customer).
	Visibility string `json:"visibility"`
	// ByCustomer marks a comment written by a customer account (always external).
	ByCustomer bool `json:"by_customer,omitempty"`
}

// Attachment is a file attached to an issue (content in the blob store).
type Attachment struct {
	ID        int64  `json:"id"`
	UserID    *int64 `json:"user_id"`
	UserName  string `json:"user_name"`
	Filename  string `json:"filename"`
	Mime      string `json:"mime"`
	Size      int64  `json:"size"`
	CreatedAt string `json:"created_at"`
	// External attachments are listed for the customer in the portal.
	External bool `json:"external"`
}

// Activity is one history entry of an issue (UserID nil = system, e.g. GitLab).
type Activity struct {
	ID        int64  `json:"id"`
	UserID    *int64 `json:"user_id"`
	UserName  string `json:"user_name"`
	Action    string `json:"action"`
	Field     string `json:"field"`
	OldValue  string `json:"old_value"`
	NewValue  string `json:"new_value"`
	CreatedAt string `json:"created_at"`
}

// IssueLink is a typed relation between two issues, as seen from one of them.
type IssueLink struct {
	ID        int64  `json:"id"`
	Type      string `json:"type"`
	SourceID  int64  `json:"source_id"`
	TargetID  int64  `json:"target_id"`
	SourceKey string `json:"source_key"`
	TargetKey string `json:"target_key"`
	CreatedAt string `json:"created_at"`
	// Foreign is the end in another project (cross-project links only), so the reader needs no
	// issue list of that project.
	Foreign *LinkedIssue `json:"foreign,omitempty"`
}

// LinkedIssue describes the issue at the other-project end of a link. When the reader cannot see
// that project, only Hidden, Key and Done are set (and the link's id of that end is 0).
type LinkedIssue struct {
	Hidden      bool   `json:"hidden,omitempty"`
	ID          int64  `json:"id,omitempty"`
	Key         string `json:"key"`
	ProjectKey  string `json:"project_key,omitempty"`
	ProjectName string `json:"project_name,omitempty"`
	Title       string `json:"title,omitempty"`
	Status      string `json:"status,omitempty"`
	StatusTone  string `json:"status_tone,omitempty"` // todo (first lane), active or done
	Done        bool   `json:"done"`                  // done lane, or left in a closed sprint
}

// APIToken is a personal API token as listed to its owner (never the token itself).
type APIToken struct {
	ID         int64   `json:"id"`
	Name       string  `json:"name"`
	Prefix     string  `json:"prefix"`
	CreatedAt  string  `json:"created_at"`
	LastUsedAt *string `json:"last_used_at"`
	ExpiresAt  *string `json:"expires_at"`
}

// NotificationItem is one entry of the in-app notification inbox.
type NotificationItem struct {
	ID         int64  `json:"id"`
	Kind       string `json:"kind"`
	IssueKey   string `json:"issue_key"`
	IssueTitle string `json:"issue_title"`
	ProjectKey string `json:"project_key"`
	ActorID    *int64 `json:"actor_id"`
	ActorName  string `json:"actor_name"`
	Detail     string `json:"detail"`
	Read       bool   `json:"read"`
	CreatedAt  string `json:"created_at"`
}

// ProjectKeyRe is the rule for project keys: 2–10 upper-case letters/digits, starting with a letter.
var ProjectKeyRe = regexp.MustCompile(`^[A-Z][A-Z0-9]{1,9}$`)

// ValidProjectKey reports whether s is a valid project key.
func ValidProjectKey(s string) bool { return ProjectKeyRe.MatchString(s) }

// InverseLinkType names a link type as seen from the target issue
// ("blocks" → "blocked_by", "duplicates" → "duplicated_by", "relates" stays).
func InverseLinkType(t string) string {
	switch t {
	case "blocks":
		return "blocked_by"
	case "duplicates":
		return "duplicated_by"
	}
	return t
}

// ValidEstimation reports whether mode is a project estimation unit: points, hours or none.
func ValidEstimation(mode string) bool { return mode == "points" || mode == "hours" || mode == "none" }

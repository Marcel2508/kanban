// Package domain holds the data types shared by the HTTP API, the MCP server and the
// importer. They mirror the JSON returned by the REST API, so field tags are part of the
// public contract: do not rename them.
package domain

import "regexp"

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
}

type Project struct {
	ID          int64  `json:"id"`
	Key         string `json:"key"`
	Name        string `json:"name"`
	Description string `json:"description"`
	UseSprints  bool   `json:"use_sprints"`
	Estimation  string `json:"estimation"` // points | hours | none
	CreatedAt   string `json:"created_at"`
	Role        string `json:"role"`
}

type Lane struct {
	ID        int64  `json:"id"`
	ProjectID int64  `json:"project_id"`
	Name      string `json:"name"`
	Position  int    `json:"position"`
	IsDone    bool   `json:"is_done"`
	WipLimit  int    `json:"wip_limit"`
}

type Member struct {
	UserID   int64  `json:"user_id"`
	Role     string `json:"role"`
	Name     string `json:"name"`
	Username string `json:"username"`
	Email    string `json:"email"`
	IsActive bool   `json:"is_active"`
}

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

type Version struct {
	ID          int64   `json:"id"`
	ProjectID   int64   `json:"project_id"`
	Name        string  `json:"name"`
	Description string  `json:"description"`
	ReleaseDate *string `json:"release_date"`
	Released    bool    `json:"released"`
	CreatedAt   string  `json:"created_at"`
}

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
}

type IssueDetail struct {
	IssueSummary
	Description string         `json:"description"`
	ProjectKey  string         `json:"project_key"`
	Role        string         `json:"role"`
	Subtasks    []IssueSummary `json:"subtasks"`
	Comments    []Comment      `json:"comments"`
	Attachments []Attachment   `json:"attachments"`
	Activities  []Activity     `json:"activities"`
	WatcherIDs  []int64        `json:"watcher_ids"`
}

type Comment struct {
	ID        int64  `json:"id"`
	UserID    *int64 `json:"user_id"`
	UserName  string `json:"user_name"`
	Body      string `json:"body"`
	CreatedAt string `json:"created_at"`
	UpdatedAt string `json:"updated_at"`
}

type Attachment struct {
	ID        int64  `json:"id"`
	UserID    *int64 `json:"user_id"`
	UserName  string `json:"user_name"`
	Filename  string `json:"filename"`
	Mime      string `json:"mime"`
	Size      int64  `json:"size"`
	CreatedAt string `json:"created_at"`
}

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

type IssueLink struct {
	ID        int64  `json:"id"`
	Type      string `json:"type"`
	SourceID  int64  `json:"source_id"`
	TargetID  int64  `json:"target_id"`
	SourceKey string `json:"source_key"`
	TargetKey string `json:"target_key"`
	CreatedAt string `json:"created_at"`
}

type APIToken struct {
	ID         int64   `json:"id"`
	Name       string  `json:"name"`
	Prefix     string  `json:"prefix"`
	CreatedAt  string  `json:"created_at"`
	LastUsedAt *string `json:"last_used_at"`
	ExpiresAt  *string `json:"expires_at"`
}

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

package jira

import "encoding/json"

// Jira REST JSON shapes (only the fields the importer uses).

type apiUser struct {
	AccountID    string `json:"accountId"` // Cloud
	Key          string `json:"key"`       // Server
	Name         string `json:"name"`      // Server username
	DisplayName  string `json:"displayName"`
	EmailAddress string `json:"emailAddress"`
	Active       *bool  `json:"active"`
}

func (u *apiUser) id() string {
	if u == nil {
		return ""
	}
	switch {
	case u.AccountID != "":
		return u.AccountID
	case u.Key != "":
		return u.Key
	}
	return u.Name
}

type apiStatus struct {
	ID             string `json:"id"`
	Name           string `json:"name"`
	StatusCategory struct {
		Key string `json:"key"` // new | indeterminate | done
	} `json:"statusCategory"`
}

type apiComment struct {
	ID      string          `json:"id"`
	Author  *apiUser        `json:"author"`
	Body    json.RawMessage `json:"body"` // ADF (v3) or wiki string (v2)
	Created string          `json:"created"`
	Updated string          `json:"updated"`
}

type apiCommentPage struct {
	Comments   []apiComment `json:"comments"`
	StartAt    int          `json:"startAt"`
	MaxResults int          `json:"maxResults"`
	Total      int          `json:"total"`
}

type apiAttachment struct {
	ID       string   `json:"id"`
	Filename string   `json:"filename"`
	Author   *apiUser `json:"author"`
	Created  string   `json:"created"`
	Size     int64    `json:"size"`
	MimeType string   `json:"mimeType"`
	Content  string   `json:"content"`
}

type apiIssueRef struct {
	ID  string `json:"id"`
	Key string `json:"key"`
}

type apiLink struct {
	Type struct {
		Name    string `json:"name"`
		Inward  string `json:"inward"`
		Outward string `json:"outward"`
	} `json:"type"`
	InwardIssue  *apiIssueRef `json:"inwardIssue"`
	OutwardIssue *apiIssueRef `json:"outwardIssue"`
}

type apiFields struct {
	Summary     string          `json:"summary"`
	Description json.RawMessage `json:"description"`
	Status      apiStatus       `json:"status"`
	Priority    *struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	} `json:"priority"`
	IssueType struct {
		Name    string `json:"name"`
		Subtask bool   `json:"subtask"`
	} `json:"issuetype"`
	Assignee *apiUser `json:"assignee"`
	Reporter *apiUser `json:"reporter"`
	Parent   *struct {
		ID  string `json:"id"`
		Key string `json:"key"`
	} `json:"parent"`
	Created    string   `json:"created"`
	Updated    string   `json:"updated"`
	Labels     []string `json:"labels"`
	Components []struct {
		Name string `json:"name"`
	} `json:"components"`
	FixVersions []struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	} `json:"fixVersions"`
	TimeOriginalEstimate *float64        `json:"timeoriginalestimate"`
	IssueLinks           []apiLink       `json:"issuelinks"`
	Attachment           []apiAttachment `json:"attachment"`
	Comment              *apiCommentPage `json:"comment"`
}

type apiIssue struct {
	ID     string          `json:"id"`
	Key    string          `json:"key"`
	Fields json.RawMessage `json:"fields"`
}

// fieldIDs are custom field ids discovered via /field (never hard-coded).
type fieldIDs struct {
	Sprint      string
	StoryPoints []string // e.g. "Story Points" (company-managed) and "Story point estimate" (team-managed)
	Rank        string
	EpicLink    string
}

func (f fieldIDs) list() []string {
	var out []string
	for _, id := range append([]string{f.Sprint, f.Rank, f.EpicLink}, f.StoryPoints...) {
		if id != "" {
			out = append(out, id)
		}
	}
	return out
}

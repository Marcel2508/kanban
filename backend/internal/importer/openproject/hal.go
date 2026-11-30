package openproject

import (
	"encoding/json"
	"net/url"
	"strconv"
	"strings"
)

// HAL+JSON wire types of the OpenProject API v3 (only the fields the importer uses).

type halLink struct {
	Href  string `json:"href"`
	Title string `json:"title"`
}

type halText struct {
	Raw string `json:"raw"`
}

type halCollection struct {
	Total    int `json:"total"`
	Count    int `json:"count"`
	PageSize int `json:"pageSize"`
	Offset   int `json:"offset"`
	Embedded struct {
		Elements []json.RawMessage `json:"elements"`
	} `json:"_embedded"`
	Links struct {
		NextByOffset *halLink `json:"nextByOffset"`
	} `json:"_links"`
}

type apiProject struct {
	ID          int64   `json:"id"`
	Identifier  string  `json:"identifier"`
	Name        string  `json:"name"`
	Description halText `json:"description"`
}

type apiWorkPackage struct {
	ID            int64    `json:"id"`
	Subject       string   `json:"subject"`
	Description   halText  `json:"description"`
	StoryPoints   *float64 `json:"storyPoints"`
	EstimatedTime *string  `json:"estimatedTime"`
	StartDate     string   `json:"startDate"` // YYYY-MM-DD or null
	DueDate       string   `json:"dueDate"`   // YYYY-MM-DD or null
	CreatedAt     string   `json:"createdAt"`
	UpdatedAt     string   `json:"updatedAt"`
	Links         struct {
		Status      halLink `json:"status"`
		Type        halLink `json:"type"`
		Priority    halLink `json:"priority"`
		Assignee    halLink `json:"assignee"`
		Responsible halLink `json:"responsible"`
		Author      halLink `json:"author"`
		Parent      halLink `json:"parent"`
		Version     halLink `json:"version"`
		Category    halLink `json:"category"`
	} `json:"_links"`
}

type apiStatus struct {
	ID        int64  `json:"id"`
	Name      string `json:"name"`
	Position  int    `json:"position"`
	IsClosed  bool   `json:"isClosed"`
	IsDefault bool   `json:"isDefault"` // status of newly created work packages
}

type apiPriority struct {
	ID       int64  `json:"id"`
	Name     string `json:"name"`
	Position int    `json:"position"`
}

type apiUser struct {
	ID     int64  `json:"id"`
	Name   string `json:"name"`
	Login  string `json:"login"`
	Email  string `json:"email"`
	Status string `json:"status"`
}

type apiVersion struct {
	ID          int64   `json:"id"`
	Name        string  `json:"name"`
	Description halText `json:"description"`
	StartDate   string  `json:"startDate"`
	EndDate     string  `json:"endDate"`
	Status      string  `json:"status"` // open | locked | closed
}

type apiActivity struct {
	ID        int64   `json:"id"`
	Type      string  `json:"_type"`
	Comment   halText `json:"comment"`
	CreatedAt string  `json:"createdAt"`
	UpdatedAt string  `json:"updatedAt"`
	Links     struct {
		User halLink `json:"user"`
	} `json:"_links"`
}

type apiAttachment struct {
	ID          int64  `json:"id"`
	FileName    string `json:"fileName"`
	FileSize    int64  `json:"fileSize"`
	ContentType string `json:"contentType"`
	CreatedAt   string `json:"createdAt"`
	Links       struct {
		Author           halLink `json:"author"`
		DownloadLocation halLink `json:"downloadLocation"`
	} `json:"_links"`
}

type apiRelation struct {
	ID    int64  `json:"id"`
	Type  string `json:"type"`
	Links struct {
		From halLink `json:"from"`
		To   halLink `json:"to"`
	} `json:"_links"`
}

// hrefID extracts the trailing numeric id and the resource kind from "/api/v3/users/5".
func hrefID(href string) (kind string, id int64, ok bool) {
	if href == "" {
		return "", 0, false
	}
	u, err := url.Parse(href)
	if err != nil {
		return "", 0, false
	}
	parts := strings.Split(strings.Trim(u.Path, "/"), "/")
	if len(parts) < 2 {
		return "", 0, false
	}
	n, err := strconv.ParseInt(parts[len(parts)-1], 10, 64)
	if err != nil {
		return "", 0, false
	}
	return parts[len(parts)-2], n, true
}

func idStr(n int64) string { return strconv.FormatInt(n, 10) }

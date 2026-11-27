package app

import "kanban/internal/domain"

// Aliases keep the app package readable while the shared types live in internal/domain.
type (
	User             = domain.User
	Project          = domain.Project
	Lane             = domain.Lane
	Member           = domain.Member
	Sprint           = domain.Sprint
	Version          = domain.Version
	IssueSummary     = domain.IssueSummary
	IssueDetail      = domain.IssueDetail
	Comment          = domain.Comment
	Attachment       = domain.Attachment
	Activity         = domain.Activity
	IssueLink        = domain.IssueLink
	APIToken         = domain.APIToken
	NotificationItem = domain.NotificationItem
)

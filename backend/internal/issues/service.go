package issues

import (
	"kanban/internal/access"
	"kanban/internal/blob"
	"kanban/internal/clock"
	"kanban/internal/notify"
	"kanban/internal/realtime"
	"kanban/internal/store"
)

// Limits provides the configured upload limit.
type Limits interface {
	MaxUploadMB() int64
}

// Notifier sends notifications to involved users (implemented by *notify.Service).
type Notifier interface {
	Notify(n notify.Notification)
}

// Service serves the issue, comment, attachment and link endpoints.
type Service struct {
	DB          *store.DB
	Auth        access.Authorizer
	Events      realtime.Publisher
	Attachments blob.Store
	Limits      Limits
	Notifier    Notifier
	Clock       clock.Clock  // nil: system clock
	Links       OneTimeLinks // one-time upload/download links
	// CustomerMail queues e-mails to the contacts of customer tickets (nil: none).
	CustomerMail CustomerMail
}

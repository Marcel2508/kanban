package issues

// One-time upload links: an API client (e.g. an AI agent working through MCP) asks for a
// short-lived URL and uploads a local file to it with a plain multipart POST, without
// putting its API token into the command. A link is bound to its creator and one issue,
// expires after UploadLinkTTL and works once; permissions are checked again on use.

import (
	"kanban/internal/access"
	"kanban/internal/clock"
	"kanban/internal/domain"
	"kanban/internal/httpx"
	"kanban/internal/tokenutil"
	"net/http"
	"net/url"
	"sync"
	"time"
)

// UploadLinkTTL is how long an upload link stays valid.
const UploadLinkTTL = 15 * time.Minute

// maxUploadLinks bounds the outstanding links (old ones are pruned first).
const maxUploadLinks = 1000

type uploadLink struct {
	userID  int64
	key     string
	expires time.Time
}

// UploadLinks keeps the outstanding one-time upload links in memory (lost on restart,
// which only means a client has to ask for a new one).
type UploadLinks struct {
	mu sync.Mutex
	m  map[string]uploadLink
}

func (l *UploadLinks) create(userID int64, key string, now time.Time) string {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.m == nil {
		l.m = map[string]uploadLink{}
	}
	for t, v := range l.m {
		if !now.Before(v.expires) {
			delete(l.m, t)
		}
	}
	for t := range l.m {
		if len(l.m) < maxUploadLinks {
			break
		}
		delete(l.m, t)
	}
	t := tokenutil.RandomHex(24)
	l.m[t] = uploadLink{userID: userID, key: key, expires: now.Add(UploadLinkTTL)}
	return t
}

// take removes and returns a valid link.
func (l *UploadLinks) take(t string, now time.Time) (uploadLink, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	v, ok := l.m[t]
	if !ok {
		return uploadLink{}, false
	}
	delete(l.m, t)
	return v, now.Before(v.expires)
}

func (svc *Service) now() time.Time {
	if svc.Clock == nil {
		return clock.System{}.Now()
	}
	return svc.Clock.Now()
}

// CreateUploadLink issues a one-time upload URL (path relative to the site) for an issue
// the caller may edit.
func (svc *Service) CreateUploadLink(w http.ResponseWriter, r *http.Request, u *domain.User) error {
	s, role, err := svc.ForUser(u, r.PathValue("key"))
	if err != nil {
		return err
	}
	if !access.CanEdit(role) {
		return httpx.ErrForbidden
	}
	now := svc.now()
	t := svc.UploadLinks.create(u.ID, s.Key, now)
	httpx.WriteJSON(w, 201, map[string]any{
		"path":          "/api/uploads/" + url.PathEscape(t),
		"issue_key":     s.Key,
		"expires_at":    now.Add(UploadLinkTTL).UTC().Format(time.RFC3339),
		"max_upload_mb": svc.Limits.MaxUploadMB(),
	})
	return nil
}

// UploadViaLink stores the uploaded files with a one-time link (public route: the link
// is the credential). The link's user must still be active and allowed to edit the issue.
func (svc *Service) UploadViaLink(w http.ResponseWriter, r *http.Request) error {
	link, ok := svc.UploadLinks.take(r.PathValue("ticket"), svc.now())
	if !ok {
		return httpx.NewError(404, "upload_link_invalid", "upload link is invalid, used or expired")
	}
	u, err := access.UserByID(svc.DB, link.userID)
	if err != nil || !u.IsActive {
		return httpx.NewError(404, "upload_link_invalid", "upload link is invalid, used or expired")
	}
	s, role, err := svc.ForUser(u, link.key)
	if err != nil {
		return err
	}
	if !access.CanEdit(role) {
		return httpx.ErrForbidden
	}
	return svc.storeUploads(w, r, u, s)
}

package issues

// One-time links: an API client (e.g. an AI agent working through MCP) asks for a
// short-lived URL and transfers a file with plain curl, without putting its API token
// into the command or the file's bytes into the conversation. A link is bound to its
// creator, expires after LinkTTL and works once; permissions are checked again on use.
//   - upload link:   POST multipart files to one issue
//   - download link: GET one attachment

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

// LinkTTL is how long a one-time link stays valid.
const LinkTTL = 15 * time.Minute

// maxLinks bounds the outstanding links (expired ones are pruned first).
const maxLinks = 1000

type linkKind int

const (
	linkUpload linkKind = iota + 1
	linkDownload
)

type oneTimeLink struct {
	kind         linkKind
	userID       int64
	key          string // upload: issue key
	attachmentID int64  // download
	expires      time.Time
}

// OneTimeLinks keeps the outstanding links in memory (lost on restart, which only means
// a client has to ask for a new one).
type OneTimeLinks struct {
	mu sync.Mutex
	m  map[string]oneTimeLink
}

func (l *OneTimeLinks) create(v oneTimeLink, now time.Time) string {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.m == nil {
		l.m = map[string]oneTimeLink{}
	}
	for t, x := range l.m {
		if !now.Before(x.expires) {
			delete(l.m, t)
		}
	}
	for t := range l.m {
		if len(l.m) < maxLinks {
			break
		}
		delete(l.m, t)
	}
	t := tokenutil.RandomHex(24)
	v.expires = now.Add(LinkTTL)
	l.m[t] = v
	return t
}

// take removes and returns a valid link of the given kind.
func (l *OneTimeLinks) take(t string, kind linkKind, now time.Time) (oneTimeLink, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	v, ok := l.m[t]
	if !ok || v.kind != kind {
		return oneTimeLink{}, false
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

var errLinkInvalid = httpx.NewError(404, "link_invalid", "link is invalid, used or expired")

// linkUser takes a link and loads its (still active) user.
func (svc *Service) linkUser(r *http.Request, kind linkKind) (oneTimeLink, *domain.User, error) {
	link, ok := svc.Links.take(r.PathValue("ticket"), kind, svc.now())
	if !ok {
		return link, nil, errLinkInvalid
	}
	u, err := access.UserByID(svc.DB, link.userID)
	if err != nil || !u.IsActive {
		return link, nil, errLinkInvalid
	}
	return link, u, nil
}

func (svc *Service) writeLink(w http.ResponseWriter, path, t string, extra map[string]any) {
	out := map[string]any{"path": path + url.PathEscape(t), "expires_at": svc.now().Add(LinkTTL).UTC().Format(time.RFC3339)}
	for k, v := range extra {
		out[k] = v
	}
	httpx.WriteJSON(w, 201, out)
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
	t := svc.Links.create(oneTimeLink{kind: linkUpload, userID: u.ID, key: s.Key}, svc.now())
	svc.writeLink(w, "/api/uploads/", t, map[string]any{"issue_key": s.Key, "max_upload_mb": svc.Limits.MaxUploadMB()})
	return nil
}

// UploadViaLink stores the uploaded files with a one-time link (public route: the link
// is the credential). The link's user must still be active and allowed to edit the issue.
func (svc *Service) UploadViaLink(w http.ResponseWriter, r *http.Request) error {
	link, u, err := svc.linkUser(r, linkUpload)
	if err != nil {
		return err
	}
	s, role, err := svc.ForUser(u, link.key)
	if err != nil {
		return err
	}
	if !access.CanEdit(role) {
		return httpx.ErrForbidden
	}
	return svc.StoreUploads(w, r, u, s, false)
}

// CreateDownloadLink issues a one-time download URL for an attachment the caller can see.
func (svc *Service) CreateDownloadLink(w http.ResponseWriter, r *http.Request, u *domain.User) error {
	id, err := httpx.PathInt(r, "id")
	if err != nil {
		return err
	}
	at, _, _, _, err := svc.attachmentForUser(u, id)
	if err != nil {
		return err
	}
	t := svc.Links.create(oneTimeLink{kind: linkDownload, userID: u.ID, attachmentID: at.ID}, svc.now())
	svc.writeLink(w, "/api/downloads/", t, map[string]any{"attachment_id": at.ID, "filename": at.Filename, "size": at.Size})
	return nil
}

// DownloadViaLink serves an attachment with a one-time link (public route: the link is
// the credential); the link's user must still have access to the attachment's project.
func (svc *Service) DownloadViaLink(w http.ResponseWriter, r *http.Request) error {
	link, u, err := svc.linkUser(r, linkDownload)
	if err != nil {
		return err
	}
	at, stored, _, _, err := svc.attachmentForUser(u, link.attachmentID)
	if err != nil {
		return err
	}
	return svc.ServeAttachment(w, r, at, stored, false)
}

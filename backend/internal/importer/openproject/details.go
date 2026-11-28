package openproject

import (
	"context"
	"encoding/json"
	"fmt"
	"kanban/internal/importer"
	"math"
	"sort"
	"strings"
	"sync"
)

// Fetch stages that load per-item data with bounded concurrency, and status ordering.

// wpDetails holds the data fetched per work package after the list.
type wpDetails struct {
	activities  []apiActivity // only entries with a comment
	attachments []apiAttachment
	relations   []apiRelation
}

// fetchDetails loads comments, attachments and relations of every work package with at most
// concurrency parallel requests. The first error cancels the remaining work.
func (c *apiClient) fetchDetails(ctx context.Context, wps []apiWorkPackage, concurrency int, logf func(string, ...any)) ([]wpDetails, error) {
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	out := make([]wpDetails, len(wps))
	var (
		wg   sync.WaitGroup
		mu   sync.Mutex
		done int
	)
	sem := make(chan struct{}, max(concurrency, 1))
	for i := range wps {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			if ctx.Err() != nil {
				return
			}
			id := idStr(wps[i].ID)
			d, err := c.fetchWorkPackageDetails(ctx, id)
			if err != nil {
				cancel(fmt.Errorf("work package #%s: %w", id, err))
				return
			}
			mu.Lock()
			defer mu.Unlock()
			out[i] = d
			done++
			if done%100 == 0 {
				logf("details: %d/%d work packages", done, len(wps))
			}
		}(i)
	}
	wg.Wait()
	if err := context.Cause(ctx); err != nil {
		return nil, err
	}
	return out, nil
}

func (c *apiClient) fetchWorkPackageDetails(ctx context.Context, id string) (wpDetails, error) {
	var d wpDetails
	base := "/api/v3/work_packages/" + id
	if err := c.collect(ctx, base+"/activities", nil, func(raw json.RawMessage) error {
		var a apiActivity
		if err := json.Unmarshal(raw, &a); err != nil {
			return err
		}
		if strings.TrimSpace(a.Comment.Raw) != "" {
			d.activities = append(d.activities, a)
		}
		return nil
	}); err != nil {
		return d, err
	}
	if err := c.collect(ctx, base+"/attachments", nil, func(raw json.RawMessage) error {
		var at apiAttachment
		if err := json.Unmarshal(raw, &at); err != nil {
			return err
		}
		d.attachments = append(d.attachments, at)
		return nil
	}); err != nil {
		return d, err
	}
	err := c.collect(ctx, base+"/relations", nil, func(raw json.RawMessage) error {
		var r apiRelation
		if err := json.Unmarshal(raw, &r); err != nil {
			return err
		}
		d.relations = append(d.relations, r)
		return nil
	})
	return d, err
}

// fetchUsers completes the referenced users (name, login, e-mail, status), each fetched once.
// Users that cannot be read (deleted, anonymous, no permission) keep the name from the link title
// and are marked inactive. It returns the logins by user id and the number of users without a
// visible e-mail address (only admins can read e-mails).
func (c *apiClient) fetchUsers(ctx context.Context, users map[int64]*importer.User, order []int64, concurrency int) (map[int64]string, int) {
	logins := map[int64]string{}
	noEmail := 0
	var wg sync.WaitGroup
	var mu sync.Mutex
	sem := make(chan struct{}, max(concurrency, 1))
	for _, id := range order {
		wg.Add(1)
		go func(id int64) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			var u apiUser
			err := c.get(ctx, "/api/v3/users/"+idStr(id), nil, &u)
			mu.Lock()
			defer mu.Unlock()
			iu := users[id]
			if err != nil {
				iu.Active = false
				return
			}
			if u.Name != "" {
				iu.Name = u.Name
			}
			iu.Username = u.Login
			iu.Email = strings.TrimSpace(u.Email)
			iu.Active = u.Status == "" || u.Status == "active"
			logins[id] = u.Login
			if iu.Email == "" {
				noEmail++
			}
		}(id)
	}
	wg.Wait()
	return logins, noEmail
}

// boardStatuses returns the statuses used by the work packages, in board order (left → right):
// the initial status first (OpenProject's default status or a typical "new/open/to do" name),
// closed statuses last, OpenProject's position order in between. Position alone is not a
// workflow order: it follows creation, so a status added later (e.g. "Offen") would end up
// right of "Erledigt". Statuses missing from the global list (no permission) take their name
// from the link title.
func boardStatuses(wps []apiWorkPackage, known map[int64]apiStatus) []importer.Status {
	used := map[int64]bool{}
	for _, wp := range wps {
		if _, id, ok := hrefID(wp.Links.Status.Href); ok {
			used[id] = true
		}
	}
	list := make([]apiStatus, 0, len(used))
	for id := range used {
		st, ok := known[id]
		if !ok {
			st = apiStatus{ID: id, Position: math.MaxInt32}
			for _, wp := range wps {
				if _, sid, _ := hrefID(wp.Links.Status.Href); sid == id {
					st.Name = wp.Links.Status.Title
					break
				}
			}
		}
		list = append(list, st)
	}
	sort.Slice(list, func(i, j int) bool {
		if ri, rj := statusStage(list[i]), statusStage(list[j]); ri != rj {
			return ri < rj
		}
		if list[i].Position != list[j].Position {
			return list[i].Position < list[j].Position
		}
		return list[i].ID < list[j].ID
	})
	out := make([]importer.Status, len(list))
	for i, st := range list {
		out[i] = importer.Status{ExternalID: idStr(st.ID), Name: st.Name, IsDone: st.IsClosed, Position: i}
	}
	return out
}

// initialStatusNames are status names (lower case) that mean "not started yet".
var initialStatusNames = map[string]bool{
	"new": true, "neu": true, "offen": true, "open": true, "to do": true, "todo": true,
	"backlog": true, "nicht begonnen": true, "not started": true,
}

// statusStage groups a status for the board order: 0 = not started, 1 = in progress, 2 = closed.
func statusStage(st apiStatus) int {
	switch {
	case st.IsClosed:
		return 2
	case st.IsDefault || initialStatusNames[strings.ToLower(strings.TrimSpace(st.Name))]:
		return 0
	default:
		return 1
	}
}

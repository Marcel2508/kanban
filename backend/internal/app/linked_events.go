package app

import (
	"kanban/internal/issues"
	"kanban/internal/realtime"
	"kanban/internal/store"
	"log"
)

// linkedEvents also tells the projects of issues linked to a changed issue (cross-project links), so
// their boards refresh blocked markers and the linked issue's title and status. The extra event
// carries no issue key: those boards only need to refetch their own lists.
type linkedEvents struct {
	realtime.Publisher
	db store.Querier
}

func (p linkedEvents) Publish(pid int64, e realtime.Event) {
	p.Publisher.Publish(pid, e)
	if e.Type != realtime.TypeIssue || e.IssueKey == "" {
		return
	}
	others, err := issues.LinkedProjects(p.db, e.IssueKey)
	if err != nil {
		log.Printf("linked projects of %s: %v", e.IssueKey, err)
		return
	}
	for _, other := range others {
		if other != pid {
			p.Publisher.Publish(other, realtime.Event{Type: realtime.TypeIssue, ActorID: e.ActorID})
		}
	}
}

import { useEffect, useRef } from 'react'
import { useQueryClient } from '@tanstack/react-query'
import { qk } from '../api'
import { subscribeEvents, type StreamEvent } from '../lib/eventStream'

interface ProjectEvent {
  type: 'issue' | 'issue_deleted' | 'project' | 'project_deleted'
  issue_key?: string
}

/**
 * Live updates of a project (the tab's shared event stream, lib/eventStream): refetch whatever changed.
 * `onProjectDeleted` is called when the project disappears (e.g. to navigate away).
 */
export function useProjectEvents(key: string | undefined, onProjectDeleted?: () => void) {
  const qc = useQueryClient()
  const onDeleted = useRef(onProjectDeleted)
  onDeleted.current = onProjectDeleted

  useEffect(() => {
    if (!key) return
    const onEvent = (raw: StreamEvent) => {
      const e = raw as ProjectEvent
      switch (e.type) {
        case 'issue':
        case 'issue_deleted':
          qc.invalidateQueries({ queryKey: qk.issues(key) })
          if (e.issue_key) qc.invalidateQueries({ queryKey: qk.issue(e.issue_key) })
          // A parent's subtask list may have changed too: refresh other open issues of this project.
          qc.invalidateQueries({
            queryKey: qk.allIssues,
            predicate: (q) => q.queryKey[1] !== e.issue_key && String(q.queryKey[1]).startsWith(key + '-'),
          })
          break
        case 'project':
          qc.invalidateQueries({ queryKey: qk.project(key) })
          qc.invalidateQueries({ queryKey: qk.issues(key) })
          qc.invalidateQueries({ queryKey: qk.me })
          break
        case 'project_deleted':
          qc.invalidateQueries({ queryKey: qk.me })
          onDeleted.current?.()
          break
      }
    }
    // On every (re)connect (also when a hidden tab is shown again) catch up on missed events.
    return subscribeEvents({ project: key, onEvent, onOpen: () => qc.invalidateQueries({ queryKey: qk.issues(key) }) })
  }, [key, qc])
}

import { useEffect, useRef } from 'react'
import { useQueryClient } from '@tanstack/react-query'
import { qk } from '../api'

interface ProjectEvent {
  type: 'issue' | 'issue_deleted' | 'project' | 'project_deleted'
  issue_key?: string
}

/**
 * Live updates via Server-Sent Events (/api/projects/{key}/events): refetch whatever changed.
 * `onProjectDeleted` is called when the project disappears (e.g. to navigate away).
 */
export function useProjectEvents(key: string | undefined, onProjectDeleted?: () => void) {
  const qc = useQueryClient()
  const onDeleted = useRef(onProjectDeleted)
  onDeleted.current = onProjectDeleted

  useEffect(() => {
    if (!key) return
    const es = new EventSource(`/api/projects/${encodeURIComponent(key)}/events`)
    es.onmessage = (msg) => {
      let e: ProjectEvent
      try {
        e = JSON.parse(msg.data as string) as ProjectEvent
      } catch {
        return // ignore malformed events
      }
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
    // EventSource reconnects by itself; refetch on (re)open to catch up on missed events.
    es.onopen = () => qc.invalidateQueries({ queryKey: qk.issues(key) })
    return () => es.close()
  }, [key, qc])
}

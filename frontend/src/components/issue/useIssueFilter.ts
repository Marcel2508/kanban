import { useEffect, useState } from 'react'
import { dropMissingEpic, parseFilter, sanitizeFilter, type Filter } from '../../lib/filters'
import type { Issue, ProjectData } from '../../api'

/**
 * Per-page filter persisted in sessionStorage under `storageKey` (reloads when the key —
 * i.e. the project — changes). Values that no longer exist in `project` (removed members,
 * deleted versions or lanes) are dropped automatically.
 */
export function useIssueFilter(storageKey: string, project: ProjectData | undefined): [Filter, (f: Filter) => void] {
  const [state, setState] = useState(() => ({ key: storageKey, f: parseFilter(sessionStorage.getItem(storageKey)) }))
  const f = state.key === storageKey ? state.f : parseFilter(sessionStorage.getItem(storageKey))

  const set = (nf: Filter) => {
    sessionStorage.setItem(storageKey, JSON.stringify(nf))
    setState({ key: storageKey, f: nf })
  }

  useEffect(() => {
    if (state.key !== storageKey) setState({ key: storageKey, f: parseFilter(sessionStorage.getItem(storageKey)) })
  }, [state.key, storageKey])

  useEffect(() => {
    if (!project) return
    const clean = sanitizeFilter(f, project.members, project.versions, project.lanes, project.labels, project.issue_types)
    if (clean !== f) set(clean)
  }, [project, f])

  return [f, set]
}

/**
 * Resets a page's epic filter when that epic is gone (e.g. deleted while the filter was saved).
 * `epics`: the epics of the issues the page shows; undefined while they are loading.
 */
export function useDropMissingEpic(filter: Filter, setFilter: (f: Filter) => void, epics: Pick<Issue, 'id'>[] | undefined) {
  useEffect(() => {
    if (!epics) return
    const clean = dropMissingEpic(filter, epics)
    if (clean !== filter) setFilter(clean)
  }, [filter, setFilter, epics])
}

import { useMemo } from 'react'
import { useQuery } from '@tanstack/react-query'
import { get, type Issue, type Lane } from '../../api'
import type { IssueLink, LinkKind } from './api'

/**
 * All links of a project. The query key lives under ['issues', key] so the
 * existing live-update invalidation of issues also refreshes links.
 */
export function useProjectLinks(projectKey: string | undefined) {
  return useQuery({
    queryKey: ['issues', projectKey, 'links'],
    queryFn: () => get<IssueLink[]>(`/projects/${projectKey}/links`),
    enabled: !!projectKey,
  })
}

/**
 * issue id → keys of unfinished issues blocking it. A blocker in a done lane
 * no longer blocks. Blockers not in `issues` (e.g. closed sprint) are treated as done.
 */
export function computeBlocked(links: IssueLink[], issues: Pick<Issue, 'id' | 'lane_id'>[], lanes: Pick<Lane, 'id' | 'is_done'>[]): Map<number, string[]> {
  const done = new Set(lanes.filter((l) => l.is_done).map((l) => l.id))
  const laneOf = new Map(issues.map((i) => [i.id, i.lane_id]))
  const out = new Map<number, string[]>()
  for (const l of links) {
    if (l.type !== 'blocks') continue
    const lane = laneOf.get(l.source_id)
    if (lane === undefined || done.has(lane)) continue
    const list = out.get(l.target_id) ?? []
    list.push(l.source_key)
    out.set(l.target_id, list)
  }
  return out
}

export function useBlockedMap(projectKey: string | undefined, issues: Issue[] | undefined, lanes: Lane[] | undefined): Map<number, string[]> {
  const links = useProjectLinks(projectKey)
  return useMemo(
    () => (links.data && issues && lanes ? computeBlocked(links.data, issues, lanes) : new Map<number, string[]>()),
    [links.data, issues, lanes],
  )
}

export interface LinkEntry {
  id: number
  kind: LinkKind
  otherId: number
  otherKey: string
}

/** Links touching one issue, from that issue's point of view. */
export function linksOf(links: IssueLink[], issueId: number): LinkEntry[] {
  const out: LinkEntry[] = []
  for (const l of links) {
    if (l.source_id === issueId) {
      out.push({ id: l.id, kind: l.type, otherId: l.target_id, otherKey: l.target_key })
    } else if (l.target_id === issueId) {
      const kind: LinkKind = l.type === 'blocks' ? 'blocked_by' : l.type === 'duplicates' ? 'duplicated_by' : 'relates'
      out.push({ id: l.id, kind, otherId: l.source_id, otherKey: l.source_key })
    }
  }
  return out
}

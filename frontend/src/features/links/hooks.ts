import { useMemo } from 'react'
import { useQueries, useQuery } from '@tanstack/react-query'
import { listIssuesWithClosed, qk, type Issue, type Lane, type Project } from '../../api'
import { listLinks, type IssueLink, type LinkedIssue, type LinkKind } from './api'

/**
 * All links of a project. The query key (qk.links) is nested under the project's issue list,
 * so the existing live-update invalidation of issues also refreshes links.
 */
export function useProjectLinks(projectKey: string | undefined) {
  return useQuery({ queryKey: qk.links(projectKey), queryFn: () => listLinks(projectKey!), enabled: !!projectKey })
}

/**
 * issue id → keys of unfinished issues blocking it. A blocker in a done lane
 * no longer blocks. Blockers not in `issues` (e.g. closed sprint) are treated as done; a blocker in
 * another project brings its state along (`foreign`).
 */
export function computeBlocked(links: IssueLink[], issues: Pick<Issue, 'id' | 'lane_id'>[], lanes: Pick<Lane, 'id' | 'is_done'>[]): Map<number, string[]> {
  const done = new Set(lanes.filter((l) => l.is_done).map((l) => l.id))
  const laneOf = new Map(issues.map((i) => [i.id, i.lane_id]))
  const out = new Map<number, string[]>()
  for (const l of links) {
    if (l.type !== 'blocks') continue
    if (l.foreign?.key === l.source_key) {
      if (l.foreign.done) continue
    } else {
      const lane = laneOf.get(l.source_id)
      if (lane === undefined || done.has(lane)) continue
    }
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
  /** set when the other issue is in another project */
  foreign?: LinkedIssue
}

/** The link's foreign end when it is the issue with this key. */
const foreignEnd = (l: IssueLink, key: string) => (l.foreign?.key === key ? l.foreign : undefined)

/** Links touching one issue, from that issue's point of view. */
export function linksOf(links: IssueLink[], issueId: number): LinkEntry[] {
  const out: LinkEntry[] = []
  for (const l of links) {
    if (l.source_id === issueId) {
      out.push({ id: l.id, kind: l.type, otherId: l.target_id, otherKey: l.target_key, foreign: foreignEnd(l, l.target_key) })
    } else if (l.target_id === issueId) {
      const kind: LinkKind = l.type === 'blocks' ? 'blocked_by' : l.type === 'duplicates' ? 'duplicated_by' : 'relates'
      out.push({ id: l.id, kind, otherId: l.source_id, otherKey: l.source_key, foreign: foreignEnd(l, l.source_key) })
    }
  }
  return out
}

/**
 * Issues one may link to: those of the current project first, then those of every other project the
 * user can see (the key prefix tells them apart when filtering). Loaded only while `enabled`.
 */
export function useLinkCandidates(projectKey: string, projects: Project[] | undefined, enabled: boolean) {
  const keys = useMemo(
    () => [projectKey, ...(projects ?? []).map((p) => p.key).filter((k) => k !== projectKey)],
    [projectKey, projects],
  )
  return useQueries({
    queries: keys.map((k) => ({ queryKey: qk.issuesWithClosed(k), queryFn: () => listIssuesWithClosed(k), enabled })),
    combine: (results) => ({
      issues: results.flatMap((r, n) => (r.data ?? []).map((i) => ({ issue: i, project: keys[n]! }))),
      loading: results.some((r) => r.isLoading),
    }),
  })
}

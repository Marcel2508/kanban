import { useMemo } from 'react'
import type { DropResult } from '@hello-pangea/dnd'
import { useQueries, useQuery, useQueryClient } from '@tanstack/react-query'
import { listIssuesWithClosed, qk, type Issue, type Lane, type Project } from '../../api'
import { useRun } from '../../hooks/useRun'
import { listLinks, updateLink, type IssueLink, type LinkedIssue, type LinkKind, type LinkType } from './api'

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

/**
 * The link as stored once it is changed to `kind` seen from issue `issueId`, one of its ends (what the
 * server makes of it: "blocked by" and "has duplicate" point to the issue, the others away from it; a
 * link that already relates stays as it is).
 */
export function retyped(l: IssueLink, issueId: number, kind: LinkKind): IssueLink {
  const type: LinkType = kind === 'blocked_by' ? 'blocks' : kind === 'duplicated_by' ? 'duplicates' : kind
  if (kind === 'relates' && l.type === 'relates') return l
  const mine = l.source_id === issueId ? { id: l.source_id, key: l.source_key } : { id: l.target_id, key: l.target_key }
  const other = l.source_id === issueId ? { id: l.target_id, key: l.target_key } : { id: l.source_id, key: l.source_key }
  const [src, dst] = kind === 'blocked_by' || kind === 'duplicated_by' ? [other, mine] : [mine, other]
  return { ...l, type, source_id: src.id, source_key: src.key, target_id: dst.id, target_key: dst.key }
}

/** A link row let go with the pointer over another group (`over`): the link and its new type, else null. */
export function linkDrop(entries: LinkEntry[], r: Pick<DropResult, 'reason' | 'draggableId'>, over: LinkKind | null): { entry: LinkEntry; to: LinkKind } | null {
  const entry = entries.find((e) => String(e.id) === r.draggableId)
  if (r.reason !== 'DROP' || !over || !entry || over === entry.kind) return null
  return { entry, to: over }
}

/** Half the gap between two link groups: the pointer in it still counts for the nearer group. */
const GROUP_SLACK = 5

/** The link group (element with data-link-kind inside `list`) under the point (x, y), else null. */
export function groupAt(list: HTMLElement | null, x: number, y: number): LinkKind | null {
  for (const el of list?.querySelectorAll<HTMLElement>('[data-link-kind]') ?? []) {
    const b = el.getBoundingClientRect()
    if (x >= b.left && x <= b.right && y >= b.top - GROUP_SLACK && y <= b.bottom + GROUP_SLACK) return el.dataset.linkKind as LinkKind
  }
  return null
}

/**
 * Changing a link's type from one issue's side: the project's links show it at once (retyped), and go
 * back if the server refuses. Resolves to whether it was saved.
 */
export function useRetypeLink(projectKey: string, issue: { id: number; key: string }) {
  const qc = useQueryClient()
  const run = useRun()
  return async (linkId: number, to: LinkKind): Promise<boolean> => {
    const key = qk.links(projectKey)
    await qc.cancelQueries({ queryKey: key }) // a refetch landing later would undo the move on screen
    const original = qc.getQueryData<IssueLink[]>(key)?.find((l) => l.id === linkId)
    qc.setQueryData<IssueLink[]>(key, (ls) => ls?.map((l) => (l.id === linkId ? retyped(l, issue.id, to) : l)))
    if ((await run(() => updateLink(linkId, issue.key, to))).ok) return true
    // Only this link goes back (other links may have changed meanwhile); the refetch replaces the one
    // that was cancelled above.
    if (original) qc.setQueryData<IssueLink[]>(key, (ls) => ls?.map((l) => (l.id === linkId ? original : l)))
    qc.invalidateQueries({ queryKey: key })
    return false
  }
}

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

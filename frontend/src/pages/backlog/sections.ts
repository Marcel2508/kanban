import type { Issue, Sprint } from '../../api'
import { byRank } from '../../lib/ranking'

/** Droppable id of the backlog section; sprint sections use `sprint-<id>`. */
export const BACKLOG = 'backlog'
export const sprintSectionId = (id: number) => `sprint-${id}`
/** Sprint id of a section id; null for the backlog. */
export const sectionSprintId = (sectionId: string): number | null => (sectionId === BACKLOG ? null : Number(sectionId.replace('sprint-', '')))

/**
 * Backlog sections → ranked issues. With sprints: one section per open sprint plus the backlog
 * (issues without an open sprint). Without sprints: only the backlog. Done issues are left out of
 * the backlog unless `includeDone` (status filter "all", "done" or a done lane); then they follow
 * the open ones, most recently changed first. `issues` should contain top-level issues only.
 */
export function buildSections(issues: Issue[], openSprints: Sprint[], doneLanes: Set<number>, useSprints: boolean, includeDone = false): Map<string, Issue[]> {
  const m = new Map<string, Issue[]>()
  const backlog = (list: Issue[]) => {
    const open = list.filter((i) => !doneLanes.has(i.lane_id)).sort(byRank)
    if (!includeDone) return open
    const done = list.filter((i) => doneLanes.has(i.lane_id)).sort((a, b) => b.updated_at.localeCompare(a.updated_at) || b.id - a.id)
    return [...open, ...done]
  }
  if (useSprints) {
    for (const s of openSprints) m.set(sprintSectionId(s.id), issues.filter((i) => i.sprint_id === s.id).sort(byRank))
    const inOpenSprint = (i: Issue) => i.sprint_id !== null && openSprints.some((s) => s.id === i.sprint_id)
    m.set(BACKLOG, backlog(issues.filter((i) => !inOpenSprint(i))))
  } else {
    m.set(BACKLOG, backlog(issues))
  }
  return m
}

/**
 * The list a row's "move to top/bottom" works in: a subtask among its parent's subtasks, an issue among its
 * section's. In the backlog section with done issues shown (`doneByDate`) those follow the open ones by date:
 * open issues move among the open ones, done ones don't move (undefined).
 */
export function moveSiblings(row: Row, rows: Row[], issues: Issue[], doneLanes: Set<number>, doneByDate: boolean): Issue[] | undefined {
  if (row.sub) return rows.filter((r) => r.sub && r.issue.parent_id === row.issue.parent_id).map((r) => r.issue)
  if (!doneByDate) return issues
  return doneLanes.has(row.issue.lane_id) ? undefined : issues.filter((i) => !doneLanes.has(i.lane_id))
}

/** A backlog row: a top-level issue, or (indented) one of its subtasks. */
export interface Row {
  issue: Issue
  sub: boolean
}

/** Subtasks per parent id, ranked. */
export function subtasksByParent(issues: Issue[]): Map<number, Issue[]> {
  const m = new Map<number, Issue[]>()
  for (const i of issues) {
    if (i.parent_id === null) continue
    const list = m.get(i.parent_id) ?? []
    list.push(i)
    m.set(i.parent_id, list)
  }
  for (const list of m.values()) list.sort(byRank)
  return m
}

/**
 * Rows of a section: each issue, followed by its subtasks when it is expanded (and not hidden, e.g.
 * while dragged). Subtasks in `hits` (filter matches) are shown even under a collapsed parent.
 */
export function flatRows(issues: Issue[], subs: Map<number, Issue[]>, expanded: Set<number>, hidden: number | null = null, hits?: Set<number>): Row[] {
  const out: Row[] = []
  for (const issue of issues) {
    out.push({ issue, sub: false })
    if (issue.id === hidden) continue
    const open = expanded.has(issue.id)
    for (const s of subs.get(issue.id) ?? []) if (open || hits?.has(s.id)) out.push({ issue: s, sub: true })
  }
  return out
}

/**
 * What a drop means. `rows` are the destination section's rows without the dragged issue,
 * `index` the drop position in them.
 * - top: a top-level issue moves between top-level neighbours (a drop inside a subtask block lands after its parent).
 * - reorder: a subtask moves within its own parent's block (directly below the parent or next to a sibling).
 * - detach: a subtask is dropped anywhere else and becomes a top-level issue there.
 */
export interface Drop {
  kind: 'top' | 'reorder' | 'detach'
  prev: Issue | null
  next: Issue | null
}

export function resolveDrop(rows: Row[], index: number, dragged: Issue, sameSection: boolean): Drop {
  const parent = dragged.parent_id
  if (parent !== null && sameSection) {
    const before = rows[index - 1]
    const sibling = (r?: Row) => !!r && r.sub && r.issue.parent_id === parent
    if (before && (before.issue.id === parent || sibling(before))) {
      const after = rows[index]
      return { kind: 'reorder', prev: sibling(before) ? before.issue : null, next: sibling(after) ? after.issue : null }
    }
  }
  let prev: Issue | null = null
  for (let i = index - 1; i >= 0; i--) {
    if (!rows[i].sub) { prev = rows[i].issue; break }
  }
  let next: Issue | null = null
  for (let i = index; i < rows.length; i++) {
    if (!rows[i].sub) { next = rows[i].issue; break }
  }
  return { kind: parent === null ? 'top' : 'detach', prev, next }
}

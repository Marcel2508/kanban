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

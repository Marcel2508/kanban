import type { Issue, Sprint } from '../../api'
import { byRank } from '../../lib/ranking'

/** Droppable id of the backlog section; sprint sections use `sprint-<id>`. */
export const BACKLOG = 'backlog'
export const sprintSectionId = (id: number) => `sprint-${id}`
/** Sprint id of a section id; null for the backlog. */
export const sectionSprintId = (sectionId: string): number | null => (sectionId === BACKLOG ? null : Number(sectionId.replace('sprint-', '')))

/**
 * Backlog sections → ranked issues. With sprints: one section per open sprint plus the backlog
 * (issues without an open sprint that are not done). Without sprints: only the backlog.
 * `issues` should contain top-level issues only.
 */
export function buildSections(issues: Issue[], openSprints: Sprint[], doneLanes: Set<number>, useSprints: boolean): Map<string, Issue[]> {
  const m = new Map<string, Issue[]>()
  if (useSprints) {
    for (const s of openSprints) m.set(sprintSectionId(s.id), issues.filter((i) => i.sprint_id === s.id).sort(byRank))
    const inOpenSprint = (i: Issue) => i.sprint_id !== null && openSprints.some((s) => s.id === i.sprint_id)
    m.set(BACKLOG, issues.filter((i) => !inOpenSprint(i) && !doneLanes.has(i.lane_id)).sort(byRank))
  } else {
    m.set(BACKLOG, issues.filter((i) => !doneLanes.has(i.lane_id)).sort(byRank))
  }
  return m
}

import { useMemo } from 'react'
import type { Issue, Lane } from '../../api'
import { byRank } from '../../lib/ranking'

/** Without sprints, done lanes only show issues updated in the last N days (unless expanded). */
export const DONE_DAYS = 14

export interface Column {
  /** issues to render (filtered, ranked, older done ones possibly hidden) */
  shown: Issue[]
  /** how many done issues are hidden as "older" */
  hidden: number
  /** all issues of the lane in board scope (for the WIP counter) */
  total: number
}

/** Groups issues into lanes for the board. */
export function buildColumns(lanes: Lane[], visible: Issue[], scoped: Issue[], hideOldDone: boolean, expanded: Set<number>, now = Date.now()): Map<number, Column> {
  const cutoff = now - DONE_DAYS * 86_400_000
  const map = new Map<number, Column>()
  for (const lane of lanes) {
    const inLane = visible.filter((i) => i.lane_id === lane.id).sort(byRank)
    const total = scoped.filter((i) => i.lane_id === lane.id).length
    if (lane.is_done && hideOldDone && !expanded.has(lane.id)) {
      const recent = inLane.filter((i) => new Date(i.updated_at).getTime() >= cutoff)
      map.set(lane.id, { shown: recent, hidden: inLane.length - recent.length, total })
    } else {
      map.set(lane.id, { shown: inLane, hidden: 0, total })
    }
  }
  return map
}

export function useBoardColumns(lanes: Lane[] | undefined, visible: Issue[], scoped: Issue[], hideOldDone: boolean, expanded: Set<number>) {
  return useMemo(() => buildColumns(lanes ?? [], visible, scoped, hideOldDone, expanded), [lanes, visible, scoped, hideOldDone, expanded])
}

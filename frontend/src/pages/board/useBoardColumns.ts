import { useMemo } from 'react'
import type { Issue, Lane } from '../../api'
import { byRank } from '../../lib/ranking'

/**
 * Without sprints, done lanes only show issues updated in the last N days (unless expanded).
 * N is a per-user setting (profile, users.done_days); this is the default for older data.
 */
export const DEFAULT_DONE_DAYS = 14

export interface Column {
  /** issues to render (filtered, ranked, older done ones possibly hidden) */
  shown: Issue[]
  /** how many done issues are hidden as "older" */
  hidden: number
  /** all issues of the lane in board scope (for the WIP counter) */
  total: number
}

/** Groups issues into lanes for the board. `doneDays` > 0 hides done issues older than that many days. */
export function buildColumns(lanes: Lane[], visible: Issue[], scoped: Issue[], doneDays: number, expanded: Set<number>, now = Date.now()): Map<number, Column> {
  const cutoff = now - doneDays * 86_400_000
  const map = new Map<number, Column>()
  for (const lane of lanes) {
    const inLane = visible.filter((i) => i.lane_id === lane.id).sort(byRank)
    const total = scoped.filter((i) => i.lane_id === lane.id).length
    if (lane.is_done && doneDays > 0 && !expanded.has(lane.id)) {
      const recent = inLane.filter((i) => new Date(i.updated_at).getTime() >= cutoff)
      map.set(lane.id, { shown: recent, hidden: inLane.length - recent.length, total })
    } else {
      map.set(lane.id, { shown: inLane, hidden: 0, total })
    }
  }
  return map
}

export function useBoardColumns(lanes: Lane[] | undefined, visible: Issue[], scoped: Issue[], doneDays: number, expanded: Set<number>) {
  return useMemo(() => buildColumns(lanes ?? [], visible, scoped, doneDays, expanded), [lanes, visible, scoped, doneDays, expanded])
}

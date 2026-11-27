// Lane (status column) helpers.

import type { Lane } from '../api'

export type LaneTone = 'todo' | 'active' | 'done'

type LaneLike = Pick<Lane, 'id' | 'is_done' | 'position'>

/** First lane = to do, done lanes = done, everything in between = in progress. */
export function laneTone(lane: LaneLike, lanes: LaneLike[]): LaneTone {
  if (lane.is_done) return 'done'
  const first = [...lanes].sort((a, b) => a.position - b.position || a.id - b.id)[0]
  return first && first.id === lane.id ? 'todo' : 'active'
}

/** Ids of all "done" lanes. */
export function doneLaneIds(lanes: Pick<Lane, 'id' | 'is_done'>[]): Set<number> {
  return new Set(lanes.filter((l) => l.is_done).map((l) => l.id))
}

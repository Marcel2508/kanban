// Issue ordering helpers. The server stores a float `rank` per issue; drag & drop sends the new
// neighbours and the server computes the new rank. localRank mirrors that so the UI can reorder
// optimistically before the response arrives.

import type { Issue } from '../api'

/** Sort comparator: by rank, ties broken by id (stable across clients). */
export function byRank(a: Issue, b: Issue) {
  return a.rank - b.rank || a.id - b.id
}

/** Neighbours for a drop at `index` into `list` (which must not contain the dragged issue). */
export function neighbours(list: Issue[], index: number): { prev: Issue | null; next: Issue | null } {
  return { prev: list[index - 1] ?? null, next: list[index] ?? null }
}

/** Rank between neighbours, mirroring the server so the UI can reorder instantly. */
export function localRank(all: Issue[], issue: Issue, prev?: Issue | null, next?: Issue | null): number {
  const sorted = all.filter((i) => i.id !== issue.id).sort((a, b) => a.rank - b.rank)
  if (prev && next) return (prev.rank + next.rank) / 2
  if (prev) {
    const after = sorted.find((i) => i.rank > prev.rank)
    return after ? (prev.rank + after.rank) / 2 : prev.rank + 1024
  }
  if (next) {
    const before = [...sorted].reverse().find((i) => i.rank < next.rank)
    return before ? (before.rank + next.rank) / 2 : next.rank - 1024
  }
  return issue.rank
}

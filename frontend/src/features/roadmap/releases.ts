// The "Releases" layout of the PDF: a time axis with the releases as events, each with a card listing
// the epics that come with it, cards alternating above and below the axis. Pure functions.

import type { Label, Version } from '../../api'
import { releases, type EpicRow } from './model'
import { midFraction, type Range } from './scale'

export type ReleaseState = 'released' | 'next' | 'planned'

export interface ReleaseGroup {
  version: Version & { release_date: string }
  state: ReleaseState
  /** position of the release day in the range (0…1) */
  at: number
  rows: EpicRow[]
}

/** The releases with their epics, and the epics without a release date (no version, or a version without a date). */
export interface ReleasePlan {
  groups: ReleaseGroup[]
  undated: EpicRow[]
}

const byTitle = (a: EpicRow, b: EpicRow) => a.epic.title.localeCompare(b.epic.title, undefined, { numeric: true })

/**
 * Groups the epics shown by their version: one group per release shown (versions, the release flags
 * of the view) that lies in the range and has epics, in date order. Epics without a release date go
 * to `undated`; epics of a release that is not shown (flag hidden, outside the period) are left out.
 * The next release is the first one not released yet among all releases shown (also outside the
 * range): a card is only marked as such when it really is the next one.
 */
export function releasePlan(rows: EpicRow[], versions: Version[], range: Range): ReleasePlan {
  const groups: ReleaseGroup[] = []
  for (const v of releases(versions)) {
    const at = midFraction(v.release_date, range)
    const mine = rows.filter((r) => r.epic.version_id === v.id).sort(byTitle)
    if (at < 0 || at > 1 || mine.length === 0) continue
    groups.push({ version: v, state: v.released ? 'released' : 'planned', at, rows: mine })
  }
  const next = releases(versions).find((v) => !v.released)
  for (const g of groups) if (g.version.id === next?.id) g.state = 'next'
  const undated = rows.filter((r) => !r.version?.release_date).sort(byTitle)
  return { groups, undated }
}

/** The label that colours an epic's dot: its first label that still exists, else null (the epic type's colour). */
export function dotColor(row: EpicRow, labels: Label[]): Label | null {
  for (const id of row.epic.label_ids ?? []) {
    const l = labels.find((x) => x.id === id)
    if (l) return l
  }
  return null
}

/**
 * Left edges (fractions of the width) for cards of width w around the wanted centres (sorted), at
 * least gap apart: pushed apart from left to right, then back inside the right edge.
 */
export function spreadCards(centres: number[], w: number, gap: number): number[] {
  const out: number[] = []
  centres.forEach((c, i) => {
    let l = Math.max(c - w / 2, 0)
    if (i > 0) l = Math.max(l, out[i - 1]! + w + gap)
    out.push(l)
  })
  for (let i = out.length - 1; i >= 0; i--) {
    const limit = i === out.length - 1 ? 1 - w : out[i + 1]! - w - gap
    if (out[i]! > limit) out[i] = limit
  }
  return out.map((l) => Math.max(0, l))
}

/** Width of a card (fraction) when n cards share one side of the axis (never below 5 %, however many). */
export const cardWidth = (n: number, gap: number) => Math.max(0.05, Math.min(0.24, (1 - gap * Math.max(0, n - 1)) / Math.max(1, n)))

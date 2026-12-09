// Roadmap data: the project's epics as rows (dates, status, progress, version; the filters are in view.ts),
// the "no target date" tray and the month groups of the mobile list. Pure functions.

import type { Issue, IssueType, Lane, Version } from '../../api'
import { effectiveStart, effectiveTarget, epicProgress, epicsOf, type EpicProgress } from '../../lib/epics'
import { laneTone, type LaneTone } from '../../lib/lanes'
import { todayIso, type EpicDates } from './scale'

export interface EpicRow {
  epic: Issue
  /**
   * End on the timeline: own target date, else the release date of the version, else (noTarget,
   * the epic has only a start) today, or the day it was last changed when done. Null: tray.
   */
  target: string | null
  /** start date; only meaningful with a target (otherwise the epic is a milestone) */
  start: string | null
  /** started but no target date planned: drawn from the start up to today, with an open end */
  noTarget: boolean
  /** the target comes from the version's release date */
  targetFromVersion: boolean
  version: Version | undefined
  lane: Lane | undefined
  tone: LaneTone
  done: boolean
  progress: EpicProgress
}

/** An epic row that has a target and is drawn on the timeline. */
export type ScheduledRow = EpicRow & { target: string }

export const isScheduled = (r: EpicRow): r is ScheduledRow => r.target !== null

export const datesOf = (r: ScheduledRow): EpicDates => ({
  start: r.start && r.start <= r.target ? r.start : null,
  target: r.target,
  open: r.noTarget && !r.done,
})

/** Rows for all epics of the project (today: the local date, for epics without target). */
export function epicRows(issues: Issue[], types: IssueType[], lanes: Lane[], versions: Version[], today = todayIso()): EpicRow[] {
  return epicsOf(issues, types).map((epic) => {
    const planned = effectiveTarget(epic, versions)
    const start = effectiveStart(epic, versions)
    const lane = lanes.find((l) => l.id === epic.lane_id)
    const tone = lane ? laneTone(lane, lanes) : 'todo'
    // started without a target (e.g. a customer ticket): until today, or until it was last changed when done
    let target = planned
    if (!planned && start) {
      const end = tone === 'done' ? todayIso(new Date(epic.updated_at)) : today
      target = end > start ? end : start
    }
    return {
      epic,
      target,
      start,
      noTarget: !planned && !!target,
      targetFromVersion: !epic.target_date && !!planned,
      version: versions.find((v) => v.id === epic.version_id),
      lane,
      tone,
      done: tone === 'done',
      progress: epicProgress(epic),
    }
  })
}

/** Scheduled rows by start (or target), then target, then title. */
export function sortScheduled(rows: EpicRow[]): ScheduledRow[] {
  return rows.filter(isScheduled).sort((a, b) => {
    const as = datesOf(a).start ?? a.target
    const bs = datesOf(b).start ?? b.target
    return as.localeCompare(bs) || a.target.localeCompare(b.target) || a.epic.title.localeCompare(b.epic.title)
  })
}

/** Epics without any date (the tray), by title. */
export const unscheduled = (rows: EpicRow[]) => rows.filter((r) => r.target === null)

/** Versions shown as release flags: those with a release date, by date. */
export function releases(versions: Version[]): (Version & { release_date: string })[] {
  return versions
    .filter((v): v is Version & { release_date: string } => !!v.release_date)
    .sort((a, b) => a.release_date.localeCompare(b.release_date) || a.name.localeCompare(b.name))
}

export interface MonthGroup {
  /** YYYY-MM of the targets, or null for the running epics (open) and those without dates */
  month: string | null
  /** started epics without target date, oldest start first */
  open?: boolean
  rows: EpicRow[]
}

/**
 * Mobile list: the running epics without target date first, then the epics grouped by the month of
 * their target, in date order; those without dates last.
 */
export function monthGroups(rows: EpicRow[]): MonthGroup[] {
  const groups = new Map<string, EpicRow[]>()
  const running = rows.filter((r) => r.noTarget && !r.done).sort((a, b) => (a.start ?? '').localeCompare(b.start ?? '') || a.epic.title.localeCompare(b.epic.title))
  const sorted = [...rows.filter((r) => isScheduled(r) && !running.includes(r)) as ScheduledRow[]]
    .sort((a, b) => a.target.localeCompare(b.target) || a.epic.title.localeCompare(b.epic.title))
  for (const r of sorted) {
    const m = r.target.slice(0, 7)
    const g = groups.get(m)
    if (g) g.push(r)
    else groups.set(m, [r])
  }
  const out: MonthGroup[] = [...groups].map(([month, rows]) => ({ month, rows }))
  if (running.length) out.unshift({ month: null, open: true, rows: running })
  const rest = unscheduled(rows)
  if (rest.length) out.push({ month: null, rows: rest })
  return out
}

/** Progress in whole percent. */
export const percent = (p: EpicProgress) => Math.round(p.ratio * 100)

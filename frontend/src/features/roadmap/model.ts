// Roadmap data: the project's epics as rows (dates, status, progress, version), filters,
// the "no target date" tray and the month groups of the mobile list. Pure functions.

import type { Issue, IssueType, Lane, Version } from '../../api'
import { effectiveTarget, epicProgress, epicsOf, type EpicProgress } from '../../lib/epics'
import { laneTone, type LaneTone } from '../../lib/lanes'
import type { EpicDates } from './scale'

export interface EpicRow {
  epic: Issue
  /** effective target: own target date, else the release date of the version (null: tray) */
  target: string | null
  /** start date; only meaningful with a target (otherwise the epic is a milestone) */
  start: string | null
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

export const datesOf = (r: ScheduledRow): EpicDates => ({ start: r.start && r.start <= r.target ? r.start : null, target: r.target })

/** Rows for all epics of the project. */
export function epicRows(issues: Issue[], types: IssueType[], lanes: Lane[], versions: Version[]): EpicRow[] {
  return epicsOf(issues, types).map((epic) => {
    const target = effectiveTarget(epic, versions)
    const lane = lanes.find((l) => l.id === epic.lane_id)
    const tone = lane ? laneTone(lane, lanes) : 'todo'
    return {
      epic,
      target,
      start: epic.start_date,
      targetFromVersion: !epic.target_date && !!target,
      version: versions.find((v) => v.id === epic.version_id),
      lane,
      tone,
      done: tone === 'done',
      progress: epicProgress(epic),
    }
  })
}

export type StatusFilter = 'all' | 'open'
/** 'all', 'none' (no version) or a version id */
export type VersionFilter = string

export interface RoadmapFilter {
  status: StatusFilter
  version: VersionFilter
}

// Open epics only by default: finished ones would make a long roadmap ever longer.
export const defaultFilter: RoadmapFilter = { status: 'open', version: 'all' }

export function applyRoadmapFilter(rows: EpicRow[], f: RoadmapFilter): EpicRow[] {
  return rows.filter((r) => {
    if (f.status === 'open' && r.done) return false
    if (f.version === 'none') return r.epic.version_id === null
    if (f.version !== 'all') return String(r.epic.version_id) === f.version
    return true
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

/** Epics without a target date (the tray), by title. */
export const unscheduled = (rows: EpicRow[]) => rows.filter((r) => r.target === null)

/** Versions shown as release flags: those with a release date, by date. */
export function releases(versions: Version[]): (Version & { release_date: string })[] {
  return versions
    .filter((v): v is Version & { release_date: string } => !!v.release_date)
    .sort((a, b) => a.release_date.localeCompare(b.release_date) || a.name.localeCompare(b.name))
}

export interface MonthGroup {
  /** YYYY-MM of the targets, or null for the epics without target */
  month: string | null
  rows: EpicRow[]
}

/** Mobile list: epics grouped by the month of their target, in date order; those without target last. */
export function monthGroups(rows: EpicRow[]): MonthGroup[] {
  const groups = new Map<string, EpicRow[]>()
  const sorted = [...rows.filter(isScheduled)].sort((a, b) => a.target.localeCompare(b.target) || a.epic.title.localeCompare(b.epic.title))
  for (const r of sorted) {
    const m = r.target.slice(0, 7)
    const g = groups.get(m)
    if (g) g.push(r)
    else groups.set(m, [r])
  }
  const out: MonthGroup[] = [...groups].map(([month, rows]) => ({ month, rows }))
  const rest = unscheduled(rows)
  if (rest.length) out.push({ month: null, rows: rest })
  return out
}

/** Progress in whole percent. */
export const percent = (p: EpicProgress) => Math.round(p.ratio * 100)

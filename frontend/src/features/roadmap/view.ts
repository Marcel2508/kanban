// What the roadmap shows, kept in the URL so a link reopens the same view (and the same PDF) with
// today's data: filters (status, version, labels), the period, hidden epics and release flags,
// whether progress is shown, and the options of the print view (title, today line, details, layout). Only values that differ from the default are written, other
// parameters of the URL (e.g. the issue panel's `issue`) are kept. Pure functions.

import type { Label, Version } from '../../api'
import { ISSUE_KEY } from '../../lib/issueKeys'
import { datesOf, isScheduled, releases, type EpicRow } from './model'
import { addMonths, defaultRange, monthRange, monthsBetween, startOfMonth, type Range } from './scale'

/** Automatic (fits the epics), fixed months (YYYY-MM, inclusive) or "this month and the next n − 1". */
export type Period = { kind: 'auto' } | { kind: 'fixed'; from: string; to: string } | { kind: 'next'; months: number }

export interface PrintOptions {
  /** null: the default title ("<project> – Roadmap") */
  title: string | null
  today: boolean
  /** internal version: epic list with keys and status */
  details: boolean
  /** 'timeline': the epics as bars; 'releases': a time axis with the releases and their epics */
  layout: PrintLayout
}

export type PrintLayout = 'timeline' | 'releases'

export interface RoadmapView {
  /** 'open' (default) or 'all' */
  status: 'open' | 'all'
  /** 'all', 'none' (no version) or a version id */
  version: string
  /** epics with at least one of these labels (empty: no condition) */
  withLabels: number[]
  /** epics with none of these labels */
  withoutLabels: number[]
  period: Period
  /** keys of epics hidden by hand */
  hidden: string[]
  /** release flags shown or hidden against the default (see releaseFlags) */
  showReleases: number[]
  hideReleases: number[]
  /** progress of the epics (bar fill, "x of y", %) on the timeline, the phone list and the PDF */
  progress: boolean
  print: PrintOptions
}

export const defaultView: RoadmapView = {
  status: 'open',
  version: 'all',
  withLabels: [],
  withoutLabels: [],
  period: { kind: 'auto' },
  hidden: [],
  showReleases: [],
  hideReleases: [],
  progress: true,
  print: { title: null, today: true, details: false, layout: 'timeline' },
}

/** Choices for "from now on" (months). */
export const NEXT_MONTHS = [3, 6, 12]
const MAX_NEXT = 36
/** Longest fixed period (months): a hand-made link can't build a timeline of centuries. */
const MAX_FIXED = 120
/** Longest PDF title. */
export const MAX_TITLE = 200

const MONTH = /^(19|20)\d{2}-(0[1-9]|1[0-2])$/

const ids = (v: string | null) => [...new Set((v ?? '').split(',').map(Number).filter((n) => Number.isInteger(n) && n > 0))]
const keys = (v: string | null) => [...new Set((v ?? '').split(',').map((k) => k.trim().toUpperCase()).filter((k) => ISSUE_KEY.test(k)))]

function parsePeriod(p: URLSearchParams): Period {
  const next = Number(p.get('next'))
  if (Number.isInteger(next) && next >= 1 && next <= MAX_NEXT) return { kind: 'next', months: next }
  let from = p.get('from') ?? ''
  let to = p.get('to') ?? ''
  if (!MONTH.test(from) || !MONTH.test(to)) return { kind: 'auto' }
  if (from > to) [from, to] = [to, from]
  return monthsBetween(from, to) <= MAX_FIXED ? { kind: 'fixed', from, to } : { kind: 'auto' }
}

/** The view described by a URL's search parameters (unknown or broken values: the default). */
export function parseView(p: URLSearchParams): RoadmapView {
  const version = p.get('version') ?? ''
  const title = (p.get('title') ?? '').trim().slice(0, MAX_TITLE)
  return {
    status: p.get('status') === 'all' ? 'all' : 'open',
    version: version === 'none' || /^[1-9]\d*$/.test(version) ? version : 'all',
    withLabels: ids(p.get('with')),
    withoutLabels: ids(p.get('without')),
    period: parsePeriod(p),
    hidden: keys(p.get('hide')),
    showReleases: ids(p.get('showrel')),
    hideReleases: ids(p.get('hiderel')),
    progress: p.get('progress') !== '0',
    print: {
      title: title || null,
      today: p.get('today') !== '0',
      details: p.get('details') === '1',
      layout: p.get('layout') === 'releases' ? 'releases' : 'timeline',
    },
  }
}

const VIEW_PARAMS = ['status', 'version', 'with', 'without', 'next', 'from', 'to', 'hide', 'showrel', 'hiderel', 'title', 'progress', 'today', 'details', 'layout']

/** p with the view's parameters replaced (defaults left out); other parameters stay. */
export function writeView(p: URLSearchParams, v: RoadmapView): URLSearchParams {
  const out = new URLSearchParams(p)
  for (const k of VIEW_PARAMS) out.delete(k)
  const set = (k: string, val: string | false | null | undefined) => { if (val) out.set(k, val) }
  set('status', v.status === 'all' && 'all')
  set('version', v.version !== 'all' && v.version)
  set('with', v.withLabels.join(','))
  set('without', v.withoutLabels.join(','))
  if (v.period.kind === 'next') set('next', String(v.period.months))
  if (v.period.kind === 'fixed') {
    set('from', v.period.from)
    set('to', v.period.to)
  }
  set('hide', v.hidden.join(','))
  set('showrel', v.showReleases.join(','))
  set('hiderel', v.hideReleases.join(','))
  set('title', v.print.title)
  set('progress', !v.progress && '0')
  set('today', !v.print.today && '0')
  set('details', v.print.details && '1')
  set('layout', v.print.layout === 'releases' && 'releases')
  return out
}

/** Whether a filter differs from the default view (then "Reset" is offered; progress and the PDF options stay). */
export const isChanged = (v: RoadmapView) =>
  v.status !== defaultView.status || v.version !== defaultView.version || v.withLabels.length > 0 || v.withoutLabels.length > 0 ||
  v.hidden.length > 0 || v.showReleases.length > 0 || v.hideReleases.length > 0 || v.period.kind !== 'auto'

/**
 * The view as far as it fits the project: labels and versions that no longer exist (a link made
 * before they were deleted) are dropped, so nothing filters that the filter bar doesn't show.
 */
export function effectiveView(v: RoadmapView, labels: Label[], versions: Version[]): RoadmapView {
  const known = (list: number[]) => list.filter((id) => labels.some((l) => l.id === id))
  const version = v.version === 'all' || v.version === 'none' || versions.some((x) => String(x.id) === v.version) ? v.version : 'all'
  return { ...v, version, withLabels: known(v.withLabels), withoutLabels: known(v.withoutLabels) }
}

/** The epics the filters let through, the hidden ones aside (status, version, labels; the epic's own labels). */
export function filterRows(rows: EpicRow[], v: RoadmapView): EpicRow[] {
  return rows.filter((r) => {
    if (v.status === 'open' && r.done) return false
    if (v.version === 'none' ? r.epic.version_id !== null : v.version !== 'all' && String(r.epic.version_id) !== v.version) return false
    const labels = r.epic.label_ids ?? []
    if (v.withLabels.length > 0 && !v.withLabels.some((id) => labels.includes(id))) return false
    if (v.withoutLabels.some((id) => labels.includes(id))) return false
    return true
  })
}

/** Splits the filtered epics into those shown and those hidden by hand. */
export function splitHidden(rows: EpicRow[], v: RoadmapView): { shown: EpicRow[]; hidden: EpicRow[] } {
  const hide = new Set(v.hidden)
  return { shown: rows.filter((r) => !hide.has(r.epic.key)), hidden: rows.filter((r) => hide.has(r.epic.key)) }
}

/** The fixed range of a period (whole months), or null for "automatic". */
export function periodRange(p: Period, today: string): Range | null {
  if (p.kind === 'fixed') return monthRange(p.from, p.to)
  if (p.kind === 'next') return { from: startOfMonth(today), to: addMonths(startOfMonth(today), p.months) }
  return null
}

/** The range of the PDF: the period, or (automatic) the months around the epics shown. */
export function printRange(p: Period, rows: EpicRow[], today: string): Range {
  return periodRange(p, today) ?? defaultRange(rows.filter(isScheduled).map(datesOf), today)
}

/**
 * The range of the PDF's releases layout: the period, or (automatic) the months around today and
 * the release dates of the epics' versions. versions: the release flags shown.
 */
export function releaseRange(p: Period, rows: EpicRow[], versions: Version[], today: string): Range {
  const used = new Set(rows.map((r) => r.epic.version_id))
  const dates = releases(versions).filter((v) => used.has(v.id)).map((v) => ({ start: null, target: v.release_date }))
  return periodRange(p, today) ?? defaultRange(dates, today)
}

/** A version with a release date: whether the default rule shows its flag, and whether it is shown. */
export interface ReleaseChoice {
  version: Version & { release_date: string }
  /** shown by the default rule */
  byDefault: boolean
  shown: boolean
}

/**
 * The release flags: all versions with a release date, unless the epics are narrowed down beyond
 * the status (version, labels, epics hidden by hand: hiddenCount of the filtered ones); then only
 * those of the epics shown, so a customer view doesn't show internal releases. Single flags are
 * shown or hidden against that by hand.
 */
export function releaseChoices(versions: Version[], shown: EpicRow[], v: RoadmapView, hiddenCount: number): ReleaseChoice[] {
  const used = new Set(shown.map((r) => r.epic.version_id))
  const narrowed = isNarrowed(v, hiddenCount)
  return releases(versions).map((version) => {
    const byDefault = !narrowed || used.has(version.id)
    const shownNow = v.hideReleases.includes(version.id) ? false : v.showReleases.includes(version.id) ? true : byDefault
    return { version, byDefault, shown: shownNow }
  })
}

/** Whether the epics are narrowed down beyond the status (then only their releases are shown). */
const isNarrowed = (v: RoadmapView, hiddenCount: number) =>
  v.version !== 'all' || v.withLabels.length > 0 || v.withoutLabels.length > 0 || hiddenCount > 0

/**
 * Unreleased versions without a release date (the tray, to be dragged onto the timeline): all of
 * them, or in a narrowed view only those of the epics shown (like the release flags).
 */
export function undatedReleases(versions: Version[], shown: EpicRow[], v: RoadmapView, hiddenCount: number): Version[] {
  const used = new Set(shown.map((r) => r.epic.version_id))
  const narrowed = isNarrowed(v, hiddenCount)
  return versions
    .filter((x) => !x.release_date && !x.released && (!narrowed || used.has(x.id)))
    .sort((a, b) => a.name.localeCompare(b.name, undefined, { numeric: true }))
}

/** The view after a release flag was switched on or off by hand (no override when it matches the default). */
export function toggleRelease(v: RoadmapView, c: ReleaseChoice): RoadmapView {
  const id = c.version.id
  const on = !c.shown
  const showReleases = v.showReleases.filter((x) => x !== id)
  const hideReleases = v.hideReleases.filter((x) => x !== id)
  if (on && !c.byDefault) showReleases.push(id)
  if (!on && c.byDefault) hideReleases.push(id)
  return { ...v, showReleases, hideReleases }
}

/** Toggles an id in a list. */
export const toggleIn = <T,>(list: T[], x: T): T[] => (list.includes(x) ? list.filter((y) => y !== x) : [...list, x])

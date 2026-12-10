// Roadmap scale math (pure, no React): calendar dates ↔ positions, visible range, zoom levels,
// header ticks, bar/milestone placement, drag results and label fitting.
//
// Dates are calendar days as YYYY-MM-DD strings. Internally they become day numbers (days since
// 1970-01-01, computed in UTC so time zones and DST never shift a day). Positions are fractions of
// the visible range (0 = its first day, 1 = the day after its last one); components turn them into
// pixels (screen) or percentages (print).

import type { Lang } from '../../api'

export type Zoom = 'months' | 'quarters' | 'year'
export const ZOOMS: Zoom[] = ['months', 'quarters', 'year']

/** Pixels per day at each zoom level (the timeline is at least as wide as its container). */
export const PX_PER_DAY: Record<Zoom, number> = { months: 4.8, quarters: 1.6, year: 0.6 }

/** Visible range: `from` is the first day shown, `to` the first day after it (exclusive). */
export interface Range {
  from: string
  to: string
}

const MS_DAY = 86_400_000
const pad = (n: number) => String(n).padStart(2, '0')

/** Day number of a YYYY-MM-DD date. */
export function toDay(iso: string): number {
  const [y = 1970, m = 1, d = 1] = iso.split('-').map(Number)
  return Math.round(Date.UTC(y, m - 1, d) / MS_DAY)
}

/** YYYY-MM-DD of a day number. */
export function fromDay(n: number): string {
  const d = new Date(n * MS_DAY)
  return `${d.getUTCFullYear()}-${pad(d.getUTCMonth() + 1)}-${pad(d.getUTCDate())}`
}

export const addDays = (iso: string, n: number) => fromDay(toDay(iso) + n)

/** Adds months; the day is kept where possible (31 Jan + 1 month = 28/29 Feb). */
export function addMonths(iso: string, n: number): string {
  const [y = 1970, m = 1, d = 1] = iso.split('-').map(Number)
  const first = new Date(Date.UTC(y, m - 1 + n, 1))
  const last = new Date(Date.UTC(first.getUTCFullYear(), first.getUTCMonth() + 1, 0)).getUTCDate()
  return `${first.getUTCFullYear()}-${pad(first.getUTCMonth() + 1)}-${pad(Math.min(d, last))}`
}

export const startOfMonth = (iso: string) => iso.slice(0, 7) + '-01'
export function startOfQuarter(iso: string): string {
  const m = Number(iso.slice(5, 7))
  return `${iso.slice(0, 4)}-${pad(m - ((m - 1) % 3))}-01`
}
export const startOfYear = (iso: string) => iso.slice(0, 4) + '-01-01'

/** Today in the user's local time zone. */
export function todayIso(now = new Date()): string {
  return `${now.getFullYear()}-${pad(now.getMonth() + 1)}-${pad(now.getDate())}`
}

export const rangeDays = (r: Range) => Math.max(1, toDay(r.to) - toDay(r.from))

/** Months between two YYYY-MM-DD dates' months (Jan → Mar = 2). */
const monthIndex = (iso: string) => Number(iso.slice(0, 4)) * 12 + Number(iso.slice(5, 7)) - 1

const unitStart: Record<Zoom, (iso: string) => string> = { months: startOfMonth, quarters: startOfQuarter, year: startOfYear }
const unitMonths: Record<Zoom, number> = { months: 1, quarters: 3, year: 12 }

/** Widens a range to whole units of the zoom level (months, quarters or years). */
export function snapRange(r: Range, zoom: Zoom): Range {
  const from = unitStart[zoom](r.from)
  const lastDay = addDays(r.to, -1)
  const to = addMonths(unitStart[zoom](lastDay), unitMonths[zoom])
  return { from, to: toDay(to) > toDay(from) ? to : addMonths(from, unitMonths[zoom]) }
}

/**
 * The range shown by default: from the earlier of (today − 1 month) and the first date of an
 * epic, to one month after the latest target (at least one month after today), in whole months.
 */
export function defaultRange(dates: { start: string | null; target: string }[], today: string): Range {
  let first = addMonths(today, -1)
  let last = today
  for (const d of dates) {
    const s = d.start && d.start < d.target ? d.start : d.target
    if (s < first) first = s
    if (d.target > last) last = d.target
  }
  return { from: startOfMonth(first), to: addMonths(startOfMonth(last), 2) }
}

/** Range from the first day of month `fromMonth` (YYYY-MM) to the end of month `toMonth`. */
export function monthRange(fromMonth: string, toMonth: string): Range {
  const [a, b] = fromMonth <= toMonth ? [fromMonth, toMonth] : [toMonth, fromMonth]
  return { from: `${a}-01`, to: addMonths(`${b}-01`, 1) }
}

/** YYYY-MM of the last month inside a range. */
export const lastMonthOf = (r: Range) => addDays(r.to, -1).slice(0, 7)

/** Position of the start of a day in the range (0…1 inside; may lie outside). */
export function fraction(iso: string, r: Range): number {
  return (toDay(iso) - toDay(r.from)) / rangeDays(r)
}

/** Position of the middle of a day (where milestones, release flags and "today" sit). */
export function midFraction(iso: string, r: Range): number {
  return (toDay(iso) + 0.5 - toDay(r.from)) / rangeDays(r)
}

/** The day at a position (snapped to whole days, clamped to the range). */
export function dateAt(f: number, r: Range): string {
  const days = rangeDays(r)
  const n = Math.min(days - 1, Math.max(0, Math.floor(f * days)))
  return addDays(r.from, n)
}

/** A horizontal pointer movement in pixels as whole days. */
export function dayDelta(dxPx: number, widthPx: number, r: Range): number {
  if (widthPx <= 0) return 0
  const d = Math.round((dxPx * rangeDays(r)) / widthPx)
  return d === 0 ? 0 : d // no -0
}

/** Width of the timeline in pixels: the zoom's scale, but never narrower than the container. */
export function timelineWidth(r: Range, zoom: Zoom, containerPx: number): number {
  return Math.max(containerPx, Math.round(rangeDays(r) * PX_PER_DAY[zoom]))
}

// ---------- header ----------

const SHORT_MONTHS: Record<Lang, string[]> = {
  de: ['Jan', 'Feb', 'Mär', 'Apr', 'Mai', 'Jun', 'Jul', 'Aug', 'Sep', 'Okt', 'Nov', 'Dez'],
  en: ['Jan', 'Feb', 'Mar', 'Apr', 'May', 'Jun', 'Jul', 'Aug', 'Sep', 'Oct', 'Nov', 'Dec'],
}
const LONG_MONTHS: Record<Lang, string[]> = {
  de: ['Januar', 'Februar', 'März', 'April', 'Mai', 'Juni', 'Juli', 'August', 'September', 'Oktober', 'November', 'Dezember'],
  en: ['January', 'February', 'March', 'April', 'May', 'June', 'July', 'August', 'September', 'October', 'November', 'December'],
}

/** "Dez" / "Dec". */
export const shortMonth = (iso: string, lang: Lang) => SHORT_MONTHS[lang][Number(iso.slice(5, 7)) - 1] ?? ''
/** "Dezember 2026" / "December 2026" (YYYY-MM or a full date). */
export const longMonth = (iso: string, lang: Lang) => `${LONG_MONTHS[lang][Number(iso.slice(5, 7)) - 1] ?? ''} ${iso.slice(0, 4)}`

export interface Tick {
  /** first day of the unit */
  iso: string
  /** position and width (fractions of the range) */
  left: number
  width: number
  label: string
  /** the year, shown next to the label at the first unit and at the start of each year */
  year?: string
}

/** Header labels: months, quarters ("Q1") or years, with the year at January and at the first one. */
export function ticks(r: Range, zoom: Zoom, lang: Lang): Tick[] {
  const step = unitMonths[zoom]
  const out: Tick[] = []
  let iso = unitStart[zoom](r.from)
  for (let guard = 0; iso < r.to && guard < 1000; guard++) {
    const next = addMonths(iso, step)
    const left = Math.max(0, fraction(iso, r))
    const right = Math.min(1, fraction(next, r))
    const first = out.length === 0
    const month = Number(iso.slice(5, 7))
    const label = zoom === 'months' ? shortMonth(iso, lang) : zoom === 'quarters' ? `Q${Math.floor((month - 1) / 3) + 1}` : iso.slice(0, 4)
    const year = zoom !== 'year' && (first || month === 1) ? iso.slice(0, 4) : undefined
    out.push({ iso, left, width: right - left, label, year })
    iso = next
  }
  return out
}

/** Vertical gridlines (positions): month starts, quarter starts in the year view. Excludes the left edge. */
export function gridLines(r: Range, zoom: Zoom): number[] {
  const step = zoom === 'year' ? 3 : 1
  const out: number[] = []
  let iso = zoom === 'year' ? startOfQuarter(r.from) : startOfMonth(r.from)
  for (let guard = 0; iso < r.to && guard < 1000; guard++) {
    const f = fraction(iso, r)
    if (f > 0) out.push(f)
    iso = addMonths(iso, step)
  }
  return out
}

/** Whether a gridline at this month start is a major one (start of a quarter/year in the coarser views). */
export function isMajorLine(iso: string, zoom: Zoom): boolean {
  const m = Number(iso.slice(5, 7))
  return zoom === 'months' ? false : zoom === 'quarters' ? (m - 1) % 3 === 0 : m === 1
}

// ---------- epics ----------

export type Placement =
  | { kind: 'bar'; left: number; right: number; clipStart: boolean; clipEnd: boolean }
  | { kind: 'milestone'; at: number }

/**
 * Where an epic goes: a bar from the start of its start day to the end of its target day, or a
 * milestone (◆) at its target when it has no start. Null when it lies completely outside the range.
 */
export function placement(start: string | null, target: string, r: Range): Placement | null {
  if (!start || start > target) {
    const at = midFraction(target, r)
    return at < 0 || at > 1 ? null : { kind: 'milestone', at }
  }
  const left = fraction(start, r)
  const right = fraction(addDays(target, 1), r)
  if (right <= 0 || left >= 1) return null
  return { kind: 'bar', left: Math.max(0, left), right: Math.min(1, right), clipStart: left < 0, clipEnd: right > 1 }
}

export type DragMode = 'move' | 'start' | 'end' | 'milestone'

export interface EpicDates {
  start: string | null
  target: string
  /** no target planned: the bar runs up to today with an open end */
  open?: boolean
}

/**
 * Dates after dragging by `delta` days: the whole bar (both dates), its left edge (start, at most the
 * target), its right edge (target, at least the start) or a milestone (target).
 */
export function applyDrag(mode: DragMode, d: EpicDates, delta: number): EpicDates {
  switch (mode) {
    case 'move':
      return { start: d.start ? addDays(d.start, delta) : null, target: addDays(d.target, delta) }
    case 'start': {
      const s = addDays(d.start ?? d.target, delta)
      return { ...d, start: s > d.target ? d.target : s }
    }
    case 'end': { // gives an open bar its target
      const t = addDays(d.target, delta)
      return { start: d.start, target: d.start && t < d.start ? d.start : t }
    }
    case 'milestone':
      return { start: d.start, target: addDays(d.target, delta) }
  }
}

/**
 * The PATCH body for a drag result: only what changed, or null. A target that came from the
 * version becomes the epic's own once it is moved.
 */
export function dragPatch(before: EpicDates, after: EpicDates): { start_date?: string | null; target_date?: string } | null {
  const body: { start_date?: string | null; target_date?: string } = {}
  if (after.start !== before.start) body.start_date = after.start
  if (after.target !== before.target) body.target_date = after.target
  return Object.keys(body).length ? body : null
}

/** Rough text width (UI font at ~12.5px); good enough to decide whether a label fits into a bar. */
export function textWidth(text: string, charPx = 7.1): number {
  return text.length * charPx
}

/** Whether a bar of `widthPx` can hold its label (with padding). */
export function labelFits(text: string, widthPx: number, padPx = 22): boolean {
  return textWidth(text) + padPx <= widthPx
}

/** Shortest part of a title worth showing shortened in its bar: this share of it, and at least TRUNC_MIN characters. */
const TRUNC_SHARE = 0.6
const TRUNC_MIN = 12

/**
 * Where a bar's label goes: 'full' (title and progress inside), 'short' (only the title, whole or cut
 * with "…" when at least 60 % of it and 12 characters fit; the progress moves next to the bar) or 'outside'
 * (everything next to the bar). `prefix` is drawn before the title ("✓ "), `extra` after it ("3/8").
 */
export function labelFit(prefix: string, title: string, extra: string, widthPx: number, padPx = 22): 'full' | 'short' | 'outside' {
  if (labelFits(`${prefix}${title}${extra && ` ${extra}`}`, widthPx, padPx)) return 'full'
  if (labelFits(`${prefix}${title}`, widthPx, padPx)) return 'short' // the whole title, the progress next to the bar
  const room = Math.floor((widthPx - padPx - textWidth(prefix) - textWidth('…')) / textWidth('x') + 1e-9)
  return room >= Math.max(TRUNC_MIN, Math.ceil(title.length * TRUNC_SHARE)) ? 'short' : 'outside'
}

/** "25.01." (de) / "25 Jan" (en). */
export function shortDate(iso: string, lang: Lang): string {
  const d = Number(iso.slice(8, 10))
  return lang === 'de' ? `${pad(d)}.${iso.slice(5, 7)}.` : `${d} ${shortMonth(iso, lang)}`
}

/** "25.01.2027" (de) / "25 Jan 2027" (en). */
export function fullDate(iso: string, lang: Lang): string {
  return lang === 'de' ? `${shortDate(iso, lang)}${iso.slice(0, 4)}` : `${shortDate(iso, lang)} ${iso.slice(0, 4)}`
}

/** "09.11.2026 – 25.01.2027" or just the target for milestones. */
export function period(d: EpicDates, lang: Lang): string {
  if (d.open && d.start) return `${lang === 'en' ? 'since' : 'seit'} ${fullDate(d.start, lang)}`
  return d.start && d.start <= d.target ? `${fullDate(d.start, lang)} – ${fullDate(d.target, lang)}` : fullDate(d.target, lang)
}

/** Distance in months between two YYYY-MM months (inclusive count). */
export const monthsBetween = (a: string, b: string) => Math.abs(monthIndex(`${b}-01`) - monthIndex(`${a}-01`)) + 1

/** Header units of the PDF: months, quarters beyond 15 months, years beyond 36 (labels would collide). */
export function printZoom(r: Range): Zoom {
  const n = monthsBetween(r.from.slice(0, 7), lastMonthOf(r))
  return n > 36 ? 'year' : n > 15 ? 'quarters' : 'months'
}

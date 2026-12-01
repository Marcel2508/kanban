// Calendar math for the date picker. Days are YYYY-MM-DD strings in local time (no time zones involved).

const pad = (n: number) => String(n).padStart(2, '0')

/** YYYY-MM-DD of a local Date. */
export function isoOf(d: Date): string {
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}`
}

/** The local Date (midnight) of a YYYY-MM-DD string. */
export function dateOf(iso: string): Date {
  const [y = 1970, m = 1, d = 1] = iso.split('-').map(Number)
  return new Date(y, m - 1, d)
}

/** Whether s is a real calendar day as YYYY-MM-DD (rejects 2027-02-30). */
export function isIsoDate(s: string): boolean {
  return /^\d{4}-\d{2}-\d{2}$/.test(s) && isoOf(dateOf(s)) === s
}

export function addDays(iso: string, n: number): string {
  const d = dateOf(iso)
  d.setDate(d.getDate() + n)
  return isoOf(d)
}

/** The same day n months later, clamped to the month's last day (31 Jan + 1 → 28/29 Feb). */
export function addMonths(iso: string, n: number): string {
  const d = dateOf(iso)
  const day = d.getDate()
  d.setDate(1)
  d.setMonth(d.getMonth() + n)
  const last = new Date(d.getFullYear(), d.getMonth() + 1, 0).getDate()
  d.setDate(Math.min(day, last))
  return isoOf(d)
}

/** First day of iso's month. */
export const monthStart = (iso: string) => iso.slice(0, 8) + '01'

/**
 * The 42 days (6 weeks, Monday first) shown for the month of `iso`: the month plus the days before and
 * after it that complete the weeks.
 */
export function monthGrid(iso: string): string[] {
  const first = dateOf(monthStart(iso))
  const offset = (first.getDay() + 6) % 7 // days since Monday
  const start = addDays(isoOf(first), -offset)
  return Array.from({ length: 42 }, (_, i) => addDays(start, i))
}

/** Whether iso lies within [min, max] (either bound optional). */
export function inRange(iso: string, min?: string | null, max?: string | null): boolean {
  return (!min || iso >= min) && (!max || iso <= max)
}

/**
 * Reads a typed date: 2027-01-31, 31.1.2027, 31/01/2027 (day first, as the app shows dates in both
 * languages) or with a two-digit year (31.1.27 → 2027). Returns YYYY-MM-DD or null.
 */
export function parseTypedDate(text: string): string | null {
  const s = text.trim()
  let m = /^(\d{4})-(\d{1,2})-(\d{1,2})$/.exec(s)
  let y: number, mo: number, d: number
  if (m) {
    y = +m[1]!; mo = +m[2]!; d = +m[3]!
  } else if ((m = /^(\d{1,2})[./](\d{1,2})[./](\d{2}|\d{4})$/.exec(s))) {
    d = +m[1]!; mo = +m[2]!; y = +m[3]!
    if (m[3]!.length === 2) y += 2000
  } else {
    return null
  }
  const iso = `${y}-${pad(mo)}-${pad(d)}`
  return isIsoDate(iso) ? iso : null
}

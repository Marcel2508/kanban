// Calendar-date helpers. Dates without time ("2026-12-01") are local calendar days.

/** Today + n days as YYYY-MM-DD in the user's local time zone. */
export function localDatePlus(days: number, from = new Date()): string {
  const d = new Date(from)
  d.setDate(d.getDate() + days)
  const pad = (n: number) => String(n).padStart(2, '0')
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}`
}

/**
 * Calendar days from today until a YYYY-MM-DD date: 0 = today, 1 = tomorrow, -1 = yesterday.
 * Rounded, so DST changes (23/25-hour days) do not matter.
 */
export function daysUntil(date: string, now = Date.now()): number {
  const [y = 0, m = 1, d = 1] = date.split('-').map(Number)
  const end = new Date(y, m - 1, d).getTime()
  return Math.round((end - startOfDay(new Date(now)).getTime()) / 86_400_000)
}

/** Start of the local day of `d`. */
export function startOfDay(d = new Date()): Date {
  const x = new Date(d)
  x.setHours(0, 0, 0, 0)
  return x
}

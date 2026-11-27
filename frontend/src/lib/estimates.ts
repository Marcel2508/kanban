// Estimates (story points or hours) — formatting, parsing and sums.

import type { Estimation } from '../api'

/** Quick-pick values offered by the estimate picker. */
export const ESTIMATE_PRESETS: Record<Exclude<Estimation, 'none'>, number[]> = {
  points: [1, 2, 3, 5, 8, 13, 21],
  hours: [1, 2, 4, 8, 16, 24, 40],
}

/** Rounds to one decimal and formats with the user's locale ("2.5", "2,5"). */
export const fmtNum = (n: number) => (Math.round(n * 10) / 10).toLocaleString(undefined, { maximumFractionDigits: 1 })

export const estimateUnit = (mode: Estimation) => (mode === 'hours' ? 'h' : 'SP')

/** "5 SP" / "8 h"; empty when there is no estimate or estimation is off. */
export function formatEstimate(v: number | null | undefined, mode: Estimation): string {
  if (v === null || v === undefined || mode === 'none') return ''
  return `${fmtNum(v)} ${estimateUnit(mode)}`
}

/** Parses user input ("3", "2,5"); null when invalid or out of range (0–9999). */
export function parseEstimate(q: string): number | null {
  const n = Number(q.trim().replace(',', '.'))
  if (q.trim() === '' || !Number.isFinite(n) || n < 0 || n > 9999) return null
  return Math.round(n * 100) / 100
}

export function sumEstimates(issues: { estimate: number | null }[]): number {
  return issues.reduce((acc, i) => acc + (i.estimate ?? 0), 0)
}

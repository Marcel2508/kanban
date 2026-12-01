// Small building blocks shared by the timeline, the mobile list and the print view.

import { useT } from '../../i18n'
import type { EpicRow } from './model'

/** Sidebar / button icon: three staggered bars. */
export const IconRoadmap = () => (
  <svg viewBox="0 0 16 16" width="16" height="16" fill="none" stroke="currentColor" strokeWidth="1.5" strokeLinecap="round" aria-hidden>
    <path d="M2 3.5h7M5 8h8.5M3.5 12.5h6" />
  </svg>
)

/** Status dot + lane name. */
export function EpicStatus({ row }: { row: EpicRow }) {
  return (
    <span className="rm-status">
      <i className={`rm-dot tone-${row.tone}`} aria-hidden />
      {row.lane?.name ?? ''}
    </span>
  )
}

/** Mini progress bar with "x of y". */
export function MiniProgress({ row, wide }: { row: EpicRow; wide?: boolean }) {
  const t = useT()
  const { done, total, ratio } = row.progress
  return (
    <span className="rm-mini-wrap">
      <span className={`rm-mini ${wide ? 'wide' : ''}`} aria-hidden><b style={{ width: `${ratio * 100}%` }} /></span>
      {t('roadmap.ofDone', { d: done, n: total })}
    </span>
  )
}

import type { ReactNode } from 'react'
import type { Priority } from '../../api'
import { useT } from '../../i18n'

const PATHS: Record<Priority, ReactNode> = {
  highest: <><path d="M3 9l5-4 5 4" /><path d="M3 13l5-4 5 4" /></>,
  high: <path d="M3 11l5-5 5 5" />,
  medium: <><path d="M3 6.5h10" /><path d="M3 10.5h10" /></>,
  low: <path d="M3 5l5 5 5-5" />,
  lowest: <><path d="M3 3l5 4 5-4" /><path d="M3 7.5l5 4 5-4" /></>,
}

/** Chevron-style priority icon (colour from --prio-* tokens), optionally with its label. */
export function PriorityIcon({ p, withLabel = false }: { p: Priority; withLabel?: boolean }) {
  const t = useT()
  return (
    <span className="prio" title={t(`prio.${p}`)}>
      <svg viewBox="0 0 16 16" width="16" height="16" fill="none" stroke={`var(--prio-${p})`} strokeWidth="2" strokeLinecap="round" strokeLinejoin="round">{PATHS[p]}</svg>
      {withLabel && <span>{t(`prio.${p}`)}</span>}
    </span>
  )
}

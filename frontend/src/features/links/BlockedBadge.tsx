import { useT } from '../../i18n'
import './links.css'

export function IconLock({ size = 13 }: { size?: number }) {
  return (
    <svg viewBox="0 0 16 16" width={size} height={size} fill="none" stroke="currentColor" strokeWidth="1.6" strokeLinecap="round" strokeLinejoin="round" aria-hidden>
      <rect x="3" y="7" width="10" height="7" rx="1.5" />
      <path d="M5.5 7V5a2.5 2.5 0 015 0v2" />
    </svg>
  )
}

/** Eye-slash icon for a linked issue in a project the user cannot see. */
export function IconHidden({ size = 14 }: { size?: number }) {
  return (
    <svg viewBox="0 0 16 16" width={size} height={size} fill="none" stroke="currentColor" strokeWidth="1.5" strokeLinecap="round" strokeLinejoin="round" aria-hidden>
      <path d="M2 2l12 12" />
      <path d="M6.6 3.6A6.6 6.6 0 0115 8a8.4 8.4 0 01-1.9 2.4M11 12a6.3 6.3 0 01-3 .7C4.5 12.7 2 10.4 1 8a8 8 0 012.6-3.3" />
      <path d="M6.6 6.6a2 2 0 002.8 2.8" />
    </svg>
  )
}

/** Lock icon for issues blocked by unfinished issues; renders nothing when not blocked. */
export function BlockedBadge({ blockedBy }: { blockedBy?: string[] }) {
  const t = useT()
  if (!blockedBy || blockedBy.length === 0) return null
  const label = t('links.blockedTooltip', { keys: blockedBy.join(', ') })
  return (
    <span className="blocked-badge" title={label} aria-label={label} role="img">
      <IconLock />
    </span>
  )
}

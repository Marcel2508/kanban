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

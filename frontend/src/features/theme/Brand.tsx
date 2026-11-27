import { useState } from 'react'
import { useTheme } from './api'
import './theme.css'

/** Default mark (three bars) drawn with the current accent tokens. */
export function DefaultMark({ size = 24 }: { size?: number }) {
  return (
    <svg className="brand-mark" viewBox="0 0 32 32" width={size} height={size} aria-hidden>
      <rect width="32" height="32" rx="7" style={{ fill: 'var(--accent)' }} />
      <rect x="7" y="8" width="5" height="16" rx="1.5" style={{ fill: 'var(--on-accent)' }} />
      <rect x="14" y="8" width="5" height="11" rx="1.5" style={{ fill: 'var(--on-accent)' }} opacity=".85" />
      <rect x="21" y="8" width="5" height="7" rx="1.5" style={{ fill: 'var(--on-accent)' }} opacity=".7" />
    </svg>
  )
}

/**
 * Logo + app name. A wide logo (wordmark, aspect > 2:1) replaces the name; a square
 * logo is shown next to it. Falls back to the default mark.
 */
export function Brand({ size = 24, name, className = 'brand-lockup' }: { size?: number; name?: string; className?: string }) {
  const theme = useTheme()
  const appName = name ?? theme.data?.app_name ?? ''
  const logo = theme.data?.logo_url
  const [wide, setWide] = useState(false)
  return (
    <span className={`${className} ${wide ? 'is-wordmark' : ''}`}>
      {logo ? (
        <img
          className="brand-logo"
          src={logo}
          alt={wide ? appName : ''}
          style={{ height: size, maxWidth: wide ? size * 6 : size * 1.6 }}
          onLoad={(e) => setWide(e.currentTarget.naturalWidth > e.currentTarget.naturalHeight * 2)}
        />
      ) : (
        <DefaultMark size={size} />
      )}
      {!wide && <span className="brand-name">{appName}</span>}
    </span>
  )
}

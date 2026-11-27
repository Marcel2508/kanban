import type { LaneTone } from '../../lib/lanes'

/** Status glyph: dashed ring (to do), half-filled (in progress), check (done). */
export function StatusDot({ tone }: { tone: LaneTone }) {
  if (tone === 'done') {
    return (
      <span className={`status-dot tone-${tone}`} aria-hidden>
        <svg viewBox="0 0 14 14" width="14" height="14"><circle cx="7" cy="7" r="6" fill="currentColor" /><path d="M4.2 7.2l1.9 1.9 3.7-4" fill="none" stroke="var(--bg-elev)" strokeWidth="1.6" strokeLinecap="round" strokeLinejoin="round" /></svg>
      </span>
    )
  }
  return (
    <span className={`status-dot tone-${tone}`} aria-hidden>
      <svg viewBox="0 0 14 14" width="14" height="14">
        <circle cx="7" cy="7" r="5.6" fill="none" stroke="currentColor" strokeWidth="1.6" strokeDasharray={tone === 'todo' ? '2.2 1.6' : undefined} />
        {tone === 'active' && <path d="M7 3.2 A3.8 3.8 0 0 1 7 10.8 Z" fill="currentColor" />}
      </svg>
    </span>
  )
}

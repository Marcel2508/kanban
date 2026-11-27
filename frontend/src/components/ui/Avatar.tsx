import { initials } from '../../lib/format'

const AVATAR_COLORS = ['#2f6fde', '#0f9d8a', '#c2410c', '#7c3aed', '#be185d', '#15803d', '#b45309', '#0e7490', '#4f46e5', '#9f1239']

/** Round initials avatar with a stable colour per user id; renders a placeholder when id/name are missing. */
export function Avatar({ id, name, size = 24 }: { id?: number | null; name?: string; size?: number }) {
  if (!id || !name) {
    return (
      <span className="avatar avatar-empty" style={{ width: size, height: size }} aria-hidden>
        <svg viewBox="0 0 16 16" width={size * 0.6} height={size * 0.6}><circle cx="8" cy="5.5" r="3" fill="currentColor" /><path d="M2.5 14c.6-3 2.9-4.5 5.5-4.5s4.9 1.5 5.5 4.5" fill="currentColor" /></svg>
      </span>
    )
  }
  return (
    <span className="avatar" title={name} style={{ width: size, height: size, fontSize: size * 0.42, background: AVATAR_COLORS[id % AVATAR_COLORS.length] }}>
      {initials(name)}
    </span>
  )
}

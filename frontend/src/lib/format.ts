// Small formatting helpers without React or i18n dependencies.

import type { Member } from '../api'

/** "Anna Schneider" → "AS"; single names → first letter. */
export function initials(name: string) {
  const parts = name.trim().split(/\s+/).filter(Boolean)
  const first = parts[0]?.[0] ?? ''
  const last = parts.length > 1 ? parts[parts.length - 1]?.[0] ?? '' : ''
  return (first + last).toUpperCase() || '?'
}

/** Display name of a project member ('' for unknown/unset). */
export function memberName(members: Member[], id: number | null | undefined) {
  if (!id) return ''
  return members.find((m) => m.user_id === id)?.name ?? ''
}

export function formatSize(n: number) {
  if (n < 1024) return `${n} B`
  if (n < 1024 * 1024) return `${(n / 1024).toFixed(0)} KB`
  return `${(n / 1024 / 1024).toFixed(1)} MB`
}

/** Two-letter project badge text. */
export const projectBadge = (key: string) => key.slice(0, 2)

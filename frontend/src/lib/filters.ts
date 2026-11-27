// Issue filters shared by board and backlog (text, assignee, priority, version).

import type { Issue, Member, Priority, Version } from '../api'

export interface Filter {
  text: string
  /** 'all' | 'me' | 'none' | '<user id>' */
  assignee: string
  priority: 'all' | Priority
  /** 'all' | 'none' | '<version id>' (optional for filters stored before versions existed) */
  version?: string
}

export const emptyFilter: Filter = { text: '', assignee: 'all', priority: 'all', version: 'all' }

const isId = (v: string | undefined): v is string => !!v && /^\d+$/.test(v)

/** Restores a filter from storage; anything unreadable falls back to the empty filter. */
export function parseFilter(raw: string | null): Filter {
  try {
    const v: unknown = JSON.parse(raw ?? '{}')
    return v && typeof v === 'object' ? { ...emptyFilter, ...(v as Partial<Filter>) } : emptyFilter
  } catch {
    return emptyFilter
  }
}

/** Drops assignee/version filter values that no longer exist in the project. */
export function sanitizeFilter(f: Filter, members: Member[], versions: Version[]): Filter {
  let out = f
  if (isId(f.assignee) && !members.some((m) => String(m.user_id) === f.assignee)) out = { ...out, assignee: 'all' }
  if (isId(f.version) && !versions.some((v) => String(v.id) === f.version)) out = { ...out, version: 'all' }
  return out
}

export function isFiltered(f: Filter) {
  return f.text !== '' || f.assignee !== 'all' || f.priority !== 'all' || (f.version ?? 'all') !== 'all'
}

export function applyFilter(issues: Issue[], f: Filter, meId: number): Issue[] {
  const q = f.text.trim().toLowerCase()
  const version = f.version ?? 'all'
  return issues.filter((i) => {
    if (q && !i.title.toLowerCase().includes(q) && !i.key.toLowerCase().includes(q)) return false
    if (f.assignee === 'me' && i.assignee_id !== meId) return false
    if (f.assignee === 'none' && i.assignee_id !== null) return false
    if (isId(f.assignee) && i.assignee_id !== Number(f.assignee)) return false
    if (f.priority !== 'all' && i.priority !== f.priority) return false
    if (version === 'none' && i.version_id !== null) return false
    if (isId(version) && i.version_id !== Number(version)) return false
    return true
  })
}

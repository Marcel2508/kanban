// Issue filters shared by board and backlog (text, assignee, priority, version, status, more).

import type { Issue, IssueType, Label, Lane, Member, Priority, Version } from '../api'

export interface Filter {
  text: string
  /** 'all' | 'me' | 'none' | '<user id>' */
  assignee: string
  priority: 'all' | Priority
  /** 'all' | 'none' | '<version id>' (optional for filters stored before versions existed) */
  version?: string
  /** 'all' | 'none' | '<label id>' */
  label?: string
  /** 'all' | 'none' | '<issue type id>' */
  type?: string
  /**
   * Backlog only: 'open' (default: the backlog hides done issues, sprints show all of theirs) |
   * 'all' (done issues too) | 'done' | '<lane id>'.
   */
  status?: string
  /** 'all' | 'blocked' | 'unestimated' */
  more?: 'all' | 'blocked' | 'unestimated'
  /** 'all' | 'none' | '<epic issue id>': issues of an epic (subtasks by their parent's epic) and the epic itself */
  epic?: string
  /**
   * Board/backlog list epics themselves. Unset: the project's default (hidden, since epics have no
   * sprint; shown on support boards, where epics are the customers' tickets).
   */
  showEpics?: boolean
}

export const emptyFilter: Filter = { text: '', assignee: 'all', priority: 'all', version: 'all', label: 'all', type: 'all', status: 'open', more: 'all', epic: 'all' }

/** Whether the page lists epics: the filter's choice, else the project's default. */
export const showsEpics = (f: Filter, byDefault: boolean) => f.showEpics ?? byDefault

/** The filter after switching "show epics": back to unset when that is the project's default. */
export const toggleEpics = (f: Filter, byDefault: boolean): Filter => {
  const next = !showsEpics(f, byDefault)
  const { showEpics: _, ...rest } = f
  return next === byDefault ? rest : { ...rest, showEpics: next }
}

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

/** Drops assignee/version/label/lane filter values that no longer exist in the project. */
export function sanitizeFilter(f: Filter, members: Member[], versions: Version[], lanes: Lane[] = [], labels: Label[] = [], types: IssueType[] = []): Filter {
  let out = f
  if (isId(f.type) && !types.some((t) => String(t.id) === f.type)) out = { ...out, type: 'all' }
  if (isId(f.label) && !labels.some((l) => String(l.id) === f.label)) out = { ...out, label: 'all' }
  if (isId(f.assignee) && !members.some((m) => String(m.user_id) === f.assignee)) out = { ...out, assignee: 'all' }
  if (isId(f.version) && !versions.some((v) => String(v.id) === f.version)) out = { ...out, version: 'all' }
  if (isId(f.status) && lanes.length > 0 && !lanes.some((l) => String(l.id) === f.status)) out = { ...out, status: 'open' }
  if (!types.some((t) => t.is_epic) && ((f.epic ?? 'all') !== 'all' || f.showEpics !== undefined)) {
    const { showEpics: _, ...rest } = out
    out = { ...rest, epic: 'all' }
  }
  return out
}

/** Resets the epic filter when its epic no longer exists (deleted, or no longer of the epic type). */
export function dropMissingEpic(f: Filter, epics: Pick<Issue, 'id'>[]): Filter {
  return isId(f.epic) && !epics.some((e) => String(e.id) === f.epic) ? { ...f, epic: 'all' } : f
}

export function isFiltered(f: Filter) {
  return f.text !== '' || f.assignee !== 'all' || f.priority !== 'all' || (f.version ?? 'all') !== 'all' || (f.label ?? 'all') !== 'all' || (f.type ?? 'all') !== 'all' ||
    (f.status ?? 'open') !== 'open' || (f.more ?? 'all') !== 'all' || (f.epic ?? 'all') !== 'all' || f.showEpics !== undefined
}

/** Project context some filters need: done lanes (status) and blocked issues (more: blocked). */
export interface FilterContext {
  doneLanes?: Set<number>
  /** issue id → keys of the issues blocking it */
  blocked?: Map<number, string[]>
  /** the epic an issue belongs to (default: its own epic_id; pass one that resolves subtasks via their parent) */
  epicOf?: (i: Issue) => number | null
}

export function applyFilter(issues: Issue[], f: Filter, meId: number, ctx: FilterContext = {}): Issue[] {
  const q = f.text.trim().toLowerCase()
  const version = f.version ?? 'all'
  const label = f.label ?? 'all'
  const type = f.type ?? 'all'
  const status = f.status ?? 'open'
  const more = f.more ?? 'all'
  const epic = f.epic ?? 'all'
  const epicOf = ctx.epicOf ?? ((i: Issue) => i.epic_id)
  return issues.filter((i) => {
    if (q && !i.title.toLowerCase().includes(q) && !i.key.toLowerCase().includes(q)) return false
    if (f.assignee === 'me' && i.assignee_id !== meId) return false
    if (f.assignee === 'none' && i.assignee_id !== null) return false
    if (isId(f.assignee) && i.assignee_id !== Number(f.assignee)) return false
    if (f.priority !== 'all' && i.priority !== f.priority) return false
    if (version === 'none' && i.version_id !== null) return false
    if (isId(version) && i.version_id !== Number(version)) return false
    if (label === 'none' && i.label_ids?.length) return false
    if (isId(label) && !i.label_ids?.includes(Number(label))) return false
    if (type === 'none' && i.type_id != null) return false
    if (isId(type) && i.type_id !== Number(type)) return false
    if (status === 'done' && !ctx.doneLanes?.has(i.lane_id)) return false
    if (isId(status) && i.lane_id !== Number(status)) return false
    if (more === 'blocked' && !ctx.blocked?.has(i.id)) return false
    if (more === 'unestimated' && i.estimate !== null) return false
    if (epic === 'none' && epicOf(i) !== null) return false
    if (isId(epic) && epicOf(i) !== Number(epic) && i.id !== Number(epic)) return false // the epic itself counts too (with "Show epics")
    return true
  })
}

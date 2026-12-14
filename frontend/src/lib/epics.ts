// Epics: issues of the project's epic type (at most one type per project). They collect other
// issues (epic_id), never run in a sprint and appear on the roadmap with a target date.

import type { Issue, IssueType, Lane, Version } from '../api'
import { addDays } from './calendar'
import { laneTone } from './lanes'

/** The project's epic type, if it has one. */
export function epicType(types: IssueType[]): IssueType | undefined {
  return types.find((t) => t.is_epic)
}

/** Whether an issue is an epic. */
export function isEpic(issue: Pick<Issue, 'type_id'>, types: IssueType[]): boolean {
  const et = epicType(types)
  return !!et && issue.type_id === et.id
}

/** A predicate for "is an epic", for filtering many issues at once. */
export function epicPredicate(types: IssueType[]): (i: Pick<Issue, 'type_id'>) => boolean {
  const id = epicType(types)?.id
  return id === undefined ? () => false : (i) => i.type_id === id
}

/** The epics of a project, by title. */
export function epicsOf(issues: Issue[], types: IssueType[]): Issue[] {
  const epic = epicPredicate(types)
  return issues.filter(epic).sort((a, b) => a.title.localeCompare(b.title) || a.id - b.id)
}

/**
 * When an epic is due: its own target date, else the release date of its (target) version.
 * Returns an ISO date (YYYY-MM-DD) or null.
 */
export function effectiveTarget(epic: Pick<Issue, 'target_date' | 'version_id'>, versions: Pick<Version, 'id' | 'release_date'>[]): string | null {
  if (epic.target_date) return epic.target_date
  if (epic.version_id == null) return null
  return versions.find((v) => v.id === epic.version_id)?.release_date ?? null
}

/**
 * The start of an epic "from the previous release": the day after the latest release date before
 * the one of its version, with that release. Null without a version, its date or an earlier release.
 * The server computes the same (domain.ReleaseStart).
 */
export function releaseStart(versionId: number | null, versions: Version[]): { date: string; after: Version } | null {
  const own = versions.find((v) => v.id === versionId)?.release_date
  if (!own) return null
  let after: Version | undefined
  for (const v of versions) {
    if (v.release_date && v.release_date < own && (!after || v.release_date > after.release_date!)) after = v
  }
  return after ? { date: addDays(after.release_date!, 1), after } : null
}

/** The start of an epic: its own start date, or the one computed "from the previous release". */
export function effectiveStart(epic: Pick<Issue, 'start_date' | 'start_after_release' | 'version_id'>, versions: Version[]): string | null {
  return epic.start_after_release ? releaseStart(epic.version_id, versions)?.date ?? null : epic.start_date
}

export interface EpicProgress {
  done: number
  total: number
  /** 0…1 (0 without issues) */
  ratio: number
}

/** Done / all issues of an epic. */
export function epicProgress(epic: Pick<Issue, 'child_done' | 'child_count'>): EpicProgress {
  const total = epic.child_count
  const done = Math.min(epic.child_done, total)
  return { done, total, ratio: total > 0 ? done / total : 0 }
}

/** How many of the given issues are done, in progress or still to do (by their lane). */
export function toneCounts(issues: Pick<Issue, 'lane_id'>[], lanes: Lane[]): Record<'todo' | 'active' | 'done', number> {
  const out = { todo: 0, active: 0, done: 0 }
  for (const i of issues) {
    const lane = lanes.find((l) => l.id === i.lane_id)
    out[lane ? laneTone(lane, lanes) : 'todo']++
  }
  return out
}

/**
 * Whether an issue can join epic `epicId`: a top-level issue that is no epic and not in it yet. An issue
 * of another epic can (joining moves it); a subtask follows its parent's epic.
 */
export function isEpicCandidate(i: Pick<Issue, 'parent_id' | 'type_id' | 'epic_id'>, types: IssueType[], epicId: number): boolean {
  return i.parent_id === null && !isEpic(i, types) && i.epic_id !== epicId
}

/** Issues that can join epic `epicId` (see isEpicCandidate), newest first. */
export function epicCandidates(issues: Issue[], types: IssueType[], epicId: number): Issue[] {
  return issues.filter((i) => isEpicCandidate(i, types, epicId)).sort((a, b) => b.number - a.number)
}

/** The epic an issue belongs to: its own, or (for a subtask) its parent's. */
export function epicIdOf(issue: Pick<Issue, 'epic_id' | 'parent_id'>, byId: Map<number, Pick<Issue, 'epic_id'>>): number | null {
  if (issue.parent_id !== null) return byId.get(issue.parent_id)?.epic_id ?? null
  return issue.epic_id
}

/**
 * Issues that "adopt_links" would add to an epic of type `typeId`: top-level issues of another type
 * without an epic, linked to such an epic with "relates" (how imports used to model epics).
 */
export function adoptableCount(links: { type: string; source_id: number; target_id: number }[], issues: Issue[], typeId: number): number {
  const byId = new Map(issues.map((i) => [i.id, i]))
  const isEpicOfType = (id: number) => byId.get(id)?.type_id === typeId
  const out = new Set<number>()
  for (const l of links) {
    if (l.type !== 'relates') continue
    for (const [e, other] of [[l.source_id, l.target_id], [l.target_id, l.source_id]]) {
      const o = byId.get(other)
      if (isEpicOfType(e) && o && o.type_id !== typeId && o.parent_id === null && o.epic_id === null) out.add(other)
    }
  }
  return out.size
}

export interface EpicIndex {
  isEpic: (i: Pick<Issue, 'type_id'>) => boolean
  /** the project's epics, by title */
  epics: Issue[]
  /** the epic an issue belongs to (subtasks: their parent's) */
  epicOf: (i: Pick<Issue, 'epic_id' | 'parent_id'>) => number | null
  /** issue id → the epic it belongs to (subtasks: their parent's) */
  epicFor: Map<number, Issue>
}

/** Everything board and backlog need to know about the epics of a list of issues. */
export function epicIndex(issues: Issue[], types: IssueType[]): EpicIndex {
  const isEpicFn = epicPredicate(types)
  const byId = new Map(issues.map((i) => [i.id, i]))
  const epicOf = (i: Pick<Issue, 'epic_id' | 'parent_id'>) => epicIdOf(i, byId)
  const epicFor = new Map<number, Issue>()
  for (const i of issues) {
    const e = epicOf(i)
    const epic = e === null ? undefined : byId.get(e)
    if (epic) epicFor.set(i.id, epic)
  }
  return { isEpic: isEpicFn, epics: epicsOf(issues, types), epicOf, epicFor }
}

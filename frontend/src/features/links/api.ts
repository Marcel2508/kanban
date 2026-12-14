import { del, get, patch, post, seg } from '../../api'
import type { LaneTone } from '../../lib/lanes'

/** Stored link types (directed source → target; relates is symmetric). */
export type LinkType = 'blocks' | 'duplicates' | 'relates'

/** A link seen from one issue's point of view. */
export type LinkKind = 'blocked_by' | 'blocks' | 'duplicates' | 'duplicated_by' | 'relates'

export const LINK_KINDS: LinkKind[] = ['blocked_by', 'blocks', 'duplicates', 'duplicated_by', 'relates']

export interface IssueLink {
  id: number
  type: LinkType
  source_id: number
  target_id: number
  source_key: string
  target_key: string
  created_at: string
  /** the end in another project (cross-project links only) */
  foreign?: LinkedIssue
}

/** An issue of another project at one end of a link. */
export type LinkedIssue =
  | {
    hidden?: false
    id: number
    key: string
    project_key: string
    project_name: string
    title: string
    status: string
    status_tone: LaneTone
    /** in a done lane, or left in a closed sprint */
    done: boolean
  }
  /** in a project the user cannot see: only key and state (the link's id of that end is 0) */
  | { hidden: true; key: string; done: boolean }

export const listLinks = (projectKey: string) => get<IssueLink[]>(`/projects/${seg(projectKey)}/links`)
export const createLink = (issueKey: string, targetKey: string, type: LinkKind) => post<IssueLink>(`/issues/${seg(issueKey)}/links`, { target_key: targetKey, type })
export const deleteLink = (id: number) => del(`/links/${seg(id)}`)
/** Changes a link's type as seen from `issueKey` (one of its issues). */
export const updateLink = (id: number, issueKey: string, type: LinkKind) => patch<IssueLink>(`/links/${seg(id)}`, { issue_key: issueKey, type })

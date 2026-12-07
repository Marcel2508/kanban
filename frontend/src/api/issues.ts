import { del, get, patch, post, seg, upload } from './client'
import type { Attachment, Comment, Issue, IssueCreate, IssueDetail, IssuePatch, SearchHit, Visibility } from './types'

export const listIssues = (projectKey: string) => get<Issue[]>(`/projects/${seg(projectKey)}/issues`)
/** Every issue of the project, including those of closed sprints (which listIssues leaves out). */
export const listIssuesWithClosed = (projectKey: string) => get<Issue[]>(`/projects/${seg(projectKey)}/issues?include_closed=1`)
export const getIssue = (issueKey: string) => get<IssueDetail>(`/issues/${seg(issueKey)}`)
export const createIssue = (projectKey: string, body: IssueCreate) => post<Issue>(`/projects/${seg(projectKey)}/issues`, body)
export const updateIssue = (issueKey: string, body: IssuePatch) => patch<IssueDetail>(`/issues/${seg(issueKey)}`, body)
export const deleteIssue = (issueKey: string) => del(`/issues/${seg(issueKey)}`)
export const searchIssues = (q: string) => get<SearchHit[]>(`/search?q=${encodeURIComponent(q)}`)

/** Drag & drop: new neighbours (null = list edge), optionally a new lane and/or sprint (null = backlog). */
export interface IssueMove {
  prev_id: number | null
  next_id: number | null
  lane_id?: number
  sprint_id?: number | null
}
export const moveIssue = (issueKey: string, body: IssueMove) => post<Issue>(`/issues/${seg(issueKey)}/move`, body)

export const cloneIssue = (issueKey: string, subtasks: boolean) => post<Issue>(`/issues/${seg(issueKey)}/clone`, { subtasks })
export const watchIssue = (issueKey: string, on: boolean) => (on ? post(`/issues/${seg(issueKey)}/watch`) : del(`/issues/${seg(issueKey)}/watch`))

// ---- comments ----
/** visibility "external": a reply to the customer (customer tickets) */
export const addComment = (issueKey: string, body: string, visibility?: Visibility) =>
  post<Comment>(`/issues/${seg(issueKey)}/comments`, visibility ? { body, visibility } : { body })
export const updateComment = (id: number, body: string) => patch<Comment>(`/comments/${seg(id)}`, { body })
export const deleteComment = (id: number) => del(`/comments/${seg(id)}`)

// ---- attachments ----
export const uploadAttachments = (issueKey: string, files: { file: File; name?: string }[]) =>
  upload<Attachment[]>(`/issues/${seg(issueKey)}/attachments`, files)
export const deleteAttachment = (id: number) => del(`/attachments/${seg(id)}`)

/** URL to view (inline: only types the server allows, see features/attachments/viewer.ts) or download an attachment. */
export function attachmentUrl(a: Pick<Attachment, 'id' | 'mime'>, inline = false): string {
  return `/api/attachments/${a.id}${inline ? '?inline=1' : ''}`
}
// Images the server serves inline (inlineSafe in backend/internal/issues/attachments.go); others
// (SVG, HEIC, TIFF, BMP …) are downloads, never a broken thumbnail.
const PREVIEW_IMAGES = new Set(['image/png', 'image/jpeg', 'image/gif', 'image/webp', 'image/avif'])
export const isPreviewImage = (mime: string) => PREVIEW_IMAGES.has(mime)

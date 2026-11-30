import { del, patch, post, seg } from './client'
import type { IssueType } from './types'

type TypeFields = Partial<Pick<IssueType, 'name' | 'icon' | 'color' | 'position' | 'is_default' | 'is_epic'>> & {
  /** with is_epic: turn "relates" links between epics and other issues into epic membership */
  adopt_links?: boolean
}

export const createIssueType = (projectKey: string, body: TypeFields & { name: string }) => post<IssueType>(`/projects/${seg(projectKey)}/issue-types`, body)
export const updateIssueType = (id: number, body: TypeFields) => patch<IssueType>(`/issue-types/${seg(id)}`, body)
export const deleteIssueType = (id: number) => del(`/issue-types/${seg(id)}`)

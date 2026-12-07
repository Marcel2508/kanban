import { api, del, get, patch, post, put, seg } from './client'
import type { Estimation, Lane, Project, ProjectData, Role } from './types'

export const listProjects = () => get<Project[]>('/projects')
export const getProject = (key: string) => get<ProjectData>(`/projects/${seg(key)}`)

export interface ProjectCreate {
  name: string
  key: string
  description: string
  use_sprints: boolean
  /** a support board (no sprints) */
  is_support?: boolean
}
export const createProject = (body: ProjectCreate) => post<Project>('/projects', body)

export interface ProjectUpdate {
  name: string
  description: string
  use_sprints: boolean
  estimation: Estimation
  /** one of ProjectData.public_urls, '' = the main public address */
  base_url?: string
  /** support board (customers get access through the portal; no sprints) */
  is_support?: boolean
  /** the "waiting for the customer" lane, null = none */
  waiting_lane_id?: number | null
}
export const updateProject = (key: string, body: Partial<ProjectUpdate>) => patch<Project>(`/projects/${seg(key)}`, body)
export const deleteProject = (key: string) => del(`/projects/${seg(key)}`)

// ---- lanes ----
export const createLane = (projectKey: string, name: string) => post<Lane>(`/projects/${seg(projectKey)}/lanes`, { name })
export const updateLane = (id: number, body: Partial<Pick<Lane, 'name' | 'is_done' | 'wip_limit'>>) => patch<Lane>(`/lanes/${seg(id)}`, body)
export const reorderLanes = (projectKey: string, ids: number[]) => put(`/projects/${seg(projectKey)}/lanes/order`, { ids })
/** moveTo: lane that receives the issues of the deleted lane (required when it is not empty) */
export const deleteLane = (id: number, moveTo?: number) =>
  api(`/lanes/${seg(id)}${moveTo !== undefined ? `?move_to=${seg(moveTo)}` : ''}`, { method: 'DELETE' })

// ---- members ----
export const setMemberRole = (projectKey: string, userId: number, role: Role) => put(`/projects/${seg(projectKey)}/members/${seg(userId)}`, { role })
export const removeMember = (projectKey: string, userId: number) => del(`/projects/${seg(projectKey)}/members/${seg(userId)}`)

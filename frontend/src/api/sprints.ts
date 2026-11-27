import { del, patch, post, seg } from './client'
import type { Sprint } from './types'

export const createSprint = (projectKey: string, name = '') => post<Sprint>(`/projects/${seg(projectKey)}/sprints`, { name })

export interface SprintUpdate {
  name: string
  goal: string
  start_date: string | null
  end_date: string | null
}
export const updateSprint = (id: number, body: SprintUpdate) => patch<Sprint>(`/sprints/${seg(id)}`, body)
export const startSprint = (id: number, dates: Pick<SprintUpdate, 'start_date' | 'end_date'>) => post<Sprint>(`/sprints/${seg(id)}/start`, dates)
/** moveTo: planned sprint that receives unfinished issues; null = backlog */
export const completeSprint = (id: number, moveTo: number | null) => post(`/sprints/${seg(id)}/complete`, { move_to: moveTo })
export const deleteSprint = (id: number) => del(`/sprints/${seg(id)}`)

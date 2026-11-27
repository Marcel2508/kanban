import { del, patch, post, seg } from './client'
import type { Version } from './types'

export const createVersion = (projectKey: string, name: string, releaseDate: string | null = null) =>
  post<Version>(`/projects/${seg(projectKey)}/versions`, { name, release_date: releaseDate })
export const updateVersion = (id: number, body: Partial<Pick<Version, 'name' | 'release_date' | 'released'>>) => patch<Version>(`/versions/${seg(id)}`, body)
export const deleteVersion = (id: number) => del(`/versions/${seg(id)}`)

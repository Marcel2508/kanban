import { del, patch, post, seg } from './client'
import type { Label, LabelColor } from './types'

export const createLabel = (projectKey: string, name: string, color?: LabelColor) => post<Label>(`/projects/${seg(projectKey)}/labels`, { name, color })
export const updateLabel = (id: number, body: Partial<Pick<Label, 'name' | 'color'>>) => patch<Label>(`/labels/${seg(id)}`, body)
export const deleteLabel = (id: number) => del(`/labels/${seg(id)}`)

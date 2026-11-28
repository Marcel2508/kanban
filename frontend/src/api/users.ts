import { del, get, patch, post, seg } from './client'
import type { Lang, Role, User, UserProjectAccess } from './types'

export const listUsers = () => get<User[]>('/users')

export interface UserFields {
  name: string
  username: string
  email: string
  lang: Lang
  is_admin: boolean
  is_active: boolean
}
export const createUser = (body: UserFields & { password: string; projects: { project_id: number; role: Role }[] }) => post<User>('/users', body)
/** password: undefined keeps the current one */
export const updateUser = (id: number, body: UserFields & { password?: string }) => patch<User>(`/users/${seg(id)}`, body)
export const listUserProjects = (id: number) => get<UserProjectAccess[]>(`/users/${seg(id)}/projects`)
/** Deletes (anonymizes) a user: sign-in, memberships and assignments are removed, the name stays in history. */
export const deleteUser = (id: number) => del<{ ok: true }>(`/users/${seg(id)}`)

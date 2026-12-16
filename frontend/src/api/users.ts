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
/** How a new account signs in: a password the admin sets, an invitation link, or single sign-on only. */
export type UserAccess = 'invite' | 'password' | 'sso'
/** A created user; for an invitation also the link (for the admin to pass on) and whether it was e-mailed. */
export type CreatedUser = User & { invite_url?: string; mailed?: boolean }
export const createUser = (body: UserFields & {
  access: UserAccess
  password?: string
  must_change_password?: boolean
  projects: { project_id: number; role: Role }[]
}) => post<CreatedUser>('/users', body)
/** password: undefined keeps the current one; must_change_password goes with a new password */
export const updateUser = (id: number, body: UserFields & { password?: string; must_change_password?: boolean }) => patch<User>(`/users/${seg(id)}`, body)
/** A reset link for an account with a password (2 hours, once), e-mailed when e-mail is set up. */
export const passwordResetLink = (id: number) => post<{ url: string; mailed: boolean }>(`/users/${seg(id)}/password-reset`)
export const listUserProjects = (id: number) => get<UserProjectAccess[]>(`/users/${seg(id)}/projects`)
/** Deletes (anonymizes) a user: sign-in, memberships and assignments are removed, the name stays in history. */
export const deleteUser = (id: number) => del<{ ok: true }>(`/users/${seg(id)}`)

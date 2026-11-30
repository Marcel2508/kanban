import { get, patch, post } from './client'
import type { Lang, Me, SetupStatus, User } from './types'

export const getSetupStatus = () => get<SetupStatus>('/setup')

export interface SetupRequest {
  name: string
  username: string
  email: string
  password: string
  project_name: string
  project_key: string
  setup_token: string
  lang: Lang
  /** the browser origin; stored as public URL when none is configured yet */
  app_url: string
}
export const completeSetup = (body: SetupRequest) => post('/setup', body)

export const login = (loginName: string, password: string) => post('/auth/login', { login: loginName, password })
export const logout = () => post('/auth/logout')

export const getMe = () => get<Me>('/me')

export interface ProfileUpdate {
  name: string
  lang: Lang
  notify_email: boolean
  done_days?: number
  default_project_id?: number
  clear_default_project?: boolean
}
export const updateMe = (body: ProfileUpdate) => patch<User>('/me', body)
export const updateMyLang = (lang: Lang) => patch<User>('/me', { lang })
export const changePassword = (current: string, next: string) => post('/me/password', { current, new: next })

export const sendTestEmail = (to: string) => post('/admin/test-email', { to })

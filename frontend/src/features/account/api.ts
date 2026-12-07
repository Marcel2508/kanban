// Account pages (signed out): invitation / reset links and "Forgot password?".

import { get, post } from '../../api/client'

export interface TokenInfo {
  purpose: 'invite' | 'reset'
  name: string
  email: string
  customer: string
}
export const checkPasswordToken = (token: string) => get<TokenInfo>(`/auth/password/token?token=${encodeURIComponent(token)}`)
export const setPasswordWithToken = (token: string, password: string) => post('/auth/password/reset', { token, password })
export const forgotPassword = (email: string) => post('/auth/password/forgot', { email })

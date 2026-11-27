import { del, get, post, seg } from './client'
import type { ApiToken, CreatedToken } from './types'

export const listTokens = () => get<ApiToken[]>('/me/tokens')
/** expiresInDays 0 = never expires */
export const createToken = (name: string, expiresInDays: number) => post<CreatedToken>('/me/tokens', { name, expires_in_days: expiresInDays })
export const revokeToken = (id: number) => del(`/me/tokens/${seg(id)}`)

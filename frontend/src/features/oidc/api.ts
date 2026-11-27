import type { User } from '../../api'

export interface OidcConfig {
  enabled: boolean
  display_name?: string
  password_login: boolean
}

/** Extra user flags sent by the backend for SSO (kept out of the shared api.ts). */
export type SsoUser = User & { sso?: boolean; has_password?: boolean }

export const ssoFlags = (u: User) => u as SsoUser

export const SSO_ERRORS = [
  'sso_state', 'sso_failed', 'sso_denied', 'sso_provider', 'sso_rate', 'sso_domain',
  'sso_inactive', 'sso_not_allowed', 'sso_no_email', 'sso_email_taken',
] as const
export type SsoError = (typeof SSO_ERRORS)[number]

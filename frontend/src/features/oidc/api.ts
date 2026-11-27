import { get } from '../../api'

export interface OidcConfig {
  enabled: boolean
  display_name?: string
  password_login: boolean
}

export const SSO_ERRORS = [
  'sso_state', 'sso_failed', 'sso_denied', 'sso_provider', 'sso_rate', 'sso_domain',
  'sso_inactive', 'sso_not_allowed', 'sso_no_email', 'sso_email_taken',
] as const
export type SsoError = (typeof SSO_ERRORS)[number]

export const getOidcConfig = () => get<OidcConfig>('/auth/oidc/config')

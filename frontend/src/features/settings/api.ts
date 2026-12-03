import { get, post, put, qk } from '../../api'

/** Where an effective value comes from: admin menu, legacy environment variable or built-in default. */
export type Source = 'settings' | 'env' | 'default'

export interface GeneralSettings {
  app_url: string
  app_url_source: Source
  extra_urls: string[]
  max_upload_mb: number
  max_upload_source: Source
  max_upload_limit: number
}

export interface EmailSettings {
  source: Source
  configured: boolean
  host: string
  port: number
  security: 'starttls' | 'tls' | 'none'
  user: string
  from: string
  password_set: boolean
  digest_minutes: number
}

export interface SsoSettings {
  source: Source
  active: boolean
  enabled: boolean
  issuer: string
  client_id: string
  client_secret_set: boolean
  display_name: string
  scopes: string
  auto_create: boolean
  link_by_email: boolean
  trust_email: boolean
  allowed_domains: string
  admin_group: string
  groups_claim: string
  password_login: boolean
  redirect_uri: string
  /** one per public address, the main one first */
  redirect_uris: string[]
}

export interface SecuritySettings {
  trust_proxy: boolean
  trust_proxy_source: Source
  cookie_secure: boolean
  hsts: boolean
  forwarded_header_seen: boolean
  client_ip: string
}

export interface SsoProbe {
  ok: boolean
  issuer: string
  error?: string
  authorization_endpoint?: string
  token_endpoint?: string
  userinfo_endpoint?: string
  scopes_supported?: string[]
  pkce_s256?: boolean
}

export type Section = 'general' | 'email' | 'sso' | 'security'

export const settingsKey = (s: Section) => qk.adminSettings(s)
export const loadSettings = <T,>(s: Section) => get<T>(`/admin/settings/${s}`)
export const saveSettings = <T,>(s: Section, body: unknown) => put<T>(`/admin/settings/${s}`, body)
export const probeSso = (issuer: string) => post<SsoProbe>('/admin/settings/sso/test', { issuer })

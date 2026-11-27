import { useEffect, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { get } from '../../api'
import { useT, type TKey } from '../../i18n'
import { SSO_ERRORS, type OidcConfig, type SsoError } from './api'
import './oidc.css'

export function useOidcConfig() {
  return useQuery({
    queryKey: ['oidc-config'],
    queryFn: () => get<OidcConfig>('/auth/oidc/config'),
    staleTime: 5 * 60_000,
    retry: false,
  })
}

/** Reads ?sso_error=… once (from the OIDC callback), removes it from the URL and returns the message. */
export function useSsoError(): string | null {
  const t = useT()
  const [code] = useState<SsoError | null>(() => {
    const v = new URLSearchParams(window.location.search).get('sso_error')
    return v && (SSO_ERRORS as readonly string[]).includes(v) ? (v as SsoError) : v ? 'sso_failed' : null
  })
  useEffect(() => {
    const url = new URL(window.location.href)
    if (url.searchParams.has('sso_error')) {
      url.searchParams.delete('sso_error')
      window.history.replaceState(null, '', url.pathname + url.search + url.hash)
    }
  }, [])
  return code ? t(`sso.err.${code}` as TKey) : null
}

/** Starts the OIDC flow and comes back to the page the user wanted to open. */
export function SsoButton({ name, primary }: { name: string; primary: boolean }) {
  const t = useT()
  const url = new URL(window.location.href)
  url.searchParams.delete('sso_error')
  const here = url.pathname + url.search
  const href = '/api/auth/oidc/start?redirect=' + encodeURIComponent(here.startsWith('/api/') ? '/' : here)
  return (
    <a className={`btn btn-block btn-sso ${primary ? 'btn-primary' : ''}`} href={href}>
      <svg viewBox="0 0 16 16" width="16" height="16" fill="none" stroke="currentColor" strokeWidth="1.5" strokeLinecap="round" strokeLinejoin="round" aria-hidden>
        <circle cx="5.5" cy="8" r="3" />
        <path d="M8.5 8h6M12.5 8v2.5M14.5 8v1.5" />
      </svg>
      {t('sso.button', { name })}
    </a>
  )
}

import { useState } from 'react'
import { useQueryClient } from '@tanstack/react-query'
import { post } from '../api'
import { errorText, useT } from '../i18n'
import { ErrorNote, Field } from '../components/ui'
import { Brand } from '../features/theme/Brand'
import { SsoButton, useOidcConfig, useSsoError } from '../features/oidc/Sso'

export default function Login({ appName }: { appName: string }) {
  const t = useT()
  const qc = useQueryClient()
  const oidc = useOidcConfig()
  const ssoError = useSsoError()
  const [login, setLogin] = useState('')
  const [password, setPassword] = useState('')
  const [error, setError] = useState<string | null>(null)
  const [busy, setBusy] = useState(false)
  const [showPassword, setShowPassword] = useState(false)

  const sso = oidc.data?.enabled ? oidc.data : null
  // Password login is either fully available, or (SSO-only mode) hidden behind a break-glass toggle for admins.
  const passwordAllowed = oidc.data?.password_login ?? true
  const passwordVisible = passwordAllowed || showPassword

  const submit = async (e: React.FormEvent) => {
    e.preventDefault()
    setBusy(true)
    setError(null)
    try {
      await post('/auth/login', { login, password })
      await qc.invalidateQueries({ queryKey: ['me'] })
    } catch (err) {
      setError(errorText(t, err))
    } finally {
      setBusy(false)
    }
  }

  return (
    <div className="auth-screen">
      <form className="auth-card" onSubmit={submit}>
        <div className="auth-brand"><Brand size={32} name={appName} /></div>
        <h1>{t('auth.login')}</h1>
        <ErrorNote error={ssoError} />
        {sso && <SsoButton name={sso.display_name ?? 'SSO'} primary />}
        {sso && passwordVisible && <div className="sso-divider">{t('sso.or')}</div>}
        {passwordVisible && (
          <>
            <Field label={t('auth.loginField')}>
              <input className="input" autoFocus={!sso} autoComplete="username" value={login} onChange={(e) => setLogin(e.target.value)} required />
            </Field>
            <Field label={t('auth.password')}>
              <input className="input" type="password" autoComplete="current-password" value={password} onChange={(e) => setPassword(e.target.value)} required />
            </Field>
            <ErrorNote error={error} />
            <button className={`btn btn-block ${sso ? '' : 'btn-primary'}`} disabled={busy}>{t('auth.login')}</button>
          </>
        )}
        {!passwordAllowed && !showPassword && (
          <>
            <p className="sso-note">{t('sso.passwordHidden')}</p>
            <button type="button" className="link-btn sso-toggle" onClick={() => setShowPassword(true)}>{t('sso.passwordToggle')}</button>
          </>
        )}
      </form>
    </div>
  )
}

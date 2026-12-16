import { useEffect, useState } from 'react'
import { login as signIn } from '../../api'
import { LangSwitch } from '../../components/layout/LangSwitch'
import { SourceLink } from '../../components/layout/SourceLink'
import { ErrorNote, Field } from '../../components/ui'
import { SsoButton, useOidcConfig, useSsoError } from '../../features/oidc/Sso'
import { AuthFrame, ForgotPassword } from '../../features/account/AccountPages'
import { Brand } from '../../features/theme/Brand'
import { useInvalidate, useSubmit } from '../../hooks'
import { useT } from '../../i18n'

export default function LoginPage({ appName }: { appName: string }) {
  const t = useT()
  const invalidate = useInvalidate()
  const oidc = useOidcConfig()
  const ssoError = useSsoError()
  const { busy, error, submit } = useSubmit()
  const [login, setLogin] = useState('')
  const [password, setPassword] = useState('')
  const [showPassword, setShowPassword] = useState(false)
  // "Request a new link" on an expired invitation lands here with ?forgot=1
  const [forgot, setForgot] = useState(() => new URLSearchParams(window.location.search).has('forgot'))
  useEffect(() => {
    if (new URLSearchParams(window.location.search).has('forgot')) window.history.replaceState(window.history.state, '', window.location.pathname)
  }, [])

  const sso = oidc.data?.enabled ? oidc.data : null
  // Password login is either fully available, or (SSO-only mode) hidden behind a break-glass toggle for admins.
  const passwordAllowed = oidc.data?.password_login ?? true
  const passwordVisible = passwordAllowed || showPassword

  const onSubmit = (e: React.FormEvent) => {
    e.preventDefault()
    submit(async () => {
      await signIn(login, password)
      await invalidate.me()
    })
  }

  // "Forgot password?" only where it can send the link (e-mail is set up)
  const canReset = oidc.data?.password_reset ?? false

  if (forgot && canReset) {
    return <AuthFrame appName={appName}><ForgotPassword onBack={() => setForgot(false)} /></AuthFrame>
  }

  return (
    <div className="auth-screen">
      <form className="auth-card" onSubmit={onSubmit}>
        <div className="auth-brand"><Brand size={32} name={appName} /></div>
        <h1>{t('auth.login')}</h1>
        <ErrorNote error={ssoError} />
        {sso && <SsoButton name={sso.display_name ?? 'SSO'} primary />}
        {sso && passwordVisible && <div className="sso-divider">{t('sso.or')}</div>}
        {passwordVisible && (
          <>
            <Field label={t('auth.loginField')}>
              <input className="input" autoFocus={!sso} autoComplete="username" autoCapitalize="none" autoCorrect="off" spellCheck={false} enterKeyHint="next" value={login} onChange={(e) => setLogin(e.target.value)} required />
            </Field>
            <Field label={t('auth.password')}>
              <input className="input" type="password" autoComplete="current-password" enterKeyHint="go" value={password} onChange={(e) => setPassword(e.target.value)} required />
            </Field>
            <ErrorNote error={error} />
            <button className={`btn btn-block ${sso ? '' : 'btn-primary'}`} disabled={busy}>{t('auth.login')}</button>
            {canReset && <button type="button" className="link-btn auth-forgot" onClick={() => setForgot(true)}>{t('auth.forgot')}</button>}
          </>
        )}
        {!passwordAllowed && !showPassword && (
          <>
            <p className="sso-note">{t('sso.passwordHidden')}</p>
            <button type="button" className="link-btn sso-toggle" onClick={() => setShowPassword(true)}>{t('sso.passwordToggle')}</button>
          </>
        )}
      </form>
      <div className="auth-foot">
        <SourceLink />
        <LangSwitch signedIn={false} />
      </div>
    </div>
  )
}

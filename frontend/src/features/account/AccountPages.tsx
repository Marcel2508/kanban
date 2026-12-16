import { useEffect, useState, type ReactNode } from 'react'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { useLocation, useNavigate } from 'react-router'
import { changePassword, logout, qk } from '../../api'
import { ApiError } from '../../api/client'
import { LangSwitch } from '../../components/layout/LangSwitch'
import { SourceLink } from '../../components/layout/SourceLink'
import { ErrorNote, Field, PasswordField, Spinner } from '../../components/ui'
import { useInvalidate, useSubmit } from '../../hooks'
import { errorText, useT } from '../../i18n'
import { Brand } from '../theme/Brand'
import { useOidcConfig } from '../oidc/Sso'
import { checkPasswordToken, forgotPassword, setPasswordWithToken } from './api'

/** Frame of the signed-out pages (sign-in, forgot password, set password) and the forced password change. */
export function AuthFrame({ appName, children, signedIn = false }: { appName: string; children: ReactNode; signedIn?: boolean }) {
  return (
    <div className="auth-screen">
      <div className="auth-card">
        <div className="auth-brand"><Brand size={32} name={appName} /></div>
        {children}
      </div>
      <div className="auth-foot">
        <SourceLink />
        <LangSwitch signedIn={signedIn} />
      </div>
    </div>
  )
}

/** "Forgot password?" on the sign-in page: asks for the address and sends a reset link. */
export function ForgotPassword({ onBack }: { onBack: () => void }) {
  const t = useT()
  const { busy, error, submit } = useSubmit()
  const [email, setEmail] = useState('')
  const [sent, setSent] = useState('')
  if (sent) {
    return (
      <>
        <h1>{t('auth.forgotTitle')}</h1>
        <p role="status">{t('auth.forgotSent', { email: sent })}</p>
        <button type="button" className="btn btn-block" onClick={onBack}>{t('auth.backToLogin')}</button>
      </>
    )
  }
  return (
    <form className="stack" onSubmit={async (e) => {
      e.preventDefault()
      if (await submit(() => forgotPassword(email))) setSent(email)
    }}>
      <h1>{t('auth.forgotTitle')}</h1>
      <p className="muted">{t('auth.forgotIntro')}</p>
      <Field label={t('auth.email')}>
        <input className="input" type="email" autoComplete="email" autoFocus required value={email} onChange={(e) => setEmail(e.target.value)} />
      </Field>
      <ErrorNote error={error} />
      <button className="btn btn-primary btn-block" disabled={busy}>{t('auth.sendLink')}</button>
      <button type="button" className="link-btn auth-forgot" onClick={onBack}>{t('auth.backToLogin')}</button>
    </form>
  )
}

/**
 * /set-password?token=…: the invitation or reset link. The token moves from the address into the
 * history entry's state right away (so it isn't in the address any more, but a reload still works);
 * choosing the password signs the user in.
 */
export function SetPasswordPage({ appName }: { appName: string }) {
  const t = useT()
  const navigate = useNavigate()
  const location = useLocation()
  const qc = useQueryClient()
  const invalidate = useInvalidate()
  const [token] = useState(() => new URLSearchParams(location.search).get('token') ?? (location.state as { token?: string } | null)?.token ?? '')
  useEffect(() => {
    if (location.search) navigate('/set-password', { replace: true, state: { token } })
  }, [location.search, navigate, token])
  const info = useQuery({ queryKey: qk.passwordToken(token), queryFn: () => checkPasswordToken(token), retry: false, enabled: !!token })
  const { busy, error, setError, submit } = useSubmit()
  const [pw, setPw] = useState({ a: '', b: '' })
  // without e-mail nobody can request a link: whoever sent it makes a new one
  const canReset = useOidcConfig().data?.password_reset ?? false

  if (token && info.isLoading) return <AuthFrame appName={appName}><div className="center"><Spinner /></div></AuthFrame>
  const invalid = !token || (info.error instanceof ApiError && info.error.code === 'token_invalid')
  if (info.isError && !invalid) {
    return (
      <AuthFrame appName={appName}>
        <h1>{t('auth.setPassword')}</h1>
        <ErrorNote error={errorText(t, info.error)} />
      </AuthFrame>
    )
  }
  if (invalid || !info.data) {
    return (
      <AuthFrame appName={appName}>
        <h1>{t('auth.setPassword')}</h1>
        <p className="error-note" role="alert">{t('auth.linkInvalid')}</p>
        {canReset
          ? <button type="button" className="btn btn-block" onClick={() => navigate('/?forgot=1', { replace: true })}>{t('auth.requestNew')}</button>
          : <p className="muted">{t('auth.askForLink')}</p>}
      </AuthFrame>
    )
  }
  const d = info.data
  const save = async (e: React.FormEvent) => {
    e.preventDefault()
    if (pw.a !== pw.b) {
      setError(t('auth.mismatch'))
      return
    }
    if (!(await submit(() => setPasswordWithToken(token, pw.a)))) return
    // signed in now: nothing of an earlier session in this tab stays cached
    qc.removeQueries({ predicate: (q) => q.queryKey[0] !== qk.me[0] })
    await invalidate.me()
    navigate('/', { replace: true })
  }
  return (
    <AuthFrame appName={appName}>
      <form className="stack" onSubmit={save}>
        <h1>{d.purpose === 'invite' ? t('auth.welcome', { name: d.name }) : t('auth.forgotTitle')}</h1>
        <p className="muted">{d.purpose === 'invite' ? t('auth.inviteIntro', { email: d.email }) : t('auth.resetIntro', { email: d.email })}</p>
        <input type="email" autoComplete="username" value={d.email} readOnly hidden />
        <Field label={t('auth.newPassword')} hint={t('user.passwordHint')}>
          <input className="input" type="password" autoComplete="new-password" minLength={8} autoFocus required value={pw.a} onChange={(e) => setPw({ ...pw, a: e.target.value })} />
        </Field>
        <Field label={t('auth.repeatPassword')}>
          <input className="input" type="password" autoComplete="new-password" minLength={8} required value={pw.b} onChange={(e) => setPw({ ...pw, b: e.target.value })} />
        </Field>
        <ErrorNote error={error} />
        <button className="btn btn-primary btn-block" disabled={busy}>{t('auth.setPassword')}</button>
      </form>
    </AuthFrame>
  )
}

/**
 * Shown instead of the app while the password is one an admin set (must_change_password): the
 * server answers nothing else until a new one is chosen. The temporary password is not asked again.
 */
export function ChangePasswordPage({ appName, username }: { appName: string; username: string }) {
  const t = useT()
  const qc = useQueryClient()
  const invalidate = useInvalidate()
  const { busy, error, setError, submit } = useSubmit()
  const [pw, setPw] = useState({ a: '', b: '' })
  const save = async (e: React.FormEvent) => {
    e.preventDefault()
    if (pw.a !== pw.b) {
      setError(t('auth.mismatch'))
      return
    }
    if (await submit(() => changePassword('', pw.a))) await invalidate.me()
  }
  const signOut = async () => {
    await logout().catch(() => {})
    qc.clear()
    window.location.href = '/'
  }
  return (
    <AuthFrame appName={appName} signedIn>
      <form className="stack" onSubmit={save}>
        <h1>{t('auth.mustChangeTitle')}</h1>
        <p className="muted">{t('auth.mustChangeIntro')}</p>
        <input type="text" autoComplete="username" value={username} readOnly hidden />
        <PasswordField label={t('auth.newPassword')} hint={t('user.passwordHint')} autoComplete="new-password" minLength={8} autoFocus required value={pw.a} onChange={(e) => setPw({ ...pw, a: e.target.value })} />
        <PasswordField label={t('auth.repeatPassword')} autoComplete="new-password" minLength={8} required value={pw.b} onChange={(e) => setPw({ ...pw, b: e.target.value })} />
        <ErrorNote error={error} />
        <button className="btn btn-primary btn-block" disabled={busy}>{t('app.save')}</button>
        <button type="button" className="link-btn auth-forgot" onClick={signOut}>{t('auth.logout')}</button>
      </form>
    </AuthFrame>
  )
}

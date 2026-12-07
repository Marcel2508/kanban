import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { LangSwitch } from '../../components/layout/LangSwitch'
import { SourceLink } from '../../components/layout/SourceLink'
import { ErrorNote, Field, Spinner } from '../../components/ui'
import { useInvalidate, useSubmit } from '../../hooks'
import { useT } from '../../i18n'
import { Brand } from '../theme/Brand'
import { checkPasswordToken, forgotPassword, setPasswordWithToken } from './api'

/** Frame of the signed-out account pages (like the login page). */
function AuthFrame({ appName, children }: { appName: string; children: React.ReactNode }) {
  return (
    <div className="auth-screen">
      <div className="auth-card">
        <div className="auth-brand"><Brand size={32} name={appName} /></div>
        {children}
      </div>
      <div className="auth-foot">
        <SourceLink />
        <LangSwitch signedIn={false} />
      </div>
    </div>
  )
}

/** "Forgot password?" on the login page: asks for the address and sends a reset link. */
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
      <button type="button" className="link-btn" onClick={onBack}>{t('auth.backToLogin')}</button>
    </form>
  )
}

/** /set-password?token=…: the invitation or reset link. Choosing the password signs the user in. */
export function SetPasswordPage({ appName }: { appName: string }) {
  const t = useT()
  const invalidate = useInvalidate()
  const token = new URLSearchParams(window.location.search).get('token') ?? ''
  const info = useQuery({ queryKey: ['password-token', token], queryFn: () => checkPasswordToken(token), retry: false, enabled: !!token })
  const { busy, error, setError, submit } = useSubmit()
  const [pw, setPw] = useState({ a: '', b: '' })

  const toLogin = () => { window.location.href = '/' }
  if (token && info.isLoading) return <AuthFrame appName={appName}><div className="center"><Spinner /></div></AuthFrame>
  if (!token || info.isError || !info.data) {
    return (
      <AuthFrame appName={appName}>
        <h1>{t('auth.setPassword')}</h1>
        <p className="error-note" role="alert">{t('auth.linkInvalid')}</p>
        <button type="button" className="btn btn-block" onClick={toLogin}>{t('auth.requestNew')}</button>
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
    if (await submit(() => setPasswordWithToken(token, pw.a))) {
      // signed in now: leave the link (and its token) behind
      window.history.replaceState(null, '', '/')
      await invalidate.me()
    }
  }
  return (
    <AuthFrame appName={appName}>
      <form className="stack" onSubmit={save}>
        <h1>{d.purpose === 'invite' ? t('auth.welcome', { name: d.name }) : t('auth.forgotTitle')}</h1>
        <p className="muted">
          {d.purpose === 'invite'
            ? t('auth.inviteIntro', { email: d.email, customer: d.customer ? ` (${d.customer})` : '' })
            : t('auth.resetIntro', { email: d.email })}
        </p>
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

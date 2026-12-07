import { useState } from 'react'
import { changePassword } from '../api'
import { ErrorNote, Field, toast } from './ui'
import { useMeData, useSubmit } from '../hooks'
import { useT } from '../i18n'

/** Password change; SSO-only accounts (no local password) just see a hint. */
export function PasswordSection() {
  const t = useT()
  const me = useMeData()
  const { error, submit } = useSubmit()
  const [pw, setPw] = useState({ current: '', next: '' })

  if (me.user.has_password === false) {
    return (
      <section className="card-section">
        <h2>{t('user.password')}</h2>
        <p className="muted">{t('sso.profileHint')}</p>
      </section>
    )
  }

  const save = async (e: React.FormEvent) => {
    e.preventDefault()
    if (!(await submit(() => changePassword(pw.current, pw.next)))) return
    setPw({ current: '', next: '' })
    toast(t('user.passwordChanged'))
  }

  return (
    <section className="card-section">
      <h2>{t('user.password')}</h2>
      <form className="stack" onSubmit={save}>
        <div className="grid2">
          <Field label={t('user.currentPassword')}><input className="input" type="password" autoComplete="current-password" value={pw.current} onChange={(e) => setPw({ ...pw, current: e.target.value })} required /></Field>
          <Field label={t('user.newPassword')} hint={t('user.passwordHint')}><input className="input" type="password" autoComplete="new-password" minLength={8} value={pw.next} onChange={(e) => setPw({ ...pw, next: e.target.value })} required /></Field>
        </div>
        <ErrorNote error={error} />
        <div className="row-end"><button className="btn">{t('app.save')}</button></div>
      </form>
    </section>
  )
}

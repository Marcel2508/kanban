import { useState } from 'react'
import { useQueryClient } from '@tanstack/react-query'
import { post } from '../api'
import { browserLang, errorText, useT } from '../i18n'
import { ErrorNote, Field } from '../components/ui'
import { Brand } from '../features/theme/Brand'

export default function Setup({ appName, tokenRequired = false }: { appName: string; tokenRequired?: boolean }) {
  const t = useT()
  const qc = useQueryClient()
  const [f, setF] = useState({ name: '', username: '', email: '', password: '', project_name: '', project_key: '', setup_token: '' })
  const [keyTouched, setKeyTouched] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const [busy, setBusy] = useState(false)
  const set = (k: keyof typeof f) => (e: React.ChangeEvent<HTMLInputElement>) => setF({ ...f, [k]: e.target.value })

  const submit = async (e: React.FormEvent) => {
    e.preventDefault()
    setBusy(true)
    setError(null)
    try {
      await post('/setup', { ...f, lang: browserLang(), app_url: window.location.origin })
      await qc.invalidateQueries({ queryKey: ['me'] })
    } catch (err) {
      setError(errorText(t, err))
    } finally {
      setBusy(false)
    }
  }

  return (
    <div className="auth-screen">
      <form className="auth-card auth-card-wide" onSubmit={submit}>
        <div className="auth-brand"><Brand size={32} name={appName} /></div>
        <h1>{t('auth.setupTitle')}</h1>
        <p className="muted">{t('auth.setupIntro')}</p>
        {tokenRequired && (
          <Field label={t('auth.setupToken')} hint={t('auth.setupTokenHint')}>
            <input className="input mono" type="password" autoComplete="off" value={f.setup_token} onChange={set('setup_token')} required />
          </Field>
        )}
        <h3>{t('auth.setupAdmin')}</h3>
        <div className="grid2">
          <Field label={t('user.name')}><input className="input" autoFocus value={f.name} onChange={set('name')} required /></Field>
          <Field label={t('user.username')}><input className="input" value={f.username} onChange={set('username')} required pattern="[a-zA-Z0-9_.\-]{2,32}" /></Field>
        </div>
        <Field label={t('user.email')}><input className="input" type="email" value={f.email} onChange={set('email')} required /></Field>
        <Field label={t('user.password')} hint={t('user.passwordHint')}><input className="input" type="password" autoComplete="new-password" minLength={8} value={f.password} onChange={set('password')} required /></Field>
        <h3>{t('auth.setupProject')}</h3>
        <div className="grid2">
          <Field label={t('settings.projectName')}>
            <input className="input" value={f.project_name} onChange={(e) => {
              const name = e.target.value
              setF({ ...f, project_name: name, project_key: keyTouched ? f.project_key : suggestKey(name) })
            }} />
          </Field>
          <Field label={t('settings.projectKey')}>
            <input className="input mono" value={f.project_key} onChange={(e) => { setKeyTouched(true); setF({ ...f, project_key: e.target.value.toUpperCase() }) }} maxLength={10} />
          </Field>
        </div>
        <ErrorNote error={error} />
        <button className="btn btn-primary btn-block" disabled={busy}>{t('auth.setupDone')}</button>
      </form>
    </div>
  )
}

export function suggestKey(name: string) {
  const clean = name.normalize('NFD').replace(/[^\p{L}\p{N}\s]/gu, '').replace(/[̀-ͯ]/g, '').trim().toUpperCase()
  const words = clean.split(/\s+/).filter(Boolean)
  let key = words.length > 1 ? words.map((w) => w[0]).join('') : (words[0] ?? '').slice(0, 4)
  key = key.replace(/[^A-Z0-9]/g, '')
  if (key.length < 2) key = (clean.replace(/[^A-Z0-9]/g, '') + 'XX').slice(0, 2)
  if (!/^[A-Z]/.test(key)) key = 'P' + key
  return key.slice(0, 10)
}

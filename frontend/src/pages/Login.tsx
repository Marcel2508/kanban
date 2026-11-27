import { useState } from 'react'
import { useQueryClient } from '@tanstack/react-query'
import { post } from '../api'
import { errorText, useT } from '../i18n'
import { ErrorNote, Field } from '../components/ui'

export default function Login({ appName }: { appName: string }) {
  const t = useT()
  const qc = useQueryClient()
  const [login, setLogin] = useState('')
  const [password, setPassword] = useState('')
  const [error, setError] = useState<string | null>(null)
  const [busy, setBusy] = useState(false)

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
        <div className="auth-brand"><img src="/favicon.svg" alt="" width={32} height={32} /><span>{appName}</span></div>
        <h1>{t('auth.login')}</h1>
        <Field label={t('auth.loginField')}>
          <input className="input" autoFocus autoComplete="username" value={login} onChange={(e) => setLogin(e.target.value)} required />
        </Field>
        <Field label={t('auth.password')}>
          <input className="input" type="password" autoComplete="current-password" value={password} onChange={(e) => setPassword(e.target.value)} required />
        </Field>
        <ErrorNote error={error} />
        <button className="btn btn-primary btn-block" disabled={busy}>{t('auth.login')}</button>
      </form>
    </div>
  )
}

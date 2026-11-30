import { useState } from 'react'
import { completeSetup, type SetupRequest } from '../../api'
import { LangSwitch } from '../../components/layout/LangSwitch'
import { SourceLink } from '../../components/layout/SourceLink'
import { ErrorNote, Field } from '../../components/ui'
import { Brand } from '../../features/theme/Brand'
import { useInvalidate, useSubmit } from '../../hooks'
import { deviceLang, useT } from '../../i18n'
import { suggestKey } from '../../lib/projectKey'

type SetupForm = Omit<SetupRequest, 'lang' | 'app_url'>

/** First-run setup: creates the administrator and optionally the first project. */
export default function SetupPage({ appName, tokenRequired = false }: { appName: string; tokenRequired?: boolean }) {
  const t = useT()
  const invalidate = useInvalidate()
  const { busy, error, submit } = useSubmit()
  const [f, setF] = useState<SetupForm>({ name: '', username: '', email: '', password: '', project_name: '', project_key: '', setup_token: '' })
  const [keyTouched, setKeyTouched] = useState(false)
  const set = (k: keyof SetupForm) => (e: React.ChangeEvent<HTMLInputElement>) => setF({ ...f, [k]: e.target.value })

  const onSubmit = (e: React.FormEvent) => {
    e.preventDefault()
    submit(async () => {
      await completeSetup({ ...f, lang: deviceLang(), app_url: window.location.origin })
      await invalidate.me()
    })
  }

  return (
    <div className="auth-screen">
      <form className="auth-card auth-card-wide" onSubmit={onSubmit}>
        <div className="auth-brand"><Brand size={32} name={appName} /></div>
        <h1>{t('auth.setupTitle')}</h1>
        <p className="muted">{t('auth.setupIntro')}</p>
        {tokenRequired && (
          <Field label={t('auth.setupToken')} hint={t('auth.setupTokenHint')}>
            <input className="input mono" type="password" autoComplete="off" autoCapitalize="none" autoCorrect="off" spellCheck={false} value={f.setup_token} onChange={set('setup_token')} required />
          </Field>
        )}
        <h3>{t('auth.setupAdmin')}</h3>
        <div className="grid2">
          <Field label={t('user.name')}><input className="input" autoFocus value={f.name} onChange={set('name')} required /></Field>
          <Field label={t('user.username')}><input className="input" autoComplete="username" autoCapitalize="none" autoCorrect="off" spellCheck={false} value={f.username} onChange={set('username')} required pattern="[a-zA-Z0-9_.\-]{2,32}" /></Field>
        </div>
        <Field label={t('user.email')}><input className="input" type="email" autoComplete="email" autoCapitalize="none" autoCorrect="off" spellCheck={false} value={f.email} onChange={set('email')} required /></Field>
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
      <div className="auth-foot">
        <SourceLink />
        <LangSwitch signedIn={false} />
      </div>
    </div>
  )
}

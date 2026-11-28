import { useState } from 'react'
import { changePassword, updateMe, type Lang } from '../../api'
import { Select } from '../../components/Picker'
import { Avatar, ErrorNote, Field, toast, Toggle } from '../../components/ui'
import { useInvalidate, useMeData, useSubmit } from '../../hooks'
import { useT } from '../../i18n'
import { projectBadge } from '../../lib/format'
import { ColorModeSwitch } from '../../features/theme/ColorModeSwitch'
import { DEFAULT_DONE_DAYS } from '../board/useBoardColumns'
import { ApiTokens } from './ApiTokens'

/** Choices for how long finished issues stay in the done lane (plus 0 = all). */
const DONE_DAY_CHOICES = [3, 7, 14, 30, 90]

export default function ProfilePage() {
  const me = useMeData()
  return (
    <div className="page page-narrow">
      <header className="page-head">
        <div className="row-gap">
          <Avatar id={me.user.id} name={me.user.name} size={44} />
          <div>
            <h1>{me.user.name}</h1>
            <div className="muted">@{me.user.username} · {me.user.email}</div>
          </div>
        </div>
      </header>
      <ProfileForm />
      <PasswordSection />
      <ApiTokens />
    </div>
  )
}

function ProfileForm() {
  const t = useT()
  const me = useMeData()
  const invalidate = useInvalidate()
  const { error, submit } = useSubmit()
  const [f, setF] = useState({
    name: me.user.name,
    lang: me.user.lang,
    notify_email: me.user.notify_email,
    done_days: String(me.user.done_days ?? DEFAULT_DONE_DAYS),
    default_project_id: me.user.default_project_id ? String(me.user.default_project_id) : '',
  })

  const save = async (e: React.FormEvent) => {
    e.preventDefault()
    const ok = await submit(async () => {
      await updateMe({
        name: f.name,
        lang: f.lang,
        notify_email: f.notify_email,
        done_days: Number(f.done_days),
        ...(f.default_project_id ? { default_project_id: Number(f.default_project_id) } : { clear_default_project: true }),
      })
      await invalidate.me()
    })
    if (ok) toast(t('app.saved'))
  }

  return (
    <section className="card-section">
      <h2>{t('nav.profile')}</h2>
      <form className="stack" onSubmit={save}>
        <div className="grid2">
          <Field label={t('user.name')}><input className="input" value={f.name} onChange={(e) => setF({ ...f, name: e.target.value })} required /></Field>
          <Field label={t('user.lang')}>
            <Select ariaLabel={t('user.lang')} value={f.lang} onChange={(v) => setF({ ...f, lang: v as Lang })} options={[{ value: 'de', label: 'Deutsch' }, { value: 'en', label: 'English' }]} />
          </Field>
        </div>
        <Field label={t('user.defaultProject')} hint={t('user.defaultProjectHint')}>
          <Select
            ariaLabel={t('user.defaultProject')}
            value={f.default_project_id}
            onChange={(v) => setF({ ...f, default_project_id: v })}
            options={[
              { value: '', label: t('user.firstVisible') },
              ...me.projects.map((p) => ({ value: String(p.id), label: p.name, hint: p.key, icon: <span className="project-badge project-badge-sm">{projectBadge(p.key)}</span> })),
            ]}
          />
        </Field>
        <Field label={t('user.doneDays')} hint={t('user.doneDaysHint')}>
          <Select
            ariaLabel={t('user.doneDays')}
            value={f.done_days}
            onChange={(v) => setF({ ...f, done_days: v })}
            options={[
              // a value set via the API that is not one of the choices stays selectable
              ...[...new Set([...DONE_DAY_CHOICES, Number(f.done_days)])].filter((n) => n > 0).sort((a, b) => a - b)
                .map((n) => ({ value: String(n), label: t('user.doneDaysN', { n }) })),
              { value: '0', label: t('user.doneDaysAll') },
            ]}
          />
        </Field>
        {/* not a <label>: a click on the caption must not pick the first option; applies immediately, per device */}
        <div className="field" role="group" aria-labelledby="color-mode-label">
          <span className="field-label" id="color-mode-label">{t('mode.label')}</span>
          <div><ColorModeSwitch labels /></div>
          <span className="field-hint">{t('mode.hint')}</span>
        </div>
        <Toggle checked={f.notify_email} onChange={(notify_email) => setF({ ...f, notify_email })} title={t('user.notify')} hint={t('user.notifyHint')} />
        <ErrorNote error={error} />
        <div className="row-end"><button className="btn btn-primary">{t('app.save')}</button></div>
      </form>
    </section>
  )
}

/** Password change; SSO-only accounts (no local password) just see a hint. */
function PasswordSection() {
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

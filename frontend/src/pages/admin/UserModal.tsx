import { useEffect, useState } from 'react'
import {
  createUser, deleteUser, passwordResetLink, removeMember, setMemberRole, updateUser,
  type Lang, type Project, type Role, type User, type UserAccess, type UserFields,
} from '../../api'
import { confirmDialog } from '../../components/Dialog'
import { Select } from '../../components/Picker'
import { CopyField, ErrorNote, Field, Modal, PasswordField, Segmented, toast } from '../../components/ui'
import { useOidcConfig } from '../../features/oidc/Sso'
import { resendInvite } from '../../features/support/api'
import { useInvalidate, useMeData, useProjects, useRun, useSubmit, useUserProjects } from '../../hooks'
import { useT } from '../../i18n'
import { ROLES } from '../../lib/roles'
import { isCoarsePointer } from '../../lib/viewport'

type TextField = 'name' | 'username' | 'email' | 'password'

/** A link the admin passes on: invitation or password reset. */
interface SentLink { title: string; name: string; email: string; url: string; mailed: boolean; hint: string }

/** Create or edit a user, including per-project access. */
export function UserModal({ user, onClose }: { user: User | null; onClose: () => void }) {
  const t = useT()
  const me = useMeData()
  const oidc = useOidcConfig().data
  const run = useRun()
  const invalidate = useInvalidate()
  const { error, submit } = useSubmit()
  const projects = useProjects()
  const access = useUserProjects(user?.customer_id ? undefined : user?.id)
  const [f, setF] = useState<UserFields & { password: string }>({
    name: user?.name ?? '',
    username: user?.username ?? '',
    email: user?.email ?? '',
    password: '',
    lang: user?.lang ?? me.user.lang,
    is_admin: user?.is_admin ?? false,
    is_active: user?.is_active ?? true,
  })
  const [mustChange, setMustChange] = useState(true)
  const [link, setLink] = useState<SentLink | null>(null)
  // project_id → role | '' (only used when creating)
  const [newAccess, setNewAccess] = useState<Record<number, Role | ''>>({})
  const set = (k: TextField) => (e: React.ChangeEvent<HTMLInputElement>) => setF({ ...f, [k]: e.target.value })
  const isSelf = user?.id === me.user.id
  // customer accounts: no admin rights, no memberships (they use the portal)
  const external = !!user?.customer_id
  // While SSO is on with password sign-in limited to admins, other team accounts only use SSO.
  // accounts made ahead of the first SSO sign-in are found by e-mail: that needs linking on
  const ssoOn = !!oidc?.enabled && oidc.link_by_email !== false
  const passwordOK = f.is_admin || external || (oidc?.password_login ?? true)
  // links for an existing account: what is saved counts (the admin flag on screen isn't yet)
  const linkOK = !!user?.is_active && (user.is_admin || external || (oidc?.password_login ?? true))
  const [accessChoice, setAccess] = useState<UserAccess>('invite')
  const accessMode: UserAccess = !passwordOK ? 'sso' : accessChoice === 'sso' && !ssoOn ? 'invite' : accessChoice
  const accessOptions: { value: UserAccess; label: string }[] = [
    ...(passwordOK ? [{ value: 'invite' as const, label: t('admin.accessInvite') }, { value: 'password' as const, label: t('admin.accessPassword') }] : []),
    ...(ssoOn ? [{ value: 'sso' as const, label: t('admin.accessSso') }] : []),
  ]
  // the password field: when creating with "Set password"; when editing someone else who may use
  // one (yourself: Profile, where the current password is asked)
  const showPassword = user ? !isSelf && passwordOK : accessMode === 'password'
  const password = showPassword ? f.password : ''
  // the checkbox goes with a password the admin sets for someone else's team account
  const offerMustChange = !external && !isSelf && passwordOK && (user ? !!password : accessMode === 'password')
  // ticked again whenever it appears again
  useEffect(() => { if (offerMustChange) setMustChange(true) }, [offerMustChange])
  const [linkBusy, setLinkBusy] = useState(false)

  const done = () => {
    invalidate.users()
    invalidate.allProjects()
    if (external) invalidate.customers()
    if (isSelf) invalidate.me()
  }

  const save = async (e: React.FormEvent) => {
    e.preventDefault()
    let sent: SentLink | null = null
    const ok = await submit(async () => {
      if (user) return updateUser(user.id, { ...f, password: password || undefined, must_change_password: offerMustChange && mustChange })
      const projects = Object.entries(newAccess).flatMap(([pid, role]) => (role ? [{ project_id: Number(pid), role }] : []))
      const created = await createUser({
        ...f, access: accessMode, projects,
        password: accessMode === 'password' ? password : undefined,
        must_change_password: accessMode === 'password' && mustChange,
      })
      if (created.invite_url) {
        sent = { title: t('support.linkTitle', { name: created.name }), name: created.name, email: created.email, url: created.invite_url, mailed: !!created.mailed, hint: t('support.linkHint') }
      }
    })
    if (!ok) return
    done()
    if (user && password) toast(t('app.saved'))
    if (sent) setLink(sent)
    else onClose()
  }

  // "New link" (invited, no password yet) / "Reset password": a link for the person, shown to copy
  const sendLink = async () => {
    if (!user || linkBusy) return
    setLinkBusy(true)
    const res = await run(async (): Promise<SentLink> => {
      if (!user.has_password) {
        const inv = await resendInvite(user.id)
        return { title: t('support.linkTitle', { name: user.name }), name: user.name, email: user.email, url: inv.invite_url, mailed: inv.mailed, hint: t('support.linkHint') }
      }
      const r = await passwordResetLink(user.id)
      return { title: t('admin.resetTitle', { name: user.name }), name: user.name, email: user.email, url: r.url, mailed: r.mailed, hint: t('admin.resetHint') }
    })
    setLinkBusy(false)
    if (res.ok) setLink(res.value)
  }

  const setRole = async (p: Project, role: Role | '') => {
    if (!user) {
      setNewAccess({ ...newAccess, [p.id]: role })
      return
    }
    const res = await run(() => (role ? setMemberRole(p.key, user.id, role) : removeMember(p.key, user.id)))
    if (!res.ok) return
    access.refetch()
    invalidate.project(p.key)
  }

  const remove = async () => {
    if (!user) return
    const ok = await confirmDialog({
      title: t('admin.deleteUserTitle', { name: user.name }),
      message: t('admin.deleteUserMessage'),
      confirmLabel: t('admin.deleteUser'),
      danger: true,
    })
    if (!ok || !(await run(() => deleteUser(user.id))).ok) return
    invalidate.users()
    invalidate.allProjects()
    if (external) invalidate.customers()
    onClose()
  }

  const roleFor = (p: Project): Role | '' => {
    if (!user) return newAccess[p.id] ?? ''
    return access.data?.find((a) => a.project_id === p.id)?.role ?? ''
  }

  return (
    <Modal title={user ? t('admin.editUser') : t('admin.newUser')} onClose={onClose} width={640}>
      <form className="stack" onSubmit={save}>
        {external && <p className="muted small">{t('support.externalAccount', { customer: user?.customer_name ?? '' })}</p>}
        <div className="grid2">
          <Field label={t('user.name')}><input className="input" value={f.name} onChange={set('name')} required autoFocus={!user && !isCoarsePointer()} /></Field>
          <Field label={t('user.username')}><input className="input" autoCapitalize="none" autoCorrect="off" spellCheck={false} value={f.username} onChange={set('username')} required pattern="[a-zA-Z0-9_.\-]{2,32}" /></Field>
          <Field label={t('user.email')}><input className="input" type="email" autoCapitalize="none" autoCorrect="off" spellCheck={false} value={f.email} onChange={set('email')} required /></Field>
          <Field label={t('user.lang')}>
            <Select ariaLabel={t('user.lang')} value={f.lang} onChange={(v) => setF({ ...f, lang: v as Lang })} options={[{ value: 'de', label: 'Deutsch' }, { value: 'en', label: 'English' }]} />
          </Field>
        </div>
        {user?.sso && <p className="muted small">{t('sso.userHint')}</p>}
        {!user && accessOptions.length > 1 && (
          <div className="field">
            <span className="field-label">{t('admin.access')}</span>
            <Segmented className="user-access" ariaLabel={t('admin.access')} value={accessMode} onChange={setAccess} options={accessOptions} />
          </div>
        )}
        {!user && accessMode === 'invite' && <p className="muted small">{t('admin.accessInviteHint')}</p>}
        {!user && accessMode === 'sso' && <p className="muted small">{t('admin.accessSsoHint')}</p>}
        {!user && !accessOptions.length && <p className="muted small">{t('err.sso_link_disabled')}</p>}
        {user && !user.has_password && !user.sso && !user.sso_only && linkOK && (
          <div className="user-link-row">
            {user.invited ? <span className="badge">{t('admin.invited')}</span> : <span className="badge">{t('admin.noPassword')}</span>}
            <button type="button" className="btn btn-sm" disabled={linkBusy} onClick={sendLink}>{user.invited ? t('support.resend') : t('admin.accessInvite')}</button>
          </div>
        )}
        {showPassword && (
          <PasswordField label={user ? t('user.newPassword') : t('user.password')}
            hint={!user ? t('user.passwordHint') : <>
              {t('admin.passwordKeep')}
              {user.has_password && linkOK && <> · <button type="button" className="link-btn" disabled={linkBusy} onClick={sendLink}>{t('admin.sendResetLink')}</button></>}
            </>}
            autoComplete="new-password" minLength={8} value={f.password} onChange={set('password')} required={!user} />
        )}
        {offerMustChange && <label className="check"><input type="checkbox" checked={mustChange} onChange={(e) => setMustChange(e.target.checked)} /> {t('admin.mustChange')}</label>}
        <div className="row-gap">
          {!external && <label className="check"><input type="checkbox" checked={f.is_admin} disabled={isSelf} onChange={(e) => setF({ ...f, is_admin: e.target.checked })} /> {t('user.admin')}</label>}
          {user && <label className="check"><input type="checkbox" checked={f.is_active} disabled={isSelf} onChange={(e) => setF({ ...f, is_active: e.target.checked })} /> {t('user.active')}</label>}
        </div>

        {!external && <>
        <h3>{t('admin.userProjects')}</h3>
        {f.is_admin && <p className="muted small">{t('role.ownerHint')} ({t('user.admin')})</p>}
        <table className="table">
          <tbody>
            {(projects.data ?? []).map((p) => (
              <tr key={p.id}>
                <td><span className="issue-key">{p.key}</span> {p.name}</td>
                <td style={{ width: 200 }}>
                  <Select
                    size="sm"
                    ariaLabel={t('settings.role')}
                    value={roleFor(p)}
                    onChange={(v) => setRole(p, v as Role | '')}
                    options={[{ value: '', label: t('admin.noAccess') }, ...ROLES.map((r) => ({ value: r, label: t(`role.${r}`) }))]}
                  />
                </td>
              </tr>
            ))}
          </tbody>
        </table>
        </>}

        <ErrorNote error={error} />
        <div className="row-end">
          {user && !isSelf && <button type="button" className="btn btn-danger-ghost push-left" onClick={remove}>{t('admin.deleteUser')}</button>}
          <button type="button" className="btn" onClick={onClose}>{t('app.cancel')}</button>
          <button className="btn btn-primary">{user ? t('app.save') : t('app.create')}</button>
        </div>
      </form>
      {link && <SentLinkModal link={link} onClose={() => { setLink(null); if (!user) onClose() }} />}
    </Modal>
  )
}

/** The invitation / reset link: e-mailed when e-mail is set up, and always here to pass on yourself. */
function SentLinkModal({ link, onClose }: { link: SentLink; onClose: () => void }) {
  const t = useT()
  return (
    <Modal title={link.title} onClose={onClose}>
      <div className="stack">
        <p>{link.mailed ? t('support.linkMailed', { email: link.email }) : t('support.linkNoMail', { name: link.name })}</p>
        <CopyField value={link.url} label={t('app.copyLink')} />
        <p className="muted small">{link.hint}</p>
        <div className="row-end"><button type="button" className="btn btn-primary" autoFocus onClick={onClose}>{t('app.close')}</button></div>
      </div>
    </Modal>
  )
}

import { useState } from 'react'
import {
  createUser, deleteUser, removeMember, setMemberRole, updateUser, type Lang, type Project, type Role, type User, type UserFields,
} from '../../api'
import { confirmDialog } from '../../components/Dialog'
import { Select } from '../../components/Picker'
import { ErrorNote, Field, Modal } from '../../components/ui'
import { useInvalidate, useMeData, useProjects, useRun, useSubmit, useUserProjects } from '../../hooks'
import { useT } from '../../i18n'
import { ROLES } from '../../lib/roles'
import { isCoarsePointer } from '../../lib/viewport'

type TextField = 'name' | 'username' | 'email' | 'password'

/** Create or edit a user, including per-project access. */
export function UserModal({ user, onClose }: { user: User | null; onClose: () => void }) {
  const t = useT()
  const me = useMeData()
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
  // project_id → role | '' (only used when creating)
  const [newAccess, setNewAccess] = useState<Record<number, Role | ''>>({})
  const set = (k: TextField) => (e: React.ChangeEvent<HTMLInputElement>) => setF({ ...f, [k]: e.target.value })
  const isSelf = user?.id === me.user.id
  // customer accounts: no admin rights, no memberships (they use the portal)
  const external = !!user?.customer_id

  const save = async (e: React.FormEvent) => {
    e.preventDefault()
    const ok = await submit(() => {
      if (user) return updateUser(user.id, { ...f, password: f.password || undefined })
      const projects = Object.entries(newAccess).flatMap(([pid, role]) => (role ? [{ project_id: Number(pid), role }] : []))
      return createUser({ ...f, projects })
    })
    if (!ok) return
    invalidate.users()
    invalidate.allProjects()
    if (external) invalidate.customers()
    if (isSelf) invalidate.me()
    onClose()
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
        <Field label={user ? t('user.newPassword') : t('user.password')} hint={user ? t('admin.passwordKeep') : t('user.passwordHint')}>
          <input className="input" type="password" autoComplete="new-password" minLength={8} value={f.password} onChange={set('password')} required={!user} />
        </Field>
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
    </Modal>
  )
}

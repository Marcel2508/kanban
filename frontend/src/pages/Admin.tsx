import { useState } from 'react'
import { Link } from 'react-router'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { del, get, patch, post, put, type Project, type Role, type User } from '../api'
import { useMeData } from '../hooks'
import { errorText, useT } from '../i18n'
import { Select } from '../components/Picker'
import { Avatar, Empty, ErrorNote, Field, IconPlus, ListSkeleton, Modal, toast } from '../components/ui'
import { suggestKey } from './Setup'
import { ssoFlags } from '../features/oidc/api'
import AppearanceSettings from '../features/theme/AppearanceSettings'
import { EmailSettingsView, GeneralSettingsView, SecuritySettingsView, SsoSettingsView } from '../features/settings/AdminSettings'
import { PageTabs, SettingsSection, useTabParam, type TabDef } from '../components/Settings'
import '../features/oidc/oidc.css'

/**
 * Admin area. Tabs are registered here; each tab renders its own sections built from
 * components/Settings.tsx (SettingsSection, SettingsRow, SaveBar, SecretInput, …).
 * The active tab lives in ?tab=… so it can be linked.
 */
type AdminTab = 'users' | 'projects' | 'general' | 'email' | 'sso' | 'security' | 'appearance'

const TAB_VIEWS: Record<AdminTab, () => React.JSX.Element> = {
  users: Users,
  projects: Projects,
  general: GeneralSettingsView,
  email: EmailSettingsView,
  sso: SsoSettingsView,
  security: SecuritySettingsView,
  appearance: AppearanceSettings,
}

export default function Admin() {
  const t = useT()
  const me = useMeData()
  const tabs: TabDef<AdminTab>[] = [
    { id: 'users', label: t('admin.users') },
    { id: 'projects', label: t('admin.projects') },
    { id: 'general', label: t('cfg.tab.general') },
    { id: 'email', label: t('cfg.tab.email') },
    { id: 'sso', label: t('cfg.tab.sso') },
    { id: 'security', label: t('cfg.tab.security') },
    { id: 'appearance', label: t('admin.appearance') },
  ]
  const [tab, setTab] = useTabParam(tabs)
  if (!me.user.is_admin) return <div className="page"><Empty>{t('err.forbidden')}</Empty></div>
  const View = TAB_VIEWS[tab]
  return (
    <div className="page page-narrow">
      <header className="page-head"><div className="page-head-main"><h1>{t('nav.admin')}</h1></div></header>
      <PageTabs tabs={tabs} current={tab} onChange={setTab} />
      <View />
    </div>
  )
}

function Users() {
  const t = useT()
  const users = useQuery({ queryKey: ['users'], queryFn: () => get<User[]>('/users') })
  const [editing, setEditing] = useState<User | 'new' | null>(null)
  if (!users.data) return <ListSkeleton />
  return (
    <SettingsSection
      title={t('admin.users')}
      description={t('admin.usersDesc')}
      actions={<button className="btn btn-primary btn-sm" onClick={() => setEditing('new')}><IconPlus /> {t('admin.newUser')}</button>}
    >
      <table className="table table-click">
        <tbody>
          {users.data.map((u) => (
            <tr key={u.id} className={u.is_active ? '' : 'inactive'} onClick={() => setEditing(u)}>
              <td className="cell-user"><Avatar id={u.id} name={u.name} size={28} /><div><div>{u.name}</div><div className="muted small">@{u.username}</div></div></td>
              <td className="muted">{u.email}</td>
              <td>
                {u.is_admin && <span className="badge badge-active">{t('user.admin')}</span>}{' '}
                {!u.is_active && <span className="badge">{t('user.inactive')}</span>}{' '}
                {ssoFlags(u).sso && <span className="badge badge-sso" title={t('sso.badgeTitle')}>{t('sso.badge')}</span>}
              </td>
            </tr>
          ))}
        </tbody>
      </table>
      {editing && <UserModal user={editing === 'new' ? null : editing} onClose={() => setEditing(null)} />}
    </SettingsSection>
  )
}

const ROLES: Role[] = ['owner', 'member', 'viewer']

function UserModal({ user, onClose }: { user: User | null; onClose: () => void }) {
  const t = useT()
  const me = useMeData()
  const qc = useQueryClient()
  const projects = useQuery({ queryKey: ['projects'], queryFn: () => get<Project[]>('/projects') })
  const access = useQuery({
    queryKey: ['userProjects', user?.id],
    queryFn: () => get<{ project_id: number; role: Role }[]>(`/users/${user!.id}/projects`),
    enabled: !!user,
  })
  const [f, setF] = useState({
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
  const [error, setError] = useState<string | null>(null)
  const set = (k: 'name' | 'username' | 'email' | 'password') => (e: React.ChangeEvent<HTMLInputElement>) => setF({ ...f, [k]: e.target.value })

  const submit = async (e: React.FormEvent) => {
    e.preventDefault()
    setError(null)
    try {
      if (user) {
        await patch(`/users/${user.id}`, { ...f, password: f.password || undefined })
      } else {
        await post('/users', {
          ...f,
          projects: Object.entries(newAccess).filter(([, r]) => r).map(([pid, role]) => ({ project_id: Number(pid), role })),
        })
      }
      qc.invalidateQueries({ queryKey: ['users'] })
      qc.invalidateQueries({ queryKey: ['project'] })
      if (user?.id === me.user.id) qc.invalidateQueries({ queryKey: ['me'] })
      onClose()
    } catch (err) {
      setError(errorText(t, err))
    }
  }

  const setRole = async (p: Project, role: Role | '') => {
    if (!user) {
      setNewAccess({ ...newAccess, [p.id]: role })
      return
    }
    try {
      if (role) await put(`/projects/${p.key}/members/${user.id}`, { role })
      else await del(`/projects/${p.key}/members/${user.id}`)
      access.refetch()
      qc.invalidateQueries({ queryKey: ['project', p.key] })
    } catch (err) {
      toast(errorText(t, err), 'err')
    }
  }

  const roleFor = (p: Project): Role | '' => {
    if (!user) return newAccess[p.id] ?? ''
    return access.data?.find((a) => a.project_id === p.id)?.role ?? ''
  }

  return (
    <Modal title={user ? t('admin.editUser') : t('admin.newUser')} onClose={onClose} width={640}>
      <form className="stack" onSubmit={submit}>
        <div className="grid2">
          <Field label={t('user.name')}><input className="input" value={f.name} onChange={set('name')} required autoFocus /></Field>
          <Field label={t('user.username')}><input className="input" value={f.username} onChange={set('username')} required pattern="[a-zA-Z0-9_.\-]{2,32}" /></Field>
          <Field label={t('user.email')}><input className="input" type="email" value={f.email} onChange={set('email')} required /></Field>
          <Field label={t('user.lang')}>
            <Select ariaLabel={t('user.lang')} value={f.lang} onChange={(v) => setF({ ...f, lang: v as 'de' | 'en' })} options={[{ value: 'de', label: 'Deutsch' }, { value: 'en', label: 'English' }]} />
          </Field>
        </div>
        {user && ssoFlags(user).sso && <p className="muted small">{t('sso.userHint')}</p>}
        <Field label={user ? t('user.newPassword') : t('user.password')} hint={user ? t('admin.passwordKeep') : t('user.passwordHint')}>
          <input className="input" type="password" autoComplete="new-password" minLength={8} value={f.password} onChange={set('password')} required={!user} />
        </Field>
        <div className="row-gap">
          <label className="check"><input type="checkbox" checked={f.is_admin} disabled={user?.id === me.user.id} onChange={(e) => setF({ ...f, is_admin: e.target.checked })} /> {t('user.admin')}</label>
          {user && <label className="check"><input type="checkbox" checked={f.is_active} disabled={user.id === me.user.id} onChange={(e) => setF({ ...f, is_active: e.target.checked })} /> {t('user.active')}</label>}
        </div>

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

        <ErrorNote error={error} />
        <div className="row-end">
          <button type="button" className="btn" onClick={onClose}>{t('app.cancel')}</button>
          <button className="btn btn-primary">{user ? t('app.save') : t('app.create')}</button>
        </div>
      </form>
    </Modal>
  )
}

function Projects() {
  const t = useT()
  const projects = useQuery({ queryKey: ['projects'], queryFn: () => get<Project[]>('/projects') })
  const [creating, setCreating] = useState(false)
  if (!projects.data) return <ListSkeleton />
  return (
    <SettingsSection
      title={t('admin.projects')}
      description={t('admin.projectsDesc')}
      actions={<button className="btn btn-primary btn-sm" onClick={() => setCreating(true)}><IconPlus /> {t('admin.newProject')}</button>}
    >
      <table className="table">
        <tbody>
          {projects.data.map((p) => (
            <tr key={p.id}>
              <td style={{ width: 44 }}><span className="project-badge">{p.key.slice(0, 2)}</span></td>
              <td><Link to={`/p/${p.key}/board`} className="strong" style={{ color: 'var(--text)' }}>{p.name}</Link> <span className="issue-key">{p.key}</span><div className="muted small">{p.description}</div></td>
              <td>{p.use_sprints && <span className="badge">{t('admin.usesSprints')}</span>}</td>
              <td style={{ width: 160, textAlign: 'right' }}><Link className="btn btn-sm btn-ghost" to={`/p/${p.key}/settings`}>{t('nav.settings')}</Link></td>
            </tr>
          ))}
        </tbody>
      </table>
      {creating && <NewProjectModal onClose={() => setCreating(false)} />}
    </SettingsSection>
  )
}

function NewProjectModal({ onClose }: { onClose: () => void }) {
  const t = useT()
  const qc = useQueryClient()
  const [f, setF] = useState({ name: '', key: '', description: '', use_sprints: false })
  const [keyTouched, setKeyTouched] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const submit = async (e: React.FormEvent) => {
    e.preventDefault()
    setError(null)
    try {
      await post('/projects', f)
      qc.invalidateQueries({ queryKey: ['projects'] })
      qc.invalidateQueries({ queryKey: ['me'] })
      onClose()
    } catch (err) {
      setError(errorText(t, err))
    }
  }
  return (
    <Modal title={t('admin.newProject')} onClose={onClose}>
      <form className="stack" onSubmit={submit}>
        <div className="grid2">
          <Field label={t('settings.projectName')}>
            <input className="input" autoFocus required value={f.name} onChange={(e) => setF({ ...f, name: e.target.value, key: keyTouched ? f.key : suggestKey(e.target.value) })} />
          </Field>
          <Field label={t('settings.projectKey')}>
            <input className="input mono" required maxLength={10} value={f.key} onChange={(e) => { setKeyTouched(true); setF({ ...f, key: e.target.value.toUpperCase() }) }} />
          </Field>
        </div>
        <p className="muted small">{t('settings.projectKeyHint')}</p>
        <Field label={t('settings.description')}><textarea className="input" rows={2} value={f.description} onChange={(e) => setF({ ...f, description: e.target.value })} /></Field>
        <label className="toggle">
          <input type="checkbox" checked={f.use_sprints} onChange={(e) => setF({ ...f, use_sprints: e.target.checked })} />
          <span><strong>{t('settings.useSprints')}</strong><span className="muted small">{t('settings.useSprintsHint')}</span></span>
        </label>
        <ErrorNote error={error} />
        <div className="row-end">
          <button type="button" className="btn" onClick={onClose}>{t('app.cancel')}</button>
          <button className="btn btn-primary">{t('app.create')}</button>
        </div>
      </form>
    </Modal>
  )
}

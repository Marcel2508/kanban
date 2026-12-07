import { useState } from 'react'
import type { User } from '../../api'
import { SettingsSection } from '../../components/Settings'
import { Avatar, IconPlus, ListSkeleton } from '../../components/ui'
import { useUsers } from '../../hooks'
import { useT } from '../../i18n'
import { UserModal } from './UserModal'
import '../../features/portal/portal.css'
import '../../features/support/support.css'

type Kind = 'all' | 'team' | 'external'

export function UsersTab() {
  const t = useT()
  const users = useUsers()
  const [editing, setEditing] = useState<User | 'new' | null>(null)
  const [kind, setKind] = useState<Kind>('all')
  if (!users.data) return <ListSkeleton />
  const hasExternal = users.data.some((u) => u.customer_id)
  const list = users.data.filter((u) => kind === 'all' || (kind === 'external') === !!u.customer_id)
  return (
    <SettingsSection
      title={t('admin.users')}
      description={t('admin.usersDesc')}
      actions={<button className="btn btn-primary btn-sm" onClick={() => setEditing('new')}><IconPlus /> {t('admin.newUser')}</button>}
    >
      {hasExternal && (
        <div className="pt-seg user-kind" role="group" aria-label={t('admin.users')}>
          {(['all', 'team', 'external'] as const).map((k) => (
            <button key={k} type="button" className={kind === k ? 'on' : ''} aria-pressed={kind === k} onClick={() => setKind(k)}>{t(`support.filter.${k}`)}</button>
          ))}
        </div>
      )}
      <table className="table table-click user-table">
        <tbody>
          {list.map((u) => (
            <tr key={u.id} className={u.is_active ? '' : 'inactive'} onClick={() => setEditing(u)}>
              <td className="cell-user">
                <Avatar id={u.id} name={u.name} size={28} />
                <div className="cell-user-text"><div>{u.name}</div><div className="muted small">@{u.username}<span className="user-email-inline"> · {u.email}</span></div></div>
              </td>
              <td className="muted cell-email">{u.email}</td>
              <td className={`cell-badges ${u.is_admin || !u.is_active || u.sso || u.customer_id ? '' : 'no-badges'}`}>
                {u.customer_id && <span className="badge badge-external" title={u.customer_name}>{t('support.external')} · {u.customer_name}</span>}{' '}
                {u.is_admin && <span className="badge badge-active">{t('user.admin')}</span>}{' '}
                {!u.is_active && <span className="badge">{t('user.inactive')}</span>}{' '}
                {u.sso && <span className="badge badge-sso" title={t('sso.badgeTitle')}>{t('sso.badge')}</span>}
              </td>
            </tr>
          ))}
        </tbody>
      </table>
      {editing && <UserModal user={editing === 'new' ? null : editing} onClose={() => setEditing(null)} />}
    </SettingsSection>
  )
}

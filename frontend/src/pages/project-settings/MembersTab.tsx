import { useState } from 'react'
import { removeMember, setMemberRole, type ProjectData, type Role } from '../../api'
import { confirmDialog } from '../../components/Dialog'
import { Picker, Select } from '../../components/Picker'
import { Avatar, IconChevronDown, IconTrash } from '../../components/ui'
import { useInvalidate, useMeData, useRun, useUsers } from '../../hooks'
import { useT } from '../../i18n'
import { ROLES } from '../../lib/roles'

/** Member list with role pickers, removal and an "add member" form (owners; admins may change themselves). */
export function MembersTab({ data, canManage }: { data: ProjectData; canManage: boolean }) {
  const t = useT()
  const me = useMeData()
  const run = useRun()
  const invalidate = useInvalidate()
  const users = useUsers(canManage)
  const [addId, setAddId] = useState('')
  const [addRole, setAddRole] = useState<Role>('member')
  const key = data.project.key
  const refresh = () => invalidate.project(key)
  // Non-admin owners must not lock themselves out.
  const isSelfLocked = (userId: number) => userId === me.user.id && !me.user.is_admin

  const setRole = async (userId: number, role: Role) => {
    if ((await run(() => setMemberRole(key, userId, role))).ok) refresh()
  }
  const remove = async (userId: number) => {
    const name = data.members.find((m) => m.user_id === userId)?.name ?? ''
    const ok = await confirmDialog({ title: t('settings.removeMemberTitle', { name }), confirmLabel: t('app.remove'), danger: true })
    if (ok && (await run(() => removeMember(key, userId))).ok) refresh()
  }
  // customer accounts get access as customers of a support board, never as members
  const candidates = (users.data ?? []).filter((u) => u.is_active && !u.customer_id && !data.members.some((m) => m.user_id === u.id))

  return (
    <section className="card-section">
      <h2>{t('settings.members')}</h2>
      <table className="table member-table">
        <tbody>
          {data.members.map((m) => (
            <tr key={m.user_id} className={m.is_active ? '' : 'inactive'}>
              <td className="cell-user"><Avatar id={m.user_id} name={m.name} size={26} /><div className="cell-user-text"><div>{m.name}</div><div className="muted small">@{m.username} · {m.email}</div></div></td>
              <td className="cell-role">
                <Picker
                  className="pill"
                  align="right"
                  width={280}
                  ariaLabel={t('settings.role')}
                  disabled={!canManage || isSelfLocked(m.user_id)}
                  value={m.role}
                  onChange={(v) => setRole(m.user_id, v as Role)}
                  options={ROLES.map((r) => ({ value: r, label: t(`role.${r}`), hint: t(`role.${r}Hint`) }))}
                >
                  <span className="label">{t(`role.${m.role}`)}</span><span className="caret"><IconChevronDown /></span>
                </Picker>
              </td>
              <td className="cell-actions">
                {canManage && !isSelfLocked(m.user_id) && <button className="icon-btn danger" title={t('app.remove')} onClick={() => remove(m.user_id)}><IconTrash /></button>}
              </td>
            </tr>
          ))}
        </tbody>
      </table>
      {canManage && candidates.length > 0 && (
        <form className="inline-form" onSubmit={(e) => { e.preventDefault(); if (addId) { setRole(Number(addId), addRole); setAddId('') } }}>
          <Select
            size="sm"
            className="w-wide"
            ariaLabel={t('settings.addMember')}
            placeholder={`${t('settings.addMember')} …`}
            value={addId}
            onChange={setAddId}
            width={300}
            options={candidates.map((u) => ({ value: String(u.id), label: u.name, hint: '@' + u.username, icon: <Avatar id={u.id} name={u.name} size={20} /> }))}
          />
          <Select size="sm" ariaLabel={t('settings.role')} value={addRole} onChange={(v) => setAddRole(v as Role)} options={ROLES.map((r) => ({ value: r, label: t(`role.${r}`) }))} />
          <button className="btn btn-sm" disabled={!addId}>{t('app.add')}</button>
        </form>
      )}
      <div className="role-hints">{ROLES.map((r) => <div key={r}><strong>{t(`role.${r}`)}</strong>{t(`role.${r}Hint`)}</div>)}</div>
    </section>
  )
}

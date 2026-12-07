import { useQuery, useQueryClient } from '@tanstack/react-query'
import { qk } from '../../api'
import { SettingsSection } from '../../components/Settings'
import { ListSkeleton } from '../../components/ui'
import { useRun } from '../../hooks'
import { useT } from '../../i18n'
import { NameInput } from '../../components/NameInput'
import { listCustomers, renameCustomer } from './api'
import './support.css'

/** Admin → Customers: every customer (company) with its accounts and boards; rename in place. */
export default function CustomersAdmin() {
  const t = useT()
  const run = useRun()
  const qc = useQueryClient()
  const q = useQuery({ queryKey: qk.customers, queryFn: listCustomers })
  if (!q.data) return <ListSkeleton />
  const rename = async (id: number, name: string) => {
    if ((await run(() => renameCustomer(id, name))).ok) {
      qc.invalidateQueries({ queryKey: qk.customers })
      qc.invalidateQueries({ queryKey: qk.users })
      qc.invalidateQueries({ queryKey: qk.allProjects })
    }
  }
  return (
    <SettingsSection title={t('support.admin')} description={t('support.adminIntro')}>
      {q.data.length === 0 ? <p className="muted">{t('support.adminNone')}</p> : (
        <table className="table">
          <thead><tr><th>{t('support.customer')}</th><th>{t('support.accounts')}</th><th>{t('support.boards')}</th></tr></thead>
          <tbody>
            {q.data.map((c) => (
              <tr key={c.id}>
                <td><NameInput value={c.name} ariaLabel={`${t('support.rename')}: ${c.name}`} disabled={false} onSave={(name) => rename(c.id, name)} /></td>
                <td className="muted small">{c.accounts}</td>
                <td className="muted small">{(c.projects ?? []).join(', ')}</td>
              </tr>
            ))}
          </tbody>
        </table>
      )}
    </SettingsSection>
  )
}

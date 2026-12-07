import { useEffect, useRef, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { qk, type IssueDetail, type IssuePatch, type ProjectData } from '../../api'
import { confirmDialog } from '../../components/Dialog'
import { Picker } from '../../components/Picker'
import { Avatar, ErrorNote, IconChevronDown, ListSkeleton, Modal } from '../../components/ui'
import { errorText, useT } from '../../i18n'
import { getPortalPreview } from '../portal/api'
import { TicketView } from '../portal/TicketView'
import '../portal/portal.css'
import './support.css'

/** The customer of a customer ticket (an epic with a customer on a support board), else null. */
export function customerOf(issue: IssueDetail, data: ProjectData) {
  if (!data.project.is_support || !issue.customer_id) return null
  return data.customers?.find((c) => c.id === issue.customer_id) ?? { id: issue.customer_id, name: issue.customer_name ?? '?', created_at: '', accounts: [] }
}

/**
 * Panel properties of an epic on a support board: its customer (which makes it a customer ticket)
 * and the contacts that get its e-mails.
 */
export function CustomerProps({ issue, data, canEdit, update, Prop }: {
  issue: IssueDetail
  data: ProjectData
  canEdit: boolean
  update: (body: IssuePatch) => Promise<boolean | void> | void
  Prop: (p: { label: string; children: React.ReactNode; wide?: boolean }) => React.ReactNode
}) {
  const t = useT()
  const contacts = issue.contacts ?? []
  // Local selection, so ticking several contacts quickly doesn't lose one to a slow round trip.
  const serverIds = contacts.map((c) => String(c.id))
  const [selected, setSelected] = useState(serverIds)
  const latest = useRef(serverIds)
  const serverKey = serverIds.join(',')
  useEffect(() => {
    const ids = serverKey ? serverKey.split(',') : []
    latest.current = ids
    setSelected(ids)
  }, [serverKey])
  if (!data.project.is_support) return null
  const customers = data.customers ?? []
  const customer = customerOf(issue, data)
  // the customer's active accounts, plus contacts that are no longer active (so they can be removed)
  const accounts = [
    ...(customer?.accounts ?? []).filter((a) => a.is_active),
    ...contacts.filter((c) => !customer?.accounts.some((a) => a.id === c.id && a.is_active)),
  ]
  const toggle = async (v: string) => {
    const next = latest.current.includes(v) ? latest.current.filter((x) => x !== v) : [...latest.current, v]
    latest.current = next
    setSelected(next)
    if ((await update({ contact_ids: next.map(Number) })) === false && latest.current === next) {
      latest.current = serverIds // back to what is saved
      setSelected(serverIds)
    }
  }
  // Taking a ticket from its customer removes it from their portal and drops the contacts: ask first.
  const changeCustomer = async (v: string) => {
    const id = v ? Number(v) : null
    if (id === issue.customer_id) return
    if (customer && !(await confirmDialog({
      title: id ? t('support.changeTitle') : t('support.internalTitle'),
      message: t('support.typeMessage', { customer: customer.name }),
      confirmLabel: id ? t('support.changeConfirm') : t('support.internalConfirm'),
      danger: true,
    }))) return
    update({ customer_id: id })
  }
  const names = accounts.filter((a) => selected.includes(String(a.id))).map((a) => a.name)
  return (
    <>
      <Prop label={t('support.customer')}>
        <Picker className="full" ariaLabel={t('support.customer')} disabled={!canEdit} searchable={customers.length > 6}
          value={issue.customer_id ? String(issue.customer_id) : ''}
          options={[{ value: '', label: t('support.internal') }, ...customers.map((c) => ({ value: String(c.id), label: c.name }))]}
          onChange={changeCustomer}>
          <span className="label">{customer?.name ?? t('support.internal')}</span><span className="caret"><IconChevronDown /></span>
        </Picker>
      </Prop>
      {customer && (
        <Prop label={t('support.contacts')} wide>
          <Picker className="full" ariaLabel={t('support.contacts')} disabled={!canEdit} multi={selected} width={300} value="" onChange={toggle}
            options={accounts.map((a) => ({ value: String(a.id), label: a.name, hint: a.email, icon: <Avatar id={a.id} name={a.name} size={20} /> }))}>
            <span className="label">{names.length ? names.join(', ') : t('support.noContacts')}</span>
            <span className="caret"><IconChevronDown /></span>
          </Picker>
        </Prop>
      )}
    </>
  )
}

/** Banner of a customer ticket: what the customer sees, and the preview. */
export function CustomerBanner({ issue, data }: { issue: IssueDetail; data: ProjectData }) {
  const t = useT()
  const [preview, setPreview] = useState(false)
  const customer = customerOf(issue, data)
  if (!customer) return null
  return (
    <div className="cust-banner" role="note">
      <p>{t('support.visible', { customer: customer.name })}</p>
      <button type="button" className="btn btn-sm" onClick={() => setPreview(true)}>{t('support.preview')}</button>
      {preview && <PreviewModal issueKey={issue.key} customer={customer.name} onClose={() => setPreview(false)} />}
    </div>
  )
}

/** "Preview as customer": the ticket exactly as the portal shows it (read only). */
function PreviewModal({ issueKey, customer, onClose }: { issueKey: string; customer: string; onClose: () => void }) {
  const t = useT()
  const q = useQuery({ queryKey: qk.portalPreview(issueKey), queryFn: () => getPortalPreview(issueKey) })
  return (
    <Modal title={t('portal.preview', { customer })} onClose={onClose} width={760}>
      <p className="pt-preview-note">{t('portal.previewNote')}</p>
      {q.isLoading && <ListSkeleton />}
      {q.isError && <ErrorNote error={errorText(t, q.error)} />}
      {q.data && <TicketView ticket={q.data} mode="preview" />}
    </Modal>
  )
}

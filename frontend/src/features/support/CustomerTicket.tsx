import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { qk, type IssueDetail, type IssuePatch, type ProjectData } from '../../api'
import { Picker } from '../../components/Picker'
import { Avatar, IconChevronDown, Modal } from '../../components/ui'
import { useT } from '../../i18n'
import { getPortalPreview } from '../portal/api'
import { TicketView } from '../portal/TicketView'
import '../portal/portal.css'
import './support.css'

/** Whether the issue is a customer ticket (an epic with a customer on a support board). */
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
  update: (body: IssuePatch) => Promise<void> | void
  Prop: (p: { label: string; children: React.ReactNode; wide?: boolean }) => React.ReactNode
}) {
  const t = useT()
  if (!data.project.is_support) return null
  const customers = data.customers ?? []
  const customer = customerOf(issue, data)
  const contacts = issue.contacts ?? []
  const contactIds = contacts.map((c) => String(c.id))
  // accounts of the customer, plus contacts that are no longer active (still listed until removed)
  const accounts = [...(customer?.accounts ?? []).filter((a) => a.is_active || contactIds.includes(String(a.id)))]
  const toggle = (v: string) => {
    const next = contactIds.includes(v) ? contactIds.filter((x) => x !== v) : [...contactIds, v]
    update({ contact_ids: next.map(Number) })
  }
  return (
    <>
      <Prop label={t('support.customer')}>
        <Picker className="full" ariaLabel={t('support.customer')} disabled={!canEdit} searchable={customers.length > 6}
          value={issue.customer_id ? String(issue.customer_id) : ''}
          options={[{ value: '', label: t('support.internal') }, ...customers.map((c) => ({ value: String(c.id), label: c.name }))]}
          onChange={(v) => update({ customer_id: v ? Number(v) : null })}>
          <span className="label">{customer?.name ?? t('support.internal')}</span><span className="caret"><IconChevronDown /></span>
        </Picker>
      </Prop>
      {customer && (
        <Prop label={t('support.contacts')} wide>
          <Picker className="full" ariaLabel={t('support.contacts')} disabled={!canEdit} multi={contactIds} width={300}
            value="" onChange={toggle}
            options={accounts.map((a) => ({ value: String(a.id), label: a.name, hint: a.email, icon: <Avatar id={a.id} name={a.name} size={20} /> }))}>
            <span className="label" title={t('support.contactsHint')}>{contacts.length ? contacts.map((c) => c.name).join(', ') : t('support.noContacts')}</span>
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
      {q.data && <TicketView ticket={q.data} />}
    </Modal>
  )
}

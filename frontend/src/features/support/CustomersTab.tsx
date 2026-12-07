import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { qk, type ProjectCustomer, type ProjectData } from '../../api'
import { confirmDialog } from '../../components/Dialog'
import { Select } from '../../components/Picker'
import { Avatar, CopyField, ErrorNote, Field, Modal } from '../../components/ui'
import { useInvalidate, useMeData, useRun, useSubmit } from '../../hooks'
import { useT } from '../../i18n'
import { addProjectCustomer, inviteAccount, listCustomers, removeProjectCustomer, resendInvite, type Invitation } from './api'
import './support.css'

/**
 * Project settings of a support board: which customers have access, and their accounts. Owners
 * create new customers here; giving an existing customer access is for admins (its accounts see
 * its tickets on all its boards).
 */
export function CustomersTab({ data, canManage }: { data: ProjectData; canManage: boolean }) {
  const t = useT()
  const me = useMeData()
  const run = useRun()
  const invalidate = useInvalidate()
  const key = data.project.key
  const customers = data.customers ?? []
  const all = useQuery({ queryKey: qk.customers, queryFn: listCustomers, enabled: canManage && me.user.is_admin })
  const [pick, setPick] = useState('')
  const [name, setName] = useState('')
  const [inviting, setInviting] = useState<ProjectCustomer | null>(null)
  const [sent, setSent] = useState<Invitation | null>(null)
  const refresh = () => {
    invalidate.project(key)
    invalidate.customers()
  }

  const others = (all.data ?? []).filter((c) => !customers.some((x) => x.id === c.id))
  const add = async (body: { customer_id: number } | { name: string }) => {
    if (!(await run(() => addProjectCustomer(key, body))).ok) return false
    refresh()
    return true
  }
  const remove = async (c: ProjectCustomer) => {
    const ok = await confirmDialog({ title: t('support.removeTitle', { name: c.name }), message: t('support.removeMessage', { name: c.name }), confirmLabel: t('support.removeCustomer'), danger: true })
    if (ok && (await run(() => removeProjectCustomer(key, c.id))).ok) refresh()
  }
  const resend = async (id: number) => {
    const res = await run(() => resendInvite(id, key))
    if (res.ok) setSent(res.value)
  }

  return (
    <section className="card-section">
      <h2>{t('support.tab')}</h2>
      <p className="section-desc">{t('support.customersIntro')}</p>
      {customers.length === 0 && <p className="muted">{t('support.noCustomers')}</p>}
      <ul className="cust-list">
        {customers.map((c) => (
          <li key={c.id} className="cust">
            <div className="cust-head">
              <h3>{c.name}</h3>
              {canManage && <button type="button" className="btn btn-sm" onClick={() => setInviting(c)}>{t('support.invite')}</button>}
              {canManage && <button type="button" className="link-btn danger" onClick={() => remove(c)}>{t('support.removeCustomer')}</button>}
            </div>
            {c.accounts.length === 0 ? <p className="muted small">{t('support.noAccounts')}</p> : (
              <ul className="cust-accounts">
                {c.accounts.map((a) => (
                  <li key={a.id} className={a.is_active ? '' : 'inactive'}>
                    <Avatar id={a.id} name={a.name} size={24} />
                    <span className="cust-acc-text"><span>{a.name}</span><span className="muted small">{a.email}</span></span>
                    <span className="cust-acc-state">
                      {a.pending && <span className="cust-tag pending">{t('support.pending')}</span>}
                      {!a.is_active && <span className="cust-tag">{t('support.inactive')}</span>}
                      {canManage && a.is_active && a.pending && (
                        <button type="button" className="link-btn" onClick={() => resend(a.id)}>{t('support.resend')}</button>
                      )}
                    </span>
                  </li>
                ))}
              </ul>
            )}
          </li>
        ))}
      </ul>
      {canManage && (
        <div className="cust-add">
          {others.length > 0 && (
            <Select size="sm" className="w-wide" width={300} ariaLabel={t('support.addExisting')} placeholder={t('support.addExisting')} value={pick}
              onChange={async (v) => { setPick(v); await add({ customer_id: Number(v) }); setPick('') }}
              options={others.map((c) => ({ value: String(c.id), label: c.name }))} />
          )}
          <form className="inline-form" onSubmit={async (e) => { e.preventDefault(); if (name.trim() && (await add({ name }))) setName('') }}>
            <input className="input input-sm" placeholder={t('support.newCustomer')} aria-label={t('support.newCustomer')} value={name} onChange={(e) => setName(e.target.value)} />
            <button className="btn btn-sm" disabled={!name.trim()}>{t('support.create')}</button>
          </form>
        </div>
      )}
      {inviting && <InviteModal customer={inviting} projectKey={key} onClose={() => setInviting(null)} onDone={(inv) => { refresh(); setSent(inv) }} />}
      {sent && <InviteLinkModal invitation={sent} onClose={() => setSent(null)} />}
    </section>
  )
}

function InviteModal({ customer, projectKey, onClose, onDone }: { customer: ProjectCustomer; projectKey: string; onClose: () => void; onDone: (inv: Invitation) => void }) {
  const t = useT()
  const me = useMeData()
  const { busy, error, submit } = useSubmit()
  const [f, setF] = useState({ name: '', email: '', lang: me.user.lang as string })
  const send = async (e: React.FormEvent) => {
    e.preventDefault()
    let inv: Invitation | undefined
    if (!(await submit(async () => { inv = await inviteAccount(customer.id, { ...f, project: projectKey }) })) || !inv) return
    onClose()
    onDone(inv)
  }
  return (
    <Modal title={t('support.inviteTitle', { name: customer.name })} onClose={onClose}>
      <form className="stack" onSubmit={send}>
        <p className="muted small">{t('support.inviteHint')}</p>
        <Field label={t('user.name')}><input className="input" autoFocus required value={f.name} onChange={(e) => setF({ ...f, name: e.target.value })} /></Field>
        <Field label={t('user.email')}><input className="input" type="email" required value={f.email} onChange={(e) => setF({ ...f, email: e.target.value })} /></Field>
        <Field label={t('support.inviteLang')}>
          <Select ariaLabel={t('support.inviteLang')} value={f.lang} onChange={(lang) => setF({ ...f, lang })} options={[{ value: 'de', label: 'Deutsch' }, { value: 'en', label: 'English' }]} />
        </Field>
        <ErrorNote error={error} />
        <div className="row-end">
          <button type="button" className="btn" onClick={onClose}>{t('app.cancel')}</button>
          <button className="btn btn-primary" disabled={busy}>{t('support.invite')}</button>
        </div>
      </form>
    </Modal>
  )
}

/** After an invitation: the link to pass on yourself, when the e-mail doesn't arrive or e-mail isn't set up. */
function InviteLinkModal({ invitation: inv, onClose }: { invitation: Invitation; onClose: () => void }) {
  const t = useT()
  return (
    <Modal title={t('support.linkTitle', { name: inv.name })} onClose={onClose}>
      <div className="stack">
        <p>{inv.mailed ? t('support.linkMailed', { email: inv.email }) : t('support.linkNoMail', { name: inv.name })}</p>
        <CopyField value={inv.invite_url} label={t('app.copyLink')} />
        <p className="muted small">{t('support.linkHint')}</p>
        <div className="row-end"><button type="button" className="btn btn-primary" onClick={onClose}>{t('app.close')}</button></div>
      </div>
    </Modal>
  )
}

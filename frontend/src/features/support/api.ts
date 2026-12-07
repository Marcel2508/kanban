// Team side of support boards: customers (companies), their accounts and the customer fields of
// issues and attachments.

import { del, get, patch, post, seg } from '../../api/client'
import type { Attachment, Contact, ProjectCustomer } from '../../api/types'

export interface CustomerListItem {
  id: number
  name: string
  created_at: string
  /** active accounts */
  accounts: number
  /** boards it has access to (admins) */
  projects?: string[]
}

export const listCustomers = () => get<CustomerListItem[]>('/customers')
export const renameCustomer = (id: number, name: string) => patch<{ id: number; name: string }>(`/customers/${seg(id)}`, { name })
export const listCustomerAccounts = (id: number) => get<Contact[]>(`/customers/${seg(id)}/accounts`)
/** An invitation: the account, its link (for when the e-mail doesn't arrive) and whether it was e-mailed. */
export type Invitation = Contact & { invite_url: string; mailed: boolean }
/** project: the board the invitation link points to (its address) */
export const inviteAccount = (customerId: number, body: { email: string; name: string; lang: string; project?: string }) =>
  post<Invitation>(`/customers/${seg(customerId)}/accounts`, body)
/** A new link (the old one stops working), e-mailed when e-mail is set up. */
export const resendInvite = (userId: number, project?: string) => post<Invitation>(`/users/${seg(userId)}/invite`, { project })

/** Gives an existing customer access to the board, or creates one (by name) with access. */
export const addProjectCustomer = (projectKey: string, body: { customer_id: number } | { name: string }) =>
  post<ProjectCustomer[]>(`/projects/${seg(projectKey)}/customers`, body)
export const removeProjectCustomer = (projectKey: string, customerId: number) =>
  del<ProjectCustomer[]>(`/projects/${seg(projectKey)}/customers/${seg(customerId)}`)

export const setAttachmentExternal = (id: number, external: boolean) => patch<Attachment>(`/attachments/${seg(id)}`, { external })

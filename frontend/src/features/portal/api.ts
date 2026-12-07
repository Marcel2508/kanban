// Customer portal API (/api/portal/*, customer accounts) and the account pages (invitation,
// password reset), which work signed out.

import { get, post, upload, seg } from '../../api/client'
import type { Attachment, Priority } from '../../api/types'

export interface PortalProject {
  key: string
  name: string
}

export interface TicketSummary {
  key: string
  project_key: string
  project_name: string
  title: string
  /** the lane's name */
  status: string
  done: boolean
  /** waiting for the customer */
  waiting: boolean
  priority: Priority
  reporter: string
  created_at: string
  updated_at: string
}

export interface Reply {
  id: number
  author: string
  from_team: boolean
  body: string
  created_at: string
  edited: boolean
}

export interface PortalFile {
  id: number
  filename: string
  mime: string
  size: number
  author: string
  created_at: string
}

export interface Ticket extends TicketSummary {
  description: string
  replies: Reply[]
  files: PortalFile[]
  /** open, or closed recently (a reply reopens it) */
  can_reply: boolean
}

export type TicketState = 'open' | 'done' | 'all'

export const listPortalProjects = () => get<PortalProject[]>('/portal/projects')
export const listTickets = (state: TicketState, project: string) =>
  get<TicketSummary[]>(`/portal/tickets?state=${state}${project ? `&project=${encodeURIComponent(project)}` : ''}`)
export const getTicket = (key: string) => get<Ticket>(`/portal/tickets/${seg(key)}`)
export const createTicket = (project: string, body: { title: string; description: string; priority: Priority }) =>
  post<Ticket>(`/portal/projects/${seg(project)}/tickets`, body)
export const replyToTicket = (key: string, body: string) => post<Ticket>(`/portal/tickets/${seg(key)}/comments`, { body })
export const closeTicket = (key: string) => post<Ticket>(`/portal/tickets/${seg(key)}/close`)
export const uploadTicketFiles = (key: string, files: { file: File; name?: string }[]) => upload<Attachment[]>(`/portal/tickets/${seg(key)}/attachments`, files)

/** The download address of a portal file (inline: shown in the browser when safe). */
export const portalFileURL = (id: number, inline = false) => `/api/portal/attachments/${id}${inline ? '?inline=1' : ''}`

/** The team's preview of a customer ticket (exactly what the customer sees). */
export const getPortalPreview = (issueKey: string) => get<Ticket>(`/issues/${seg(issueKey)}/portal`)

// ---------- account pages (signed out) ----------

export interface TokenInfo {
  purpose: 'invite' | 'reset'
  name: string
  email: string
  customer: string
}
export const checkPasswordToken = (token: string) => get<TokenInfo>(`/auth/password/token?token=${encodeURIComponent(token)}`)
export const setPasswordWithToken = (token: string, password: string) => post('/auth/password/reset', { token, password })
export const forgotPassword = (email: string) => post('/auth/password/forgot', { email })

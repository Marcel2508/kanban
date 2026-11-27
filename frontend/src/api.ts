export type Role = 'owner' | 'member' | 'viewer'
export type Priority = 'highest' | 'high' | 'medium' | 'low' | 'lowest'
export const PRIORITIES: Priority[] = ['highest', 'high', 'medium', 'low', 'lowest']

export interface User {
  id: number
  email: string
  username: string
  name: string
  is_admin: boolean
  is_active: boolean
  lang: 'de' | 'en'
  default_project_id: number | null
  notify_email: boolean
  /** linked to an OIDC identity */
  sso?: boolean
  /** false for SSO-only accounts without a local password */
  has_password?: boolean
  created_at: string
}

export interface Project {
  id: number
  key: string
  name: string
  description: string
  use_sprints: boolean
  estimation: Estimation
  created_at: string
  role: Role
}

export type Estimation = 'points' | 'hours' | 'none'

export interface Version {
  id: number
  project_id: number
  name: string
  description: string
  release_date: string | null
  released: boolean
  created_at: string
}

export interface ApiToken {
  id: number
  name: string
  prefix: string
  created_at: string
  last_used_at: string | null
  expires_at: string | null
}

export interface Lane {
  id: number
  project_id: number
  name: string
  position: number
  is_done: boolean
  wip_limit: number
}

export interface Member {
  user_id: number
  role: Role
  name: string
  username: string
  email: string
  is_active: boolean
}

export interface Sprint {
  id: number
  project_id: number
  name: string
  goal: string
  state: 'planned' | 'active' | 'closed'
  start_date: string | null
  end_date: string | null
  created_at: string
  closed_at: string | null
}

export interface Issue {
  id: number
  project_id: number
  number: number
  key: string
  title: string
  lane_id: number
  sprint_id: number | null
  parent_id: number | null
  parent_key: string | null
  priority: Priority
  assignee_id: number | null
  reporter_id: number | null
  rank: number
  created_at: string
  updated_at: string
  subtask_count: number
  subtask_done: number
  comment_count: number
  attachment_count: number
  estimate: number | null
  version_id: number | null
}

export interface Comment {
  id: number
  user_id: number | null
  user_name: string
  body: string
  created_at: string
  updated_at: string
}

export interface Attachment {
  id: number
  user_id: number | null
  user_name: string
  filename: string
  mime: string
  size: number
  created_at: string
}

export interface Activity {
  id: number
  user_id: number | null
  user_name: string
  action: string
  field: string
  old_value: string
  new_value: string
  created_at: string
}

export interface IssueDetail extends Issue {
  description: string
  project_key: string
  role: Role
  subtasks: Issue[]
  comments: Comment[]
  attachments: Attachment[]
  activities: Activity[]
  watcher_ids: number[]
}

export interface ProjectData {
  project: Project
  lanes: Lane[]
  members: Member[]
  sprints: Sprint[]
  versions: Version[]
}

export interface Me {
  user: User
  projects: Project[]
  app_name: string
  smtp_configured: boolean
  max_upload_mb: number
}

export class ApiError extends Error {
  status: number
  code: string
  constructor(status: number, code: string, message: string) {
    super(message)
    this.status = status
    this.code = code
  }
}

type Opts = { method?: string; body?: unknown; form?: FormData }

export async function api<T = unknown>(path: string, opts: Opts = {}): Promise<T> {
  const headers: Record<string, string> = { 'X-Requested-With': 'kanban' }
  let body: BodyInit | undefined
  if (opts.form) {
    body = opts.form
  } else if (opts.body !== undefined) {
    headers['Content-Type'] = 'application/json'
    body = JSON.stringify(opts.body)
  }
  const res = await fetch('/api' + path, {
    method: opts.method ?? (body ? 'POST' : 'GET'),
    headers,
    body,
    credentials: 'same-origin',
  })
  if (!res.ok) {
    let code = 'internal'
    let message = res.statusText
    try {
      const j = await res.json()
      code = j.error ?? code
      message = j.message ?? message
    } catch {
      /* not json */
    }
    if (res.status === 401 && !path.startsWith('/auth/') && path !== '/me') {
      // session expired/revoked while using the app → main.tsx sends the user to the login screen
      window.dispatchEvent(new Event('kanban:unauthorized'))
    }
    throw new ApiError(res.status, code, message)
  }
  const text = await res.text()
  return (text ? JSON.parse(text) : undefined) as T
}

export const get = <T,>(p: string) => api<T>(p)
export const post = <T,>(p: string, body?: unknown) => api<T>(p, { method: 'POST', body: body ?? {} })
export const patch = <T,>(p: string, body: unknown) => api<T>(p, { method: 'PATCH', body })
export const put = <T,>(p: string, body: unknown) => api<T>(p, { method: 'PUT', body })
export const del = <T,>(p: string) => api<T>(p, { method: 'DELETE' })

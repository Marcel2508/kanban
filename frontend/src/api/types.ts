// Domain types shared by the whole frontend. They mirror the JSON returned by the Go API.

/** UI language of a user. */
export type Lang = 'de' | 'en'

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
  lang: Lang
  default_project_id: number | null
  notify_email: boolean
  /** board without sprints: done lanes show issues changed in the last N days (0 = all); default 14 */
  done_days?: number
  /** linked to an OIDC identity */
  sso?: boolean
  /** false for SSO-only accounts without a local password */
  has_password?: boolean
  created_at: string
  /** set for customer (external) accounts: they only use the customer portal */
  customer_id?: number | null
  customer_name?: string
  /** an admin set the password: the user chooses a new one before anything else */
  must_change_password?: boolean
  /** created with an invitation link, no password chosen yet */
  invited?: boolean
  /** created for single sign-on only: no password, no invitation */
  sso_only?: boolean
}

export interface Project {
  id: number
  key: string
  name: string
  description: string
  use_sprints: boolean
  estimation: Estimation
  /** address of the project's links in e-mails ('' = the main public address) */
  base_url: string
  /** support board: customers get access through the portal, its epics are their tickets */
  is_support?: boolean
  /** the lane meaning "waiting for the customer" (support boards) */
  waiting_lane_id?: number | null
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
  label_ids: number[]
  type_id: number | null
  /** the epic this issue belongs to (top-level issues only; subtasks follow their parent) */
  epic_id: number | null
  epic_key: string | null
  /** roadmap dates (YYYY-MM-DD), epics only */
  start_date: string | null
  target_date: string | null
  /** epics: the start is the day after the release before its version's (start_date is then empty) */
  start_after_release?: boolean
  /** an epic's issues: all of them / those in a done lane */
  child_count: number
  child_done: number
  /** the customer (company) of a customer ticket: an epic of a support board */
  customer_id?: number | null
}

/** A search result (search spans projects, so it carries the names a hit list shows). */
export interface SearchHit extends Issue {
  project_name: string
  /** lane name and its kind: first lane, a later one, or a done lane */
  status: string
  status_tone: 'todo' | 'active' | 'done'
  type_name: string | null
  type_icon: TypeIcon | null
  type_color: LabelColor | null
  is_epic: boolean
  assignee_name: string | null
  /** the issue's epic (for subtasks: their parent's) */
  epic_title: string | null
  /** part of the description around the match, when the title doesn't match */
  snippet?: string
}

export interface Comment {
  id: number
  user_id: number | null
  user_name: string
  body: string
  created_at: string
  updated_at: string
  /** internal note (team only) or external reply (to / from the customer) */
  visibility?: Visibility
  /** written by a customer account */
  by_customer?: boolean
}

export type Visibility = 'internal' | 'external'

export interface Attachment {
  id: number
  user_id: number | null
  user_name: string
  filename: string
  mime: string
  size: number
  created_at: string
  /** shown to the customer in the portal */
  external?: boolean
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
  /** an epic's issues (epics only) */
  children?: Issue[]
  comments: Comment[]
  attachments: Attachment[]
  activities: Activity[]
  watcher_ids: number[]
  /** customer tickets: the customer's name and the accounts that get its e-mails */
  customer_name?: string
  contacts?: Contact[]
}

/** A customer account (contact of a customer ticket, account of a customer). */
export interface Contact {
  id: number
  name: string
  email: string
  is_active: boolean
  /** invited, no password chosen yet */
  pending?: boolean
}

/** A customer (company) with access to a support board, with its accounts. */
export interface ProjectCustomer {
  id: number
  name: string
  created_at: string
  accounts: Contact[]
}

export interface ProjectData {
  project: Project
  lanes: Lane[]
  members: Member[]
  sprints: Sprint[]
  versions: Version[]
  labels: Label[]
  issue_types: IssueType[]
  /** owners only: the public addresses the project's links may use, the main one first */
  public_urls?: string[]
  /** support boards: the customers with access */
  customers?: ProjectCustomer[]
}

export type TypeIcon = 'task' | 'bug' | 'story' | 'feature' | 'epic' | 'improvement' | 'question' | 'chore'

/** Kind of issue configured per project (Task, Bug, Story …); one of them is the default for new issues. */
export interface IssueType {
  id: number
  project_id: number
  name: string
  icon: TypeIcon
  color: LabelColor
  position: number
  is_default: boolean
  /** the project's epic type (at most one): collects issues, no sprint, on the roadmap */
  is_epic: boolean
}

export const LABEL_COLORS = ['blue', 'green', 'orange', 'purple', 'red', 'teal', 'pink', 'yellow', 'indigo', 'gray'] as const
export type LabelColor = (typeof LABEL_COLORS)[number]

/** Coloured tag of a project; issues carry any number of them. */
export interface Label {
  id: number
  project_id: number
  name: string
  color: LabelColor
}

export interface Me {
  user: User
  projects: Project[]
  app_name: string
  smtp_configured: boolean
  max_upload_mb: number
}

export interface SetupStatus {
  needed: boolean
  app_name: string
  token_required?: boolean
}

/** A user's role in one project (admin user dialog). */
export interface UserProjectAccess {
  project_id: number
  role: Role
}

/** Response of POST /me/tokens: the plaintext token is only ever returned once. */
export interface CreatedToken {
  token: string
  details: ApiToken
}

/** Fields accepted by POST /projects/{key}/issues. */
export interface IssueCreate {
  title: string
  description?: string
  lane_id?: number
  priority?: Priority
  assignee_id?: number | null
  sprint_id?: number | null
  parent_id?: number | null
  estimate?: number | null
  version_id?: number | null
  label_ids?: number[]
  /** omitted: the project's default type */
  type_id?: number | null
  epic_id?: number | null
  start_date?: string | null
  target_date?: string | null
  /** 'top' inserts above all other issues (quick add on the board) */
  position?: 'top'
}

/** Fields accepted by PATCH /issues/{key}; null clears a value. */
export type IssuePatch = Partial<{
  title: string
  description: string
  lane_id: number
  priority: Priority
  assignee_id: number | null
  sprint_id: number | null
  parent_id: number | null
  estimate: number | null
  version_id: number | null
  label_ids: number[]
  type_id: number | null
  epic_id: number | null
  start_date: string | null
  target_date: string | null
  /** epics: start the day after the release before the version's (true clears start_date) */
  start_after_release: boolean
  /** support boards: the customer of an epic (customer ticket), null = internal */
  customer_id: number | null
  /** customer accounts that get the ticket's e-mails */
  contact_ids: number[]
}>

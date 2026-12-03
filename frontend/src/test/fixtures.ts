// Factories for domain objects used in tests. Every field has a sensible default.

import type { Issue, IssueDetail, Lane, Me, Member, Project, ProjectData, Sprint, User, Version } from '../api'

let nextId = 1000

export function issue(p: Partial<Issue> = {}): Issue {
  const id = p.id ?? nextId++
  return {
    id,
    project_id: 1,
    number: id,
    key: `WEB-${id}`,
    title: `Issue ${id}`,
    lane_id: 1,
    sprint_id: null,
    parent_id: null,
    parent_key: null,
    priority: 'medium',
    assignee_id: null,
    reporter_id: 1,
    rank: id * 1024,
    created_at: '2026-01-01T00:00:00Z',
    updated_at: '2026-01-01T00:00:00Z',
    subtask_count: 0,
    subtask_done: 0,
    comment_count: 0,
    attachment_count: 0,
    estimate: null,
    version_id: null,
    label_ids: [],
    type_id: null,
    epic_id: null,
    epic_key: null,
    start_date: null,
    target_date: null,
    child_count: 0,
    child_done: 0,
    ...p,
  }
}

export function issueDetail(p: Partial<IssueDetail> = {}): IssueDetail {
  return {
    ...issue(p),
    description: '',
    project_key: 'WEB',
    role: 'member',
    subtasks: [],
    comments: [],
    attachments: [],
    activities: [],
    watcher_ids: [],
    ...p,
  }
}

export const lane = (p: Partial<Lane> = {}): Lane => ({ id: 1, project_id: 1, name: 'To do', position: 0, is_done: false, wip_limit: 0, ...p })

export const sprint = (p: Partial<Sprint> = {}): Sprint => ({
  id: 1, project_id: 1, name: 'Sprint 1', goal: '', state: 'planned', start_date: null, end_date: null, created_at: '2026-01-01T00:00:00Z', closed_at: null, ...p,
})

export const member = (p: Partial<Member> = {}): Member => ({ user_id: 1, role: 'member', name: 'Anna Admin', username: 'anna', email: 'anna@example.com', is_active: true, ...p })

export const version = (p: Partial<Version> = {}): Version => ({
  id: 1, project_id: 1, name: '1.0', description: '', release_date: null, released: false, created_at: '2026-01-01T00:00:00Z', ...p,
})

export const user = (p: Partial<User> = {}): User => ({
  id: 1, email: 'anna@example.com', username: 'anna', name: 'Anna Admin', is_admin: true, is_active: true, lang: 'en',
  default_project_id: null, notify_email: true, created_at: '2026-01-01T00:00:00Z', ...p,
})

export const project = (p: Partial<Project> = {}): Project => ({
  id: 1, key: 'WEB', name: 'Website', description: '', use_sprints: true, estimation: 'points', base_url: '', created_at: '2026-01-01T00:00:00Z', role: 'owner', ...p,
})

export const me = (p: Partial<Me> = {}): Me => ({ user: user(), projects: [project()], app_name: 'Kanban', smtp_configured: false, max_upload_mb: 25, ...p })

export const projectData = (p: Partial<ProjectData> = {}): ProjectData => ({
  project: project(),
  lanes: [lane({ id: 1, name: 'To do' }), lane({ id: 2, name: 'Doing', position: 1 }), lane({ id: 3, name: 'Done', position: 2, is_done: true })],
  members: [member()],
  sprints: [],
  versions: [],
  labels: [],
  issue_types: [],
  ...p,
})

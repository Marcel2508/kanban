import { get, post, put, seg } from '../../api'

export interface GitLabSettings {
  enabled: boolean
  repo_url: string
  open_lane_id: number | null
  merged_lane_id: number | null
  link_commits: boolean
  secret_set: boolean
  secret_prefix: string
  last_event_at: string | null
  webhook_url: string
  /** a settings row exists (false = defaults shown) */
  configured: boolean
}

export interface IssueRef {
  id: number
  kind: 'merge_request' | 'commit'
  ext_id: string
  title: string
  /** empty when GitLab sent no http(s) URL */
  url: string
  state: '' | 'opened' | 'merged' | 'closed' | 'locked'
  author: string
  created_at: string
  updated_at: string
}

/** Fields editable in the project settings. */
export type GitLabSettingsUpdate = Pick<GitLabSettings, 'enabled' | 'repo_url' | 'open_lane_id' | 'merged_lane_id' | 'link_commits'>

export const getGitLabSettings = (projectKey: string) => get<GitLabSettings>(`/projects/${seg(projectKey)}/gitlab`)
export const saveGitLabSettings = (projectKey: string, body: GitLabSettingsUpdate) => put<GitLabSettings>(`/projects/${seg(projectKey)}/gitlab`, body)
/** Generates a new webhook secret; the plaintext is only returned once. */
export const rotateGitLabSecret = (projectKey: string) => post<{ secret: string; settings: GitLabSettings }>(`/projects/${seg(projectKey)}/gitlab/secret`)
export const listIssueRefs = (issueKey: string) => get<IssueRef[]>(`/issues/${seg(issueKey)}/refs`)

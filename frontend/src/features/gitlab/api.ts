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

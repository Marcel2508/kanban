// Central React Query keys. Prefix keys (`allProjects`, `allIssues`, …) are used for broad
// invalidation; nesting matters: links live under issues(key) and refs under issue(key),
// so the live-update invalidation of those parents refreshes them too.

export const qk = {
  me: ['me'] as const,
  setup: ['setup'] as const,
  theme: ['theme'] as const,
  oidcConfig: ['oidc-config'] as const,

  users: ['users'] as const,
  userProjects: (userId: number | undefined) => ['userProjects', userId] as const,
  projects: ['projects'] as const,
  tokens: ['tokens'] as const,
  search: (q: string) => ['search', q] as const,

  allProjects: ['project'] as const,
  project: (key: string | undefined) => ['project', key] as const,
  gitlab: (key: string) => ['gitlab', key] as const,

  allIssueLists: ['issues'] as const,
  issues: (projectKey: string | undefined) => ['issues', projectKey] as const,
  /** all issues incl. closed sprints (settings counts and checks); nested, so issues(key) invalidates it */
  issuesWithClosed: (projectKey: string | undefined) => ['issues', projectKey, 'with-closed'] as const,
  links: (projectKey: string | undefined) => ['issues', projectKey, 'links'] as const,

  allIssues: ['issue'] as const,
  issue: (issueKey: string | null | undefined) => ['issue', issueKey] as const,
  issueRefs: (issueKey: string) => ['issue', issueKey, 'refs'] as const,

  notifications: ['notifications'] as const,
  notificationList: (limit: number, unreadOnly: boolean) => ['notifications', limit, unreadOnly] as const,
  unreadCount: ['notifications', 'count'] as const,

  adminSettings: (section: string) => ['admin-settings', section] as const,
}

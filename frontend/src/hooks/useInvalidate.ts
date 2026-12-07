import { useMemo } from 'react'
import { useQueryClient } from '@tanstack/react-query'
import { qk } from '../api'

/**
 * Named cache invalidations, so components describe *what* changed instead of
 * repeating query keys.
 */
export function useInvalidate() {
  const qc = useQueryClient()
  return useMemo(() => {
    const inv = (queryKey: readonly unknown[]) => qc.invalidateQueries({ queryKey })
    return {
      me: () => inv(qk.me),
      users: () => inv(qk.users),
      /** Admin → Customers (account counts, boards) */
      customers: () => inv(qk.customers),
      projects: () => inv(qk.projects),
      /** project settings, lanes, members, sprints, versions */
      project: (key: string) => inv(qk.project(key)),
      allProjects: () => inv(qk.allProjects),
      /** board/backlog lists (and project links, nested below) */
      issues: (key: string) => inv(qk.issues(key)),
      allIssueLists: () => inv(qk.allIssueLists),
      /** one issue detail (plus its GitLab refs) */
      issue: (key: string) => inv(qk.issue(key)),
      /** every cached issue detail (e.g. a label or type they reference was deleted) */
      allIssues: () => inv(qk.allIssues),
      /** an issue changed: its detail, the project's lists and the parent's subtask list */
      issueChanged: (projectKey: string, issueKey?: string, parentKey?: string | null) => {
        inv(qk.issues(projectKey))
        if (issueKey) inv(qk.issue(issueKey))
        if (parentKey) inv(qk.issue(parentKey))
      },
    }
  }, [qc])
}

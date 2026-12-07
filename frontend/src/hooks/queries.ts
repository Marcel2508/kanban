// Shared React Query hooks for the core resources.

import { useMemo } from 'react'
import { useQuery } from '@tanstack/react-query'
import {
  ApiError, getIssue, getMe, getProject, getSetupStatus, listIssues, listIssuesWithClosed, listProjects, listTokens, listUserProjects, listUsers,
  qk, searchIssues, type Me,
} from '../api'

/** The signed-in user (null when logged out). */
export function useMe() {
  return useQuery({
    queryKey: qk.me,
    queryFn: async () => {
      try {
        return await getMe()
      } catch (e) {
        if (e instanceof ApiError && e.status === 401) return null
        throw e
      }
    },
    staleTime: 60_000,
  })
}

/** Current user; only call below the auth gate (throws otherwise). */
export function useMeData(): Me {
  const { data } = useMe()
  if (!data) throw new Error('useMeData outside auth gate')
  return data
}

export function useSetupStatus(enabled: boolean) {
  return useQuery({ queryKey: qk.setup, queryFn: getSetupStatus, enabled })
}

export function useProject(key: string | undefined) {
  return useQuery({ queryKey: qk.project(key), queryFn: () => getProject(key!), enabled: !!key })
}

export function useIssues(key: string | undefined) {
  return useQuery({ queryKey: qk.issues(key), queryFn: () => listIssues(key!), enabled: !!key })
}

/**
 * Every issue of the project, closed sprints included. Use it wherever a count or check must
 * cover all issues (e.g. "is this lane empty", "N issues use this version"); useIssues leaves
 * the issues of closed sprints out.
 */
export function useIssuesWithClosed(key: string | undefined) {
  return useQuery({ queryKey: qk.issuesWithClosed(key), queryFn: () => listIssuesWithClosed(key!), enabled: !!key })
}

export function useIssue(issueKey: string | null | undefined) {
  return useQuery({ queryKey: qk.issue(issueKey), queryFn: () => getIssue(issueKey!), enabled: !!issueKey })
}

/** Full-text search; runs from 2 characters on. */
export function useSearch(q: string) {
  return useQuery({ queryKey: qk.search(q), queryFn: () => searchIssues(q), enabled: q.length >= 2 })
}

export function useUsers(enabled = true) {
  return useQuery({ queryKey: qk.users, queryFn: listUsers, enabled })
}

export function useProjects() {
  // Customer accounts (portal) have no team projects.
  const me = useMe()
  return useQuery({ queryKey: qk.projects, queryFn: listProjects, enabled: !!me.data && !me.data.user.customer_id })
}

/** An empty key set (stable, for memoised values). */
export const NO_KEYS: ReadonlySet<string> = new Set()

/** Keys of the projects the user can see (issue keys in text are linked only for these). */
export function useProjectKeys(): ReadonlySet<string> {
  const { data } = useProjects()
  return useMemo(() => (data ? new Set(data.map((p) => p.key)) : NO_KEYS), [data])
}

export function useUserProjects(userId: number | undefined) {
  return useQuery({ queryKey: qk.userProjects(userId), queryFn: () => listUserProjects(userId!), enabled: userId !== undefined })
}

export function useTokens() {
  return useQuery({ queryKey: qk.tokens, queryFn: listTokens })
}

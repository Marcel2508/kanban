import { useEffect } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { ApiError, get, post, type Issue, type IssueDetail, type Me, type ProjectData } from './api'

export function useMe() {
  return useQuery({
    queryKey: ['me'],
    queryFn: async () => {
      try {
        return await get<Me>('/me')
      } catch (e) {
        if (e instanceof ApiError && e.status === 401) return null
        throw e
      }
    },
    staleTime: 60_000,
  })
}

/** Current user; only call below the auth gate. */
export function useMeData(): Me {
  const { data } = useMe()
  if (!data) throw new Error('useMeData outside auth gate')
  return data
}

export function useProject(key: string | undefined) {
  return useQuery({
    queryKey: ['project', key],
    queryFn: () => get<ProjectData>(`/projects/${key}`),
    enabled: !!key,
  })
}

export function useIssues(key: string | undefined) {
  return useQuery({
    queryKey: ['issues', key],
    queryFn: () => get<Issue[]>(`/projects/${key}/issues`),
    enabled: !!key,
  })
}

export function useIssue(issueKey: string | null | undefined) {
  return useQuery({
    queryKey: ['issue', issueKey],
    queryFn: () => get<IssueDetail>(`/issues/${issueKey}`),
    enabled: !!issueKey,
  })
}

/** Live updates via Server-Sent Events: refetch whatever changed. */
export function useProjectEvents(key: string | undefined, onProjectDeleted?: () => void) {
  const qc = useQueryClient()
  useEffect(() => {
    if (!key) return
    const es = new EventSource(`/api/projects/${key}/events`)
    es.onmessage = (msg) => {
      try {
        const e = JSON.parse(msg.data) as { type: string; issue_key?: string }
        if (e.type === 'issue' || e.type === 'issue_deleted') {
          qc.invalidateQueries({ queryKey: ['issues', key] })
          if (e.issue_key) qc.invalidateQueries({ queryKey: ['issue', e.issue_key] })
          // a parent's subtask list may have changed too
          qc.invalidateQueries({ queryKey: ['issue'], predicate: (q) => q.queryKey[1] !== e.issue_key && String(q.queryKey[1]).startsWith(key + '-') })
        } else if (e.type === 'project') {
          qc.invalidateQueries({ queryKey: ['project', key] })
          qc.invalidateQueries({ queryKey: ['issues', key] })
          qc.invalidateQueries({ queryKey: ['me'] })
        } else if (e.type === 'project_deleted') {
          qc.invalidateQueries({ queryKey: ['me'] })
          onProjectDeleted?.()
        }
      } catch {
        /* ignore malformed */
      }
    }
    // When the connection drops, EventSource reconnects by itself; refetch on reopen to catch up.
    es.onopen = () => {
      qc.invalidateQueries({ queryKey: ['issues', key] })
    }
    return () => es.close()
  }, [key, qc, onProjectDeleted])
}

export interface MoveArgs {
  issue: Issue
  lane_id?: number
  sprint_id?: number | null
  prev?: Issue | null
  next?: Issue | null
}

/** Rank between neighbours, mirroring the server so the UI can reorder instantly. */
export function localRank(all: Issue[], issue: Issue, prev?: Issue | null, next?: Issue | null): number {
  const sorted = all.filter((i) => i.id !== issue.id).sort((a, b) => a.rank - b.rank)
  if (prev && next) return (prev.rank + next.rank) / 2
  if (prev) {
    const after = sorted.find((i) => i.rank > prev.rank)
    return after ? (prev.rank + after.rank) / 2 : prev.rank + 1024
  }
  if (next) {
    const before = [...sorted].reverse().find((i) => i.rank < next.rank)
    return before ? (before.rank + next.rank) / 2 : next.rank - 1024
  }
  return issue.rank
}

export function useMoveIssue(projectKey: string) {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (m: MoveArgs) => {
      const body: Record<string, unknown> = { prev_id: m.prev?.id ?? null, next_id: m.next?.id ?? null }
      if (m.lane_id !== undefined) body.lane_id = m.lane_id
      if (m.sprint_id !== undefined) body.sprint_id = m.sprint_id
      return post<Issue>(`/issues/${m.issue.key}/move`, body)
    },
    onMutate: async (m) => {
      await qc.cancelQueries({ queryKey: ['issues', projectKey] })
      const prevData = qc.getQueryData<Issue[]>(['issues', projectKey])
      if (prevData) {
        const rank = localRank(prevData, m.issue, m.prev, m.next)
        qc.setQueryData<Issue[]>(['issues', projectKey], prevData.map((i) => {
          if (i.id === m.issue.id) {
            return { ...i, rank, lane_id: m.lane_id ?? i.lane_id, sprint_id: m.sprint_id !== undefined ? m.sprint_id : i.sprint_id }
          }
          if (m.sprint_id !== undefined && i.parent_id === m.issue.id) return { ...i, sprint_id: m.sprint_id }
          return i
        }))
      }
      return { prevData }
    },
    onError: (_e, _m, ctx) => {
      if (ctx?.prevData) qc.setQueryData(['issues', projectKey], ctx.prevData)
    },
    onSettled: (_d, _e, m) => {
      qc.invalidateQueries({ queryKey: ['issues', projectKey] })
      qc.invalidateQueries({ queryKey: ['issue', m.issue.key] })
    },
  })
}

/** Neighbours for a drop at `index` into `list` (which must not contain the dragged issue). */
export function neighbours(list: Issue[], index: number): { prev: Issue | null; next: Issue | null } {
  return { prev: list[index - 1] ?? null, next: list[index] ?? null }
}

export function byRank(a: Issue, b: Issue) {
  return a.rank - b.rank || a.id - b.id
}

import { useMutation, useQueryClient } from '@tanstack/react-query'
import { moveIssue, qk, type Issue, type IssueMove } from '../api'
import { localRank } from '../lib/ranking'

export interface MoveArgs {
  issue: Issue
  lane_id?: number
  /** undefined = keep, null = backlog */
  sprint_id?: number | null
  prev?: Issue | null
  next?: Issue | null
}

/**
 * Drag & drop move with an optimistic update of the project's issue list
 * (rank, lane, sprint; subtasks follow their parent's sprint). Rolls back on error.
 */
export function useMoveIssue(projectKey: string) {
  const qc = useQueryClient()
  const listKey = qk.issues(projectKey)
  return useMutation({
    mutationFn: (m: MoveArgs) => {
      const body: IssueMove = { prev_id: m.prev?.id ?? null, next_id: m.next?.id ?? null }
      if (m.lane_id !== undefined) body.lane_id = m.lane_id
      if (m.sprint_id !== undefined) body.sprint_id = m.sprint_id
      return moveIssue(m.issue.key, body)
    },
    onMutate: async (m) => {
      await qc.cancelQueries({ queryKey: listKey })
      const prevData = qc.getQueryData<Issue[]>(listKey)
      if (prevData) {
        const rank = localRank(prevData, m.issue, m.prev, m.next)
        qc.setQueryData<Issue[]>(listKey, prevData.map((i) => {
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
      if (ctx?.prevData) qc.setQueryData(listKey, ctx.prevData)
    },
    onSettled: (_d, _e, m) => {
      qc.invalidateQueries({ queryKey: listKey })
      qc.invalidateQueries({ queryKey: qk.issue(m.issue.key) })
    },
  })
}

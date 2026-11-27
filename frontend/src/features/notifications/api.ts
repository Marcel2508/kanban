import { useEffect } from 'react'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { get, post, qk } from '../../api'

export interface NotificationItem {
  id: number
  /** assigned | status | comment | mention | gitlab_mr | … (unknown kinds render generically) */
  kind: string
  issue_key: string
  issue_title: string
  project_key: string
  actor_id: number | null
  actor_name: string
  detail: string
  read: boolean
  created_at: string
}

export interface NotificationList {
  unread: number
  items: NotificationItem[]
  has_more: boolean
}

export function useNotifications(limit: number, unreadOnly: boolean) {
  return useQuery({
    queryKey: qk.notificationList(limit, unreadOnly),
    queryFn: () => get<NotificationList>(`/notifications?limit=${limit}${unreadOnly ? '&unread=1' : ''}`),
    staleTime: 30_000,
    refetchOnWindowFocus: true,
    placeholderData: (prev) => prev,
  })
}

/** Unread count only (small query shared by every bell instance). */
export function useUnreadCount() {
  const q = useQuery({
    queryKey: qk.unreadCount,
    queryFn: () => get<NotificationList>('/notifications?limit=1&unread=1'),
    staleTime: 30_000,
    refetchOnWindowFocus: true,
  })
  return q.data?.unread ?? 0
}

export function markRead(body: { ids: number[] } | { all: true }) {
  return post<{ unread: number }>('/notifications/read', body)
}

/**
 * Personal live stream (/api/me/events): refetch notifications whenever the server
 * signals a change. Mount once (Layout). Also reflects the unread count in the tab title.
 */
export function useNotificationStream(appName: string) {
  const qc = useQueryClient()
  const unread = useUnreadCount()

  useEffect(() => {
    const es = new EventSource('/api/me/events')
    const refresh = () => qc.invalidateQueries({ queryKey: qk.notifications })
    es.onmessage = (msg) => {
      try {
        if ((JSON.parse(msg.data) as { type?: string }).type === 'notification') refresh()
      } catch {
        /* ignore malformed */
      }
    }
    // EventSource reconnects by itself; catch up on anything missed meanwhile.
    es.onopen = refresh
    return () => es.close()
  }, [qc])

  useEffect(() => {
    document.title = unread > 0 ? `(${unread > 99 ? '99+' : unread}) ${appName}` : appName
  }, [unread, appName])
}
